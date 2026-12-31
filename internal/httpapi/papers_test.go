package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func (e *testEnv) uploadPaper(filename string, data []byte) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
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
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/admin/papers", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", e.csrf)
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("upload paper: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestPaperLibrary(t *testing.T) {
	env := setup(t)
	env.login()

	paperJSON := []byte(`{
	  "title": "数据中心模拟卷",
	  "duration_min": 45,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2</p>", "score": 5, "answer": true}
	  ]}
	}`)

	// 未登录管理端上传被拒绝
	if env.csrf == "" {
		t.Fatal("login did not set csrf")
	}

	// 上传 JSON 试卷
	st, out := env.uploadPaper("模拟卷.json", paperJSON)
	if st != http.StatusOK {
		t.Fatalf("upload json status=%d out=%v", st, out)
	}
	data, _ := out["data"].(map[string]any)
	paperID, _ := data["id"].(string)
	if paperID == "" || data["title"] != "数据中心模拟卷" || data["filename"] != "模拟卷.json" {
		t.Fatalf("upload json unexpected: %v", data)
	}

	// 上传 ZIP 试卷（标题取自内部 JSON）
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, _ := zw.Create("paper/paper.json")
	_, _ = fw.Write([]byte(`{"paper":{"questions":[{"id":"q1","type":"judge","stem":"<p>x</p>","score":5,"answer":false}]}}`))
	img, _ := zw.Create("paper/images/fig1.png")
	_, _ = img.Write([]byte("not-a-real-png"))
	_ = zw.Close()
	zipData := zbuf.Bytes()

	st, out = env.uploadPaper("带图压缩卷.zip", zipData)
	if st != http.StatusOK {
		t.Fatalf("upload zip status=%d out=%v", st, out)
	}
	zipPaper, _ := out["data"].(map[string]any)
	if zipPaper["title"] != "带图压缩卷" {
		t.Fatalf("zip title fallback unexpected: %v", zipPaper)
	}

	// 非法文件被拒绝
	if st, _ := env.uploadPaper("bad.txt", []byte("hello")); st != http.StatusBadRequest {
		t.Fatalf("invalid upload status=%d, want 400", st)
	}
	if st, _ := env.uploadPaper("bad.json", []byte("not json")); st != http.StatusBadRequest {
		t.Fatalf("invalid json upload status=%d, want 400", st)
	}

	// 公开列表可按教师机约定读取
	resp, err := http.Get(env.srv.URL + "/api/papers")
	if err != nil {
		t.Fatal(err)
	}
	var listOut struct {
		Code int `json:"code"`
		Data struct {
			Papers []struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				Filename string `json:"filename"`
				Size     int64  `json:"size"`
			} `json:"papers"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listOut)
	resp.Body.Close()
	if resp.StatusCode != 200 || listOut.Code != 0 || len(listOut.Data.Papers) != 2 {
		t.Fatalf("public papers unexpected: status=%d out=%+v", resp.StatusCode, listOut)
	}
	found := false
	for _, p := range listOut.Data.Papers {
		if p.ID == paperID && p.Title == "数据中心模拟卷" && p.Size == int64(len(paperJSON)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded paper not in public list: %+v", listOut.Data.Papers)
	}

	// 公开下载返回原始内容
	resp, err = http.Get(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(got, paperJSON) {
		t.Fatalf("download status=%d body=%q", resp.StatusCode, got)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment header: %q", resp.Header.Get("Content-Disposition"))
	}

	// 管理端列表
	st, out = env.adminJSON("GET", "/api/admin/papers", nil)
	if st != http.StatusOK || len(out["data"].([]any)) != 2 {
		t.Fatalf("admin list status=%d out=%v", st, out)
	}

	// 删除后公开下载 404
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+paperID, nil); st != http.StatusOK {
		t.Fatalf("delete status=%d out=%v", st, out)
	}
	resp, err = http.Get(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download after delete status=%d, want 404", resp.StatusCode)
	}
}
