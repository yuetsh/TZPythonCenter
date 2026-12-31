package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func (e *testEnv) uploadRoster(filename string, data []byte) (int, map[string]any) {
	return e.uploadRosterKind("", filename, data)
}

func (e *testEnv) uploadRosterKind(kind, filename string, data []byte) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if kind != "" {
		if err := mw.WriteField("kind", kind); err != nil {
			e.t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		e.t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		e.t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/admin/rosters", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", e.csrf)
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("upload roster: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestRosterLibrary(t *testing.T) {
	env := setup(t)
	env.login()

	// 无机房列的 CSV 名单
	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机2班\n")
	st, out := env.uploadRoster("全校学生名单.csv", csvData)
	if st != http.StatusOK {
		t.Fatalf("upload csv status=%d out=%v", st, out)
	}
	roster, _ := out["data"].(map[string]any)
	rosterID, _ := roster["id"].(string)
	if rosterID == "" || roster["title"] != "全校学生名单" || roster["filename"] != "全校学生名单.csv" {
		t.Fatalf("upload csv unexpected: %v", roster)
	}

	// JSON 名单
	jsonData := []byte(`[{"exam_no":"S003","name":"王五"}]`)
	st, out = env.uploadRoster("转学名单.json", jsonData)
	if st != http.StatusOK {
		t.Fatalf("upload json status=%d out=%v", st, out)
	}

	// 教师名单（班级为教师）
	teacherData := []byte("学校,班级,姓名,准考证号\n椒江二职,教师,王老师,T001\n")
	st, out = env.uploadRosterKind("teacher", "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload teacher roster status=%d out=%v", st, out)
	}
	teacherRoster, _ := out["data"].(map[string]any)
	teacherID, _ := teacherRoster["id"].(string)
	if teacherRoster["kind"] != "teacher" {
		t.Fatalf("teacher roster kind unexpected: %v", teacherRoster)
	}

	// 非法文件被拒绝
	if st, _ := env.uploadRoster("bad.txt", []byte("x")); st != http.StatusBadRequest {
		t.Fatalf("invalid upload status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("bad.json", []byte(`{}`)); st != http.StatusBadRequest {
		t.Fatalf("invalid json roster status=%d, want 400", st)
	}
	if st, _ := env.uploadRosterKind("other", "x.csv", []byte("a,b\n1,2\n")); st != http.StatusBadRequest {
		t.Fatalf("invalid kind status=%d, want 400", st)
	}

	// 公开列表（全部）
	resp, err := http.Get(env.srv.URL + "/api/rosters")
	if err != nil {
		t.Fatal(err)
	}
	var listOut struct {
		Code int `json:"code"`
		Data struct {
			Rosters []struct {
				ID       string `json:"id"`
				Kind     string `json:"kind"`
				Title    string `json:"title"`
				Filename string `json:"filename"`
				Size     int64  `json:"size"`
			} `json:"rosters"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listOut)
	resp.Body.Close()
	if resp.StatusCode != 200 || listOut.Code != 0 || len(listOut.Data.Rosters) != 3 {
		t.Fatalf("public rosters unexpected: status=%d out=%+v", resp.StatusCode, listOut)
	}
	found := false
	for _, r := range listOut.Data.Rosters {
		if r.ID == rosterID && r.Kind == "student" && r.Title == "全校学生名单" && r.Size == int64(len(csvData)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded roster not in public list: %+v", listOut.Data.Rosters)
	}

	// 公开列表按类型筛选
	resp, err = http.Get(env.srv.URL + "/api/rosters?kind=teacher")
	if err != nil {
		t.Fatal(err)
	}
	listOut.Data.Rosters = nil
	_ = json.NewDecoder(resp.Body).Decode(&listOut)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != teacherID {
		t.Fatalf("teacher rosters unexpected: status=%d out=%+v", resp.StatusCode, listOut)
	}
	resp, err = http.Get(env.srv.URL + "/api/rosters?kind=bad")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid kind list status=%d, want 400", resp.StatusCode)
	}

	// 公开下载
	resp, err = http.Get(env.srv.URL + "/api/rosters/" + rosterID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(got, csvData) {
		t.Fatalf("download status=%d body=%q", resp.StatusCode, got)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment header: %q", resp.Header.Get("Content-Disposition"))
	}

	// 删除后下载 404
	if st, out := env.adminJSON("DELETE", "/api/admin/rosters/"+rosterID, nil); st != http.StatusOK {
		t.Fatalf("delete status=%d out=%v", st, out)
	}
	resp, err = http.Get(env.srv.URL + "/api/rosters/" + rosterID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download after delete status=%d, want 404", resp.StatusCode)
	}
}
