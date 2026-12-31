package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func (e *testEnv) uploadRoster(school, kind string, allSchools bool, filename string, data []byte) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if school != "" {
		if err := mw.WriteField("school", school); err != nil {
			e.t.Fatal(err)
		}
	}
	if kind != "" {
		if err := mw.WriteField("kind", kind); err != nil {
			e.t.Fatal(err)
		}
	}
	if allSchools {
		if err := mw.WriteField("all_schools", "1"); err != nil {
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

func (e *testEnv) createSchool(name string) {
	e.t.Helper()
	if st, out := e.adminJSON("POST", "/api/admin/schools", map[string]string{"name": name}); st != http.StatusOK {
		e.t.Fatalf("create school %q status=%d out=%v", name, st, out)
	}
}

type rosterListResp struct {
	Code int `json:"code"`
	Data struct {
		Rosters []struct {
			ID       string `json:"id"`
			School   string `json:"school"`
			Kind     string `json:"kind"`
			Title    string `json:"title"`
			Filename string `json:"filename"`
			Size     int64  `json:"size"`
		} `json:"rosters"`
	} `json:"data"`
}

func (e *testEnv) getPublicRosters(query string) (int, rosterListResp) {
	e.t.Helper()
	resp, err := http.Get(e.srv.URL + "/api/rosters" + query)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out rosterListResp
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestRosterLibrary(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")
	env.createSchool("临海职校")

	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机2班\n")
	jsonData := []byte(`[{"exam_no":"S003","name":"王五"}]`)
	teacherData := []byte("学校,班级,姓名,准考证号\n椒江二职,教师,王老师,T001\n")

	// 必须选择已存在的学校
	if st, _ := env.uploadRoster("", "", false, "无学校.csv", csvData); st != http.StatusBadRequest {
		t.Fatalf("upload without school status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("不存在的学校", "", false, "无学校.csv", csvData); st != http.StatusBadRequest {
		t.Fatalf("upload with unknown school status=%d, want 400", st)
	}

	// 学生名单（按学校）
	st, out := env.uploadRoster("椒江二职", "", false, "全校学生名单.csv", csvData)
	if st != http.StatusOK {
		t.Fatalf("upload csv status=%d out=%v", st, out)
	}
	roster, _ := out["data"].(map[string]any)
	rosterID, _ := roster["id"].(string)
	if rosterID == "" || roster["school"] != "椒江二职" || roster["kind"] != "student" || roster["title"] != "全校学生名单" || roster["filename"] != "全校学生名单.csv" {
		t.Fatalf("upload csv unexpected: %v", roster)
	}

	// 另一所学校的学生名单
	st, out = env.uploadRoster("临海职校", "student", false, "转学名单.json", jsonData)
	if st != http.StatusOK {
		t.Fatalf("upload json status=%d out=%v", st, out)
	}
	otherRoster, _ := out["data"].(map[string]any)
	otherID, _ := otherRoster["id"].(string)
	if otherID == "" || otherRoster["school"] != "临海职校" {
		t.Fatalf("upload other school unexpected: %v", otherRoster)
	}

	// 教师名单（班级为教师）
	st, out = env.uploadRoster("椒江二职", "teacher", false, "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload teacher roster status=%d out=%v", st, out)
	}
	teacherRoster, _ := out["data"].(map[string]any)
	teacherID, _ := teacherRoster["id"].(string)
	if teacherRoster["kind"] != "teacher" || teacherRoster["school"] != "椒江二职" {
		t.Fatalf("teacher roster unexpected: %v", teacherRoster)
	}

	// 非法文件被拒绝
	if st, _ := env.uploadRoster("椒江二职", "", false, "bad.txt", []byte("x")); st != http.StatusBadRequest {
		t.Fatalf("invalid upload status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("椒江二职", "", false, "bad.json", []byte(`{}`)); st != http.StatusBadRequest {
		t.Fatalf("invalid json roster status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("椒江二职", "other", false, "x.csv", []byte("a,b\n1,2\n")); st != http.StatusBadRequest {
		t.Fatalf("invalid kind status=%d, want 400", st)
	}

	// 公开列表必须带 school，且只能看到本校名单
	if st, _ := env.getPublicRosters(""); st != http.StatusBadRequest {
		t.Fatalf("public list without school status=%d, want 400", st)
	}
	st, listOut := env.getPublicRosters("?school=" + url.QueryEscape("椒江二职"))
	if st != 200 || listOut.Code != 0 || len(listOut.Data.Rosters) != 2 {
		t.Fatalf("public rosters unexpected: status=%d out=%+v", st, listOut)
	}
	found := false
	for _, r := range listOut.Data.Rosters {
		if r.School != "椒江二职" {
			t.Fatalf("unexpected roster from another school: %+v", r)
		}
		if r.ID == rosterID && r.Kind == "student" && r.Title == "全校学生名单" && r.Size == int64(len(csvData)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded roster not in public list: %+v", listOut.Data.Rosters)
	}

	st, listOut = env.getPublicRosters("?school=" + url.QueryEscape("椒江二职") + "&kind=teacher")
	if st != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != teacherID {
		t.Fatalf("teacher rosters unexpected: status=%d out=%+v", st, listOut)
	}
	if st, _ := env.getPublicRosters("?school=" + url.QueryEscape("椒江二职") + "&kind=bad"); st != http.StatusBadRequest {
		t.Fatalf("invalid kind list status=%d, want 400", st)
	}
	st, listOut = env.getPublicRosters("?school=" + url.QueryEscape("临海职校"))
	if st != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != otherID {
		t.Fatalf("other school rosters unexpected: status=%d out=%+v", st, listOut)
	}
	st, listOut = env.getPublicRosters("?school=" + url.QueryEscape("不存在的学校"))
	if st != 200 || len(listOut.Data.Rosters) != 0 {
		t.Fatalf("unknown school rosters unexpected: status=%d out=%+v", st, listOut)
	}

	// 管理端列表（全部，含学校字段）
	_, out = env.adminJSON("GET", "/api/admin/rosters", nil)
	if all := out["data"].([]any); len(all) != 3 {
		t.Fatalf("admin rosters len = %d, want 3", len(all))
	}
	_, out = env.adminJSON("GET", "/api/admin/rosters?school="+url.QueryEscape("椒江二职")+"&kind=student", nil)
	if one := out["data"].([]any); len(one) != 1 || one[0].(map[string]any)["id"] != rosterID {
		t.Fatalf("admin filtered rosters unexpected: %v", out["data"])
	}

	// 公开下载
	resp, err := http.Get(env.srv.URL + "/api/rosters/" + rosterID + "/download")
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

	// 学校改名同步到名单
	st, out = env.adminJSON("PUT", "/api/admin/schools/"+url.QueryEscape("椒江二职"), map[string]string{"name": "新学校"})
	if st != 200 {
		t.Fatalf("rename school status=%d out=%v", st, out)
	}
	st, listOut = env.getPublicRosters("?school=" + url.QueryEscape("新学校"))
	if st != 200 || len(listOut.Data.Rosters) != 2 {
		t.Fatalf("rosters after rename unexpected: status=%d out=%+v", st, listOut)
	}
	for _, r := range listOut.Data.Rosters {
		if r.School != "新学校" {
			t.Fatalf("roster school not renamed: %+v", r)
		}
	}

	// 学校下还有名单时不能删除
	if st, _ := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("新学校"), nil); st != http.StatusBadRequest {
		t.Fatalf("delete school with rosters status=%d, want 400", st)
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
	if st, out := env.adminJSON("DELETE", "/api/admin/rosters/"+teacherID, nil); st != http.StatusOK {
		t.Fatalf("delete teacher roster status=%d out=%v", st, out)
	}
	if st, out := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("新学校"), nil); st != http.StatusOK {
		t.Fatalf("delete school after rosters removed status=%d out=%v", st, out)
	}
}

func TestRosterUploadAllSchools(t *testing.T) {
	env := setup(t)
	env.login()

	teacherData := []byte("学校,班级,姓名,准考证号\n椒江二职,教师,王老师,T001\n临海职校,教师,李老师,T002\n")
	if st, _ := env.uploadRoster("", "teacher", true, "任课教师名单.csv", teacherData); st != http.StatusBadRequest {
		t.Fatalf("upload all schools without schools status=%d, want 400", st)
	}
	env.createSchool("椒江二职")
	env.createSchool("临海职校")
	st, out := env.uploadRoster("", "teacher", true, "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload all schools status=%d out=%v", st, out)
	}
	data, _ := out["data"].(map[string]any)
	list, _ := data["rosters"].([]any)
	if len(list) != 2 {
		t.Fatalf("all schools rosters len = %d, want 2: %v", len(list), out)
	}
	ids := map[string]string{}
	for _, it := range list {
		r := it.(map[string]any)
		ids[r["school"].(string)] = r["id"].(string)
		if r["kind"] != "teacher" {
			t.Fatalf("all schools roster kind unexpected: %v", r)
		}
	}
	if ids["椒江二职"] == "" || ids["临海职校"] == "" {
		t.Fatalf("all schools rosters missing school: %v", ids)
	}
	// 每所学校各自可拉取一份
	for school, id := range ids {
		st, listOut := env.getPublicRosters("?school=" + url.QueryEscape(school) + "&kind=teacher")
		if st != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != id || listOut.Data.Rosters[0].School != school {
			t.Fatalf("public roster for %s unexpected: status=%d out=%+v", school, st, listOut)
		}
	}
	// 学校下有名单不能删除
	if st, _ := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("椒江二职"), nil); st != http.StatusBadRequest {
		t.Fatalf("delete school with roster status=%d, want 400", st)
	}
}
