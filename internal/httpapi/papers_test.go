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

func (e *testEnv) publishPaper(id string) (int, map[string]any) {
	e.t.Helper()
	return e.adminJSON("POST", "/api/admin/papers/"+id+"/publish", nil)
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
	if paperID == "" || data["title"] != "数据中心模拟卷" || data["filename"] != "模拟卷.json" || data["status"] != "draft" || data["public"] != false {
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
	zipPaperID, _ := zipPaper["id"].(string)
	if zipPaper["title"] != "带图压缩卷" || zipPaper["status"] != "draft" || zipPaper["public"] != false {
		t.Fatalf("zip title fallback unexpected: %v", zipPaper)
	}

	// 非法文件被拒绝
	if st, _ := env.uploadPaper("bad.txt", []byte("hello")); st != http.StatusBadRequest {
		t.Fatalf("invalid upload status=%d, want 400", st)
	}
	if st, _ := env.uploadPaper("bad.json", []byte("not json")); st != http.StatusBadRequest {
		t.Fatalf("invalid json upload status=%d, want 400", st)
	}
	// 上传后进入草稿，发布后才允许教师机拉取
	for _, id := range []string{paperID, zipPaperID} {
		if st, out := env.publishPaper(id); st != http.StatusOK {
			t.Fatalf("publish paper %s status=%d out=%v", id, st, out)
		}
	}

	// 公开列表可按教师机约定读取
	resp, err := env.teacherGet(env.srv.URL + "/api/papers")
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
		if p.ID == paperID && p.Title == "数据中心模拟卷" && p.Size > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded paper not in public list: %+v", listOut.Data.Papers)
	}

	// 公开下载返回规范化后的试卷 JSON
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("download status=%d body=%q", resp.StatusCode, got)
	}
	var downloaded struct {
		Title       string `json:"title"`
		DurationMin int    `json:"duration_min"`
		Paper       struct {
			Questions []struct {
				ID     string          `json:"id"`
				Type   string          `json:"type"`
				Answer json.RawMessage `json:"answer"`
			} `json:"questions"`
		} `json:"paper"`
	}
	if err := json.Unmarshal(got, &downloaded); err != nil {
		t.Fatalf("download body not json: %v %q", err, got)
	}
	if downloaded.Title != "数据中心模拟卷" || downloaded.DurationMin != 45 || len(downloaded.Paper.Questions) != 1 || downloaded.Paper.Questions[0].ID != "q1" {
		t.Fatalf("download content unexpected: %+v", downloaded)
	}
	if len(downloaded.Paper.Questions[0].Answer) != 0 || strings.Contains(string(got), `"answer"`) {
		t.Fatalf("public paper download must not contain answers: %s", got)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment header: %q", resp.Header.Get("Content-Disposition"))
	}

	// 答案接口需要机房上报令牌，令牌正确时才返回答案
	answersURL := env.srv.URL + "/api/papers/" + paperID + "/answers"
	resp, err = http.Get(answersURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("answers without token status=%d, want 401", resp.StatusCode)
	}
	tok, err := env.svc.CreateToken("", "", "测试机房", "")
	if err != nil {
		t.Fatal(err)
	}
	// 未发布答案时拒绝取答案
	req, _ := http.NewRequest(http.MethodGet, answersURL, nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("answers before release status=%d, want 403", resp.StatusCode)
	}
	if st, out := env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/answers-release", map[string]any{"released": true}); st != http.StatusOK {
		t.Fatalf("release answers status=%d out=%v", st, out)
	}
	req, _ = http.NewRequest(http.MethodGet, answersURL, nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	answerBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(answerBody), `"answer":true`) {
		t.Fatalf("answers with token status=%d body=%s", resp.StatusCode, answerBody)
	}
	// 管理端列表
	st, out = env.adminJSON("GET", "/api/admin/papers", nil)
	if st != http.StatusOK || len(out["data"].([]any)) != 2 {
		t.Fatalf("admin list status=%d out=%v", st, out)
	}

	// 已发布且被拉取的试卷不能删除；从未被拉取的已发布试卷可以删除
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+paperID, nil); st != http.StatusForbidden {
		t.Fatalf("delete pulled paper status=%d out=%v, want 403", st, out)
	}
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+zipPaperID, nil); st != http.StatusOK {
		t.Fatalf("delete unpublished paper status=%d out=%v", st, out)
	}
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + zipPaperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download after delete status=%d, want 404", resp.StatusCode)
	}
}

func TestPaperDocCRUDAndImages(t *testing.T) {
	env := setup(t)
	env.login()

	const pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAFgwJ/lw5k5QAAAABJRU5ErkJggg=="
	dataURI := "data:image/png;base64," + pngB64

	// 新建试卷（含题干图片）
	st, out := env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title":            "新建带图试卷",
		"duration_min":     30,
		"multiple_partial": false,
		"questions": []map[string]any{
			{
				"id": "q1", "type": "single", "score": 5,
				"stem":    `<p><img src="` + dataURI + `"></p>`,
				"options": []map[string]string{{"key": "A", "text": "甲"}, {"key": "B", "text": "乙"}},
				"answer":  []string{"A"},
			},
			{"id": "q2", "type": "judge", "score": 5, "stem": "<p>判断题</p>", "answer": true},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("save paper status=%d out=%v", st, out)
	}
	doc, _ := out["data"].(map[string]any)
	paperID, _ := doc["id"].(string)
	if paperID == "" || doc["title"] != "新建带图试卷" || doc["question_count"] != float64(2) || doc["total_score"] != float64(10) || doc["status"] != "draft" || doc["public"] != false {
		t.Fatalf("save paper unexpected: %v", doc)
	}
	qs, _ := doc["questions"].([]any)
	stem := qs[0].(map[string]any)["stem"].(string)
	imgPrefix := "/api/admin/papers/" + paperID + "/images/"
	if !strings.Contains(stem, imgPrefix) {
		t.Fatalf("stem image not rewritten: %q", stem)
	}
	imgName := stem[strings.Index(stem, imgPrefix)+len(imgPrefix):]
	if i := strings.IndexAny(imgName, `"'`); i >= 0 {
		imgName = imgName[:i]
	}

	// 管理端获取试卷详情
	st, out = env.adminJSON("GET", "/api/admin/papers/"+paperID, nil)
	if st != http.StatusOK {
		t.Fatalf("get paper doc status=%d out=%v", st, out)
	}
	if got, _ := out["data"].(map[string]any); got["title"] != "新建带图试卷" {
		t.Fatalf("get paper doc unexpected: %v", got)
	}

	// 读取题干图片
	resp, err := env.client.Get(env.srv.URL + imgPrefix + imgName)
	if err != nil {
		t.Fatal(err)
	}
	imgData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(imgData) == 0 {
		t.Fatalf("get paper image status=%d len=%d", resp.StatusCode, len(imgData))
	}

	// 草稿可继续编辑，题干图片保留
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"id":               paperID,
		"title":            "修改后的草稿",
		"duration_min":     45,
		"multiple_partial": false,
		"questions":        qs,
	})
	if st != http.StatusOK {
		t.Fatalf("edit draft status=%d out=%v", st, out)
	}
	doc, _ = out["data"].(map[string]any)
	if doc["title"] != "修改后的草稿" || doc["status"] != "draft" || doc["public"] != false {
		t.Fatalf("edit draft unexpected: %v", doc)
	}
	resp, err = env.client.Get(env.srv.URL + imgPrefix + imgName)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("draft image after edit status=%d, want 200", resp.StatusCode)
	}

	// 发布后才能被教师机拉取
	if st, out := env.publishPaper(paperID); st != http.StatusOK {
		t.Fatalf("publish paper status=%d out=%v", st, out)
	}

	// 公开下载为包含图片的 zip
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	zipData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), ".zip\"") && !strings.Contains(resp.Header.Get("Content-Disposition"), ".zip") {
		t.Fatalf("download zip status=%d cd=%q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		t.Fatalf("download not zip: %v", err)
	}
	foundJSON, foundImg := false, false
	for _, f := range zr.File {
		if f.Name == "paper.json" {
			foundJSON = true
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			if !strings.Contains(string(b), "images/"+imgName) || strings.Contains(string(b), imgPrefix) {
				t.Fatalf("zip paper.json image ref unexpected: %s", b)
			}
		}
		if f.Name == "images/"+imgName {
			foundImg = true
		}
	}
	if !foundJSON || !foundImg {
		t.Fatalf("zip entries missing: json=%v img=%v", foundJSON, foundImg)
	}

	// 已有试卷不允许编辑；请求被拒绝，原内容和图片保持不变
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"id":           paperID,
		"title":        "修改后的试卷",
		"duration_min": 45,
		"questions": []map[string]any{
			{"id": "q1", "type": "judge", "score": 8, "stem": "<p>已修改</p>", "answer": false},
		},
	})
	if st != http.StatusForbidden {
		t.Fatalf("update paper status=%d, want 403 out=%v", st, out)
	}
	st, out = env.adminJSON("GET", "/api/admin/papers/"+paperID, nil)
	if st != http.StatusOK {
		t.Fatalf("get paper after rejected update status=%d out=%v", st, out)
	}
	if got, _ := out["data"].(map[string]any); got["title"] != "修改后的草稿" {
		t.Fatalf("paper changed after rejected update: %v", got)
	}
	// 题干图片仍在
	resp, err = env.client.Get(env.srv.URL + imgPrefix + imgName)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("paper image after rejected update status=%d, want 200", resp.StatusCode)
	}
}

func TestPaperDraftRulesAndImageCleanup(t *testing.T) {
	env := setup(t)
	env.login()

	const pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAFgwJ/lw5k5QAAAABJRU5ErkJggg=="
	dataURI := "data:image/png;base64," + pngB64
	st, out := env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title":        "草稿规则",
		"duration_min": 30,
		"questions": []map[string]any{
			{"id": "q1", "type": "judge", "score": 5, "stem": `<p><img src="` + dataURI + `"></p>`, "answer": true},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("save draft status=%d out=%v", st, out)
	}
	doc, _ := out["data"].(map[string]any)
	paperID, _ := doc["id"].(string)
	qs, _ := doc["questions"].([]any)
	stem := qs[0].(map[string]any)["stem"].(string)
	imgPrefix := "/api/admin/papers/" + paperID + "/images/"
	imgName := stem[strings.Index(stem, imgPrefix)+len(imgPrefix):]
	if i := strings.IndexAny(imgName, `"'`); i >= 0 {
		imgName = imgName[:i]
	}

	// 草稿不出现在教师机列表，也不能被下载
	resp, err := env.teacherGet(env.srv.URL + "/api/papers")
	if err != nil {
		t.Fatal(err)
	}
	var listOut struct {
		Data struct {
			Papers []map[string]any `json:"papers"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listOut)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(listOut.Data.Papers) != 0 {
		t.Fatalf("draft exposed in public list: %d %+v", resp.StatusCode, listOut.Data.Papers)
	}
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("draft public download status=%d, want 403", resp.StatusCode)
	}

	// 草稿编辑移除图片后清理旧图
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"id":           paperID,
		"title":        "草稿规则",
		"duration_min": 30,
		"questions": []map[string]any{
			{"id": "q1", "type": "judge", "score": 5, "stem": "<p>已移除图片</p>", "answer": true},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("edit draft status=%d out=%v", st, out)
	}
	resp, err = env.client.Get(env.srv.URL + imgPrefix + imgName)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed draft image status=%d, want 404", resp.StatusCode)
	}

	// 草稿可以删除
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+paperID, nil); st != http.StatusOK {
		t.Fatalf("delete draft status=%d out=%v", st, out)
	}

	create := func(title string) string {
		t.Helper()
		st, out := env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
			"title": title, "duration_min": 30,
			"questions": []map[string]any{
				{"id": "q1", "type": "judge", "score": 5, "stem": "<p>判断题</p>", "answer": true},
			},
		})
		if st != http.StatusOK {
			t.Fatalf("save paper status=%d out=%v", st, out)
		}
		return out["data"].(map[string]any)["id"].(string)
	}

	// 已发布但从未被拉取，可以删除
	unpulledID := create("未拉取已发布")
	if st, out := env.publishPaper(unpulledID); st != http.StatusOK {
		t.Fatalf("publish paper status=%d out=%v", st, out)
	}
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+unpulledID, nil); st != http.StatusOK {
		t.Fatalf("delete unpublished paper status=%d out=%v", st, out)
	}

	// 已发布且被拉取，不能删除
	pulledID := create("已拉取已发布")
	if st, out := env.publishPaper(pulledID); st != http.StatusOK {
		t.Fatalf("publish paper status=%d out=%v", st, out)
	}
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + pulledID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pulled paper download status=%d", resp.StatusCode)
	}
	if st, out := env.adminJSON("DELETE", "/api/admin/papers/"+pulledID, nil); st != http.StatusForbidden {
		t.Fatalf("delete pulled paper status=%d out=%v, want 403", st, out)
	}
}

func TestPaperProgramTestCasesAndBlankRunFields(t *testing.T) {
	env := setup(t)
	env.login()

	// 程序题缺少测试用例时拒绝保存
	st, out := env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title": "缺测试用例",
		"questions": []map[string]any{
			{"id": "q1", "type": "program", "score": 10, "stem": "<p>输出和</p>", "run_input": "1\n2\n"},
		},
	})
	if st != http.StatusBadRequest {
		t.Fatalf("program without test_cases status=%d out=%v, want 400", st, out)
	}

	// 空测试用例拒绝保存
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title": "空测试用例",
		"questions": []map[string]any{
			{"id": "q1", "type": "program", "score": 10, "stem": "<p>输出和</p>", "test_cases": []map[string]string{{"input": " ", "output": "\n"}}},
		},
	})
	if st != http.StatusBadRequest {
		t.Fatalf("program with blank test_case status=%d out=%v, want 400", st, out)
	}

	// 正常保存程序题测试用例与代码填空运行输入
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title":        "OJ 试卷",
		"duration_min": 60,
		"questions": []map[string]any{
			{
				"id": "q1", "type": "blank", "score": 10, "stem": "<p>补全代码</p>",
				"code_template": "a = int(input())\nprint({{1}})",
				"blanks":        []map[string]any{{"accept": []string{"a + 1"}}},
				"run_input":     "4\n",
				"time_limit_ms": 1500,
			},
			{
				"id": "q2", "type": "program", "score": 20, "stem": "<p>输出两数之和</p>",
				"test_cases": []map[string]string{
					{"input": "3\n4\n", "output": "7\n"},
					{"input": "10\n20\n", "output": "30\n"},
				},
				"time_limit_ms": 3000,
				"reference":     "print(int(input()) + int(input()))",
			},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("save oj paper status=%d out=%v", st, out)
	}
	doc, _ := out["data"].(map[string]any)
	paperID, _ := doc["id"].(string)
	if paperID == "" || doc["question_count"] != float64(2) || doc["total_score"] != float64(30) {
		t.Fatalf("save oj paper unexpected: %v", doc)
	}
	if st, out := env.publishPaper(paperID); st != http.StatusOK {
		t.Fatalf("publish oj paper status=%d out=%v", st, out)
	}

	// 考前下载不含判题数据
	resp, err := env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download status=%d body=%s", resp.StatusCode, got)
	}
	text := string(got)
	for _, want := range []string{`"time_limit_ms": 1500`} {
		if !strings.Contains(text, want) {
			t.Fatalf("download missing %q: %s", want, text)
		}
	}
	for _, unwanted := range []string{`"test_cases"`, `"run_input"`, `"output"`, `"reference"`, `a + 1`, `print(int(input())`} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("download must not contain %q: %s", unwanted, text)
		}
	}
}

func TestPaperPublicSwitch(t *testing.T) {
	env := setup(t)
	env.login()

	st, out := env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"title":        "公开开关试卷",
		"duration_min": 30,
		"questions": []map[string]any{
			{"id": "q1", "type": "judge", "score": 5, "stem": "<p>1+1=2</p>", "answer": true},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("save paper status=%d out=%v", st, out)
	}
	doc, _ := out["data"].(map[string]any)
	paperID, _ := doc["id"].(string)
	if paperID == "" || doc["status"] != "draft" || doc["public"] != false {
		t.Fatalf("new paper should be draft and not public: %v", doc)
	}
	// 草稿不能设置允许拉取，也不能发布答案
	if st, _ := env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/public", map[string]any{"public": true}); st != http.StatusForbidden {
		t.Fatalf("enable public on draft status=%d, want 403", st)
	}
	if st, _ := env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/answers-release", map[string]any{"released": true}); st != http.StatusForbidden {
		t.Fatalf("release answers on draft status=%d, want 403", st)
	}
	if st, out := env.publishPaper(paperID); st != http.StatusOK {
		t.Fatalf("publish paper status=%d out=%v", st, out)
	}

	publicCount := func() int {
		resp, err := env.teacherGet(env.srv.URL + "/api/papers")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var listOut struct {
			Data struct {
				Papers []map[string]any `json:"papers"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&listOut)
		return len(listOut.Data.Papers)
	}
	if got := publicCount(); got != 1 {
		t.Fatalf("public list count=%d, want 1", got)
	}

	// 关闭允许拉取
	st, out = env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/public", map[string]any{"public": false})
	if st != http.StatusOK {
		t.Fatalf("disable public status=%d out=%v", st, out)
	}
	if got := publicCount(); got != 0 {
		t.Fatalf("public list after disable count=%d, want 0", got)
	}
	resp, err := env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("public download after disable status=%d, want 403", resp.StatusCode)
	}
	// 管理端列表仍可见且标记为未公开
	st, out = env.adminJSON("GET", "/api/admin/papers", nil)
	if st != http.StatusOK {
		t.Fatalf("admin list status=%d out=%v", st, out)
	}
	list, _ := out["data"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["public"] != false {
		t.Fatalf("admin list unexpected: %v", out)
	}
	// 管理端下载不受影响
	resp, err = env.client.Get(env.srv.URL + "/api/admin/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin download after disable status=%d, want 200", resp.StatusCode)
	}
	// 已有试卷不允许编辑保存
	st, out = env.adminJSON("POST", "/api/admin/papers/save", map[string]any{
		"id":           paperID,
		"title":        "公开开关试卷（改名）",
		"duration_min": 30,
		"questions": []map[string]any{
			{"id": "q1", "type": "judge", "score": 5, "stem": "<p>1+1=2</p>", "answer": true},
		},
	})
	if st != http.StatusForbidden {
		t.Fatalf("update paper status=%d, want 403 out=%v", st, out)
	}

	// 重新开启允许拉取
	st, out = env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/public", map[string]any{"public": true})
	if st != http.StatusOK {
		t.Fatalf("enable public status=%d out=%v", st, out)
	}
	if got := publicCount(); got != 1 {
		t.Fatalf("public list after enable count=%d, want 1", got)
	}
	resp, err = env.teacherGet(env.srv.URL + "/api/papers/" + paperID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public download after enable status=%d, want 200", resp.StatusCode)
	}
	// 缺少参数与不存在的试卷
	if st, _ := env.adminJSON("PUT", "/api/admin/papers/"+paperID+"/public", map[string]any{}); st != http.StatusBadRequest {
		t.Fatalf("missing public param status=%d, want 400", st)
	}
	if st, _ := env.adminJSON("PUT", "/api/admin/papers/nope/public", map[string]any{"public": false}); st != http.StatusNotFound {
		t.Fatalf("unknown paper status=%d, want 404", st)
	}
}

func (e *testEnv) teacherGet(path string) (*http.Response, error) {
	token, err := e.svc.CreateToken("", "", "test", "")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("GET", path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.Token)
	return http.DefaultClient.Do(req)
}
