package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func (e *testEnv) uploadRoster(school, kind string, filename string, data []byte) (int, map[string]any) {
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
	Data struct {
		Students []struct{ School, Name string } `json:"students"`
		Teachers []struct{ School, Name string } `json:"teachers"`
	} `json:"data"`
}

func (e *testEnv) downloadRoster(id string) (*http.Response, []byte) {
	e.t.Helper()
	resp, err := e.client.Get(e.srv.URL + "/api/admin/rosters/" + id + "/download")
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp, b
}

func (e *testEnv) tokenForSchool(school string) string {
	e.t.Helper()
	return e.createBoundToken(school, "1号机房").Token
}

func (e *testEnv) deleteTokensForSchool(school string) {
	e.t.Helper()
	list, err := e.svc.ListTokens()
	if err != nil {
		e.t.Fatal(err)
	}
	for _, tok := range list {
		if tok.School == school {
			if err := e.svc.DeleteToken(tok.ID); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	for key := range e.tokens {
		if strings.HasPrefix(key, school+"\x00") {
			delete(e.tokens, key)
		}
	}
}

func (e *testEnv) getWithToken(url, token string) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, body
}

func (e *testEnv) getPublicRosters(query, token string) (int, rosterListResp) {
	e.t.Helper()
	resp, body := e.getWithToken(e.srv.URL+"/api/roster-entries"+query, token)
	var out rosterListResp
	_ = json.Unmarshal(body, &out)
	return resp.StatusCode, out
}

func TestRosterLibrary(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")
	env.createSchool("临海职校")

	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机2班\n")
	otherData := []byte("准考证号,姓名\nS003,王五\n")
	teacherData := []byte("学校,班级,姓名,准考证号\n椒江二职,教师,王老师,T001\n")

	// 必须选择已存在的学校
	if st, _ := env.uploadRoster("", "", "无学校.csv", csvData); st != http.StatusBadRequest {
		t.Fatalf("upload without school status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("不存在的学校", "", "无学校.csv", csvData); st != http.StatusBadRequest {
		t.Fatalf("upload with unknown school status=%d, want 400", st)
	}

	// 学生名单（按学校）
	st, out := env.uploadRoster("椒江二职", "", "全校学生名单.csv", csvData)
	if st != http.StatusOK {
		t.Fatalf("upload csv status=%d out=%v", st, out)
	}
	roster, _ := out["data"].(map[string]any)
	rosterID, _ := roster["id"].(string)
	if rosterID == "" || roster["school"] != "椒江二职" || roster["kind"] != "student" || roster["title"] != "全校学生名单" || roster["filename"] != "全校学生名单.csv" {
		t.Fatalf("upload csv unexpected: %v", roster)
	}

	// 另一所学校的学生名单
	st, out = env.uploadRoster("临海职校", "student", "转学名单.csv", otherData)
	if st != http.StatusOK {
		t.Fatalf("upload csv status=%d out=%v", st, out)
	}
	otherRoster, _ := out["data"].(map[string]any)
	otherID, _ := otherRoster["id"].(string)
	if otherID == "" || otherRoster["school"] != "临海职校" {
		t.Fatalf("upload other school unexpected: %v", otherRoster)
	}

	// 教师名单（班级为教师）
	st, out = env.uploadRoster("椒江二职", "teacher", "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload teacher roster status=%d out=%v", st, out)
	}
	teacherRoster, _ := out["data"].(map[string]any)
	teacherID, _ := teacherRoster["id"].(string)
	if teacherRoster["kind"] != "teacher" || teacherRoster["school"] != "" {
		t.Fatalf("teacher roster should be global: %v", teacherRoster)
	}

	// 非法文件被拒绝
	if st, _ := env.uploadRoster("椒江二职", "", "bad.txt", []byte("x")); st != http.StatusBadRequest {
		t.Fatalf("invalid upload status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("椒江二职", "", "bad.json", []byte(`{}`)); st != http.StatusBadRequest {
		t.Fatalf("invalid json roster status=%d, want 400", st)
	}
	if st, _ := env.uploadRoster("椒江二职", "other", "x.csv", []byte("a,b\n1,2\n")); st != http.StatusBadRequest {
		t.Fatalf("invalid kind status=%d, want 400", st)
	}

	tokenA := env.tokenForSchool("椒江二职")
	tokenB := env.tokenForSchool("临海职校")
	// 名单接口必须带机房令牌
	if st, _ := env.getPublicRosters("?school="+url.QueryEscape("椒江二职"), ""); st != http.StatusUnauthorized {
		t.Fatalf("public list without token status=%d, want 401", st)
	}
	st, listOut := env.getPublicRosters("", tokenA)
	if st != 200 || len(listOut.Data.Students) != 2 || len(listOut.Data.Teachers) != 1 || listOut.Data.Teachers[0].Name != "王老师" {
		t.Fatalf("school A: %d %+v", st, listOut)
	}
	st, listOut = env.getPublicRosters("?school="+url.QueryEscape("临海职校"), tokenB)
	if st != 200 || len(listOut.Data.Students) != 1 || listOut.Data.Students[0].Name != "王五" || len(listOut.Data.Teachers) != 0 {
		t.Fatalf("school B: %d %+v", st, listOut)
	}
	if st, _ := env.getPublicRosters("?school="+url.QueryEscape("临海职校"), tokenA); st != http.StatusForbidden {
		t.Fatalf("cross-school: %d", st)
	}
	if st, _ := env.uploadRoster("椒江二职", "", "名单.xlsx", csvData); st != http.StatusBadRequest {
		t.Fatalf("unexpected format: %d", st)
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

	resp, got := env.downloadRoster(rosterID)
	if resp.StatusCode != 200 || !bytes.HasPrefix(got, []byte("\ufeff")) || !strings.Contains(string(got), "S001") || !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d %q", resp.StatusCode, got)
	}

	// 解除已批准绑定后才能改名；改名后重新建立绑定继续验证名单
	env.deleteTokensForSchool("椒江二职")
	// 学校改名同步到名单
	st, out = env.adminJSON("PUT", "/api/admin/schools/"+url.QueryEscape("椒江二职"), map[string]string{"name": "新学校"})
	if st != 200 {
		t.Fatalf("rename school status=%d out=%v", st, out)
	}
	tokenA = env.tokenForSchool("新学校")
	st, listOut = env.getPublicRosters("?school="+url.QueryEscape("新学校"), tokenA)
	if st != 200 || len(listOut.Data.Students) != 2 || len(listOut.Data.Teachers) != 1 || listOut.Data.Students[0].School != "新学校" || listOut.Data.Teachers[0].School != "新学校" {
		t.Fatalf("rename: %d %+v", st, listOut)
	}

	// 学校下还有名单时不能删除
	if st, _ := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("新学校"), nil); st != http.StatusBadRequest {
		t.Fatalf("delete school with rosters status=%d, want 400", st)
	}

	// 删除后下载 404
	if st, out := env.adminJSON("DELETE", "/api/admin/rosters/"+rosterID, nil); st != http.StatusOK {
		t.Fatalf("delete status=%d out=%v", st, out)
	}
	resp, _ = env.downloadRoster(rosterID)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("download after delete status=%d, want 404", resp.StatusCode)
	}
	if st, out := env.adminJSON("DELETE", "/api/admin/rosters/"+teacherID, nil); st != http.StatusOK {
		t.Fatalf("delete teacher roster status=%d out=%v", st, out)
	}
	env.deleteTokensForSchool("新学校")
	if st, out := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("新学校"), nil); st != http.StatusOK {
		t.Fatalf("delete school after rosters removed status=%d out=%v", st, out)
	}
}

func TestRosterUploadRejectsInvalidEntries(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")
	env.createSchool("临海职校")
	cases := []struct {
		name string
		kind string
		body string
	}{
		{"只有表头", "student", "准考证号,姓名\n"},
		{"学生没有考号", "student", "姓名,班级\n张三,计算机1班\n"},
		{"学生没有姓名", "student", "准考证号,班级\nS001,计算机1班\n"},
		{"学生考号重复", "student", "准考证号,姓名\nS001,张三\nS001,李四\n"},
		{"学生跨校", "student", "学校,准考证号,姓名\n临海职校,S001,张三\n"},
		{"教师缺少学校", "teacher", "姓名,班级\n王老师,教师\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			school := "椒江二职"
			if tc.kind == "teacher" {
				school = ""
			}
			if st, out := env.uploadRoster(school, tc.kind, "名单.csv", []byte(tc.body)); st != http.StatusBadRequest {
				t.Fatalf("upload status=%d out=%v, want 400", st, out)
			}
		})
	}
}

func TestTeacherRosterGlobal(t *testing.T) {
	env := setup(t)
	env.login()

	teacherData := []byte("学校,班级,姓名,准考证号\n椒江二职,教师,王老师,T001\n临海职校,教师,李老师,T002\n")
	// 教师名单无需选择学校，也不要求先添加学校
	st, out := env.uploadRoster("", "teacher", "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload global teacher roster status=%d out=%v", st, out)
	}
	roster, _ := out["data"].(map[string]any)
	id, _ := roster["id"].(string)
	if id == "" || roster["kind"] != "teacher" || roster["school"] != "" {
		t.Fatalf("global teacher roster unexpected: %v", roster)
	}
	if _, single := out["data"].(map[string]any); !single {
		t.Fatalf("upload should return a single roster: %v", out)
	}
	env.createSchool("椒江二职")
	env.createSchool("临海职校")
	// 即使传了 school 也全局共享
	if st, out := env.uploadRoster("椒江二职", "teacher", "任课教师名单2.csv", teacherData); st != http.StatusOK {
		t.Fatalf("upload teacher with school status=%d out=%v", st, out)
	} else if r, _ := out["data"].(map[string]any); r["school"] != "" {
		t.Fatalf("teacher roster should ignore school: %v", r)
	}
	// 全局教师名单只向教师机返回本校条目。
	for _, school := range []string{"椒江二职", "临海职校"} {
		st, out := env.getPublicRosters("", env.tokenForSchool(school))
		if st != 200 || len(out.Data.Teachers) != 2 {
			t.Fatalf("%s: %d %+v", school, st, out)
		}
		for _, e := range out.Data.Teachers {
			if e.School != school {
				t.Fatalf("unexpected teacher: %+v", e)
			}
		}
	}
	// 教师名单不受学校删除限制
	env.deleteTokensForSchool("椒江二职")
	if st, out := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("椒江二职"), nil); st != http.StatusOK {
		t.Fatalf("delete school without student rosters status=%d out=%v", st, out)
	}
}

func TestRosterEntryCRUD(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")

	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机2班\n")
	st, out := env.uploadRoster("椒江二职", "", "全校学生名单.csv", csvData)
	if st != http.StatusOK {
		t.Fatalf("upload roster status=%d out=%v", st, out)
	}
	rosterID := out["data"].(map[string]any)["id"].(string)

	// 列表查询
	st, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=student", nil)
	if st != http.StatusOK {
		t.Fatalf("list entries status=%d out=%v", st, out)
	}
	entries := out["data"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries len=%d, want 2: %v", len(entries), entries)
	}
	first := entries[0].(map[string]any)
	firstID := int64(first["id"].(float64))

	// 查询过滤
	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=student&q="+url.QueryEscape("S002"), nil)
	if filtered := out["data"].([]any); len(filtered) != 1 || filtered[0].(map[string]any)["name"] != "李四" {
		t.Fatalf("filtered entries unexpected: %v", out["data"])
	}

	// 新增学生
	st, out = env.adminJSON("POST", "/api/admin/roster-entries", map[string]string{
		"kind": "student", "school": "椒江二职", "class_name": "计算机3班", "name": "王五", "exam_no": "S003", "room_id": "1号机房",
	})
	if st != http.StatusOK {
		t.Fatalf("create entry status=%d out=%v", st, out)
	}
	created := out["data"].(map[string]any)
	createdID := int64(created["id"].(float64))
	if created["exam_no"] != "S003" || created["roster_id"] != rosterID {
		t.Fatalf("created entry unexpected: %v", created)
	}
	// 重复准考证号被拒绝
	if st, _ := env.adminJSON("POST", "/api/admin/roster-entries", map[string]string{
		"kind": "student", "school": "椒江二职", "name": "重复", "exam_no": "S003",
	}); st != http.StatusBadRequest {
		t.Fatalf("duplicate exam_no status=%d, want 400", st)
	}

	// 修改学生
	st, out = env.adminJSON("PUT", "/api/admin/roster-entries/"+strconv.FormatInt(firstID, 10), map[string]string{
		"school": "椒江二职", "class_name": "计算机1班", "name": "张三丰", "exam_no": "S001", "room_id": "2号机房",
	})
	if st != http.StatusOK {
		t.Fatalf("update entry status=%d out=%v", st, out)
	}
	if updated := out["data"].(map[string]any); updated["name"] != "张三丰" || updated["room_id"] != "2号机房" {
		t.Fatalf("updated entry unexpected: %v", updated)
	}

	// 在线编辑后，下一次拉取直接读取更新后的条目。
	_, pulled := env.getPublicRosters("", env.tokenForSchool("椒江二职"))
	found := false
	for _, e := range pulled.Data.Students {
		if e.Name == "张三丰" {
			found = true
		}
	}
	if !found {
		t.Fatalf("updated entry missing: %+v", pulled)
	}

	_, body := env.downloadRoster(rosterID)
	text := string(body)
	for _, want := range []string{"张三丰", "王五", "S003", "2号机房"} {
		if !strings.Contains(text, want) {
			t.Fatalf("roster file not synced, missing %q: %s", want, text)
		}
	}

	// 删除学生
	st, out = env.adminJSON("DELETE", "/api/admin/roster-entries/"+strconv.FormatInt(createdID, 10), nil)
	if st != http.StatusOK {
		t.Fatalf("delete entry status=%d out=%v", st, out)
	}
	_, body = env.downloadRoster(rosterID)
	if strings.Contains(string(body), "王五") {
		t.Fatalf("deleted entry still in roster file: %s", body)
	}
	if st, _ := env.adminJSON("DELETE", "/api/admin/roster-entries/"+strconv.FormatInt(createdID, 10), nil); st != http.StatusNotFound {
		t.Fatalf("delete missing entry status=%d, want 404", st)
	}

	// 教师名单：上传时无准考证号自动生成 TA+4 位数字
	teacherData := []byte("学校,姓名\n椒江二职,钱老师\n")
	st, out = env.uploadRoster("", "teacher", "任课教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload teacher roster status=%d out=%v", st, out)
	}
	teacherRosterID := out["data"].(map[string]any)["id"].(string)
	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=teacher", nil)
	teachers := out["data"].([]any)
	if len(teachers) != 1 {
		t.Fatalf("teacher entries len=%d, want 1: %v", len(teachers), teachers)
	}
	teacher := teachers[0].(map[string]any)
	examNo, _ := teacher["exam_no"].(string)
	if len(examNo) != 6 || !strings.HasPrefix(examNo, "TA") || strings.Trim(examNo[2:], "0123456789") != "" {
		t.Fatalf("teacher auto exam_no = %q, want TA+4 digits", examNo)
	}

	// 新增教师（不填准考证号自动生成）
	st, out = env.adminJSON("POST", "/api/admin/roster-entries", map[string]string{
		"kind": "teacher", "school": "临海职校", "name": "孙老师",
	})
	if st != http.StatusOK {
		t.Fatalf("create teacher status=%d out=%v", st, out)
	}
	createdTeacher := out["data"].(map[string]any)
	createdTeacherID := int64(createdTeacher["id"].(float64))
	if en, _ := createdTeacher["exam_no"].(string); len(en) != 6 || !strings.HasPrefix(en, "TA") {
		t.Fatalf("created teacher exam_no = %q, want TA+4 digits", en)
	}
	// 编辑教师：清空准考证号会按新学校+姓名重新生成
	st, out = env.adminJSON("PUT", "/api/admin/roster-entries/"+strconv.FormatInt(createdTeacherID, 10), map[string]string{
		"school": "临海职校", "name": "孙老师改", "exam_no": "",
	})
	if st != http.StatusOK {
		t.Fatalf("update teacher status=%d out=%v", st, out)
	}
	if en, _ := out["data"].(map[string]any)["exam_no"].(string); len(en) != 6 || !strings.HasPrefix(en, "TA") {
		t.Fatalf("updated teacher exam_no = %q, want TA+4 digits", en)
	}

	// 教师名单文件同步更新
	_, body = env.downloadRoster(teacherRosterID)
	if !strings.Contains(string(body), "孙老师改") || !strings.Contains(string(body), examNo) {
		t.Fatalf("teacher roster file not synced: %s", body)
	}
}

func TestRosterEntryBatchDelete(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")

	studentData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机1班\nS003,王五,计算机2班\n")
	st, out := env.uploadRoster("椒江二职", "student", "学生名单.csv", studentData)
	if st != http.StatusOK {
		t.Fatalf("upload student roster status=%d out=%v", st, out)
	}
	studentRosterID := out["data"].(map[string]any)["id"].(string)

	teacherData := []byte("学校,姓名\n椒江二职,钱老师\n椒江二职,孙老师\n")
	st, out = env.uploadRoster("", "teacher", "教师名单.csv", teacherData)
	if st != http.StatusOK {
		t.Fatalf("upload teacher roster status=%d out=%v", st, out)
	}
	teacherRosterID := out["data"].(map[string]any)["id"].(string)

	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=student", nil)
	studentEntries := out["data"].([]any)
	if len(studentEntries) != 3 {
		t.Fatalf("student entries len=%d, want 3", len(studentEntries))
	}
	studentIDs := map[string]int64{}
	for _, it := range studentEntries {
		e := it.(map[string]any)
		studentIDs[e["name"].(string)] = int64(e["id"].(float64))
	}
	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=teacher", nil)
	teacherEntries := out["data"].([]any)
	if len(teacherEntries) != 2 {
		t.Fatalf("teacher entries len=%d, want 2", len(teacherEntries))
	}
	teacherIDs := map[string]int64{}
	for _, it := range teacherEntries {
		e := it.(map[string]any)
		teacherIDs[e["name"].(string)] = int64(e["id"].(float64))
	}

	// 空列表 / 无效参数
	if st, _ := env.adminJSON("POST", "/api/admin/roster-entries/batch-delete", map[string]any{"ids": []int64{}}); st != http.StatusBadRequest {
		t.Fatalf("batch delete empty status=%d, want 400", st)
	}
	if st, _ := env.adminJSON("POST", "/api/admin/roster-entries/batch-delete", map[string]any{}); st != http.StatusBadRequest {
		t.Fatalf("batch delete missing ids status=%d, want 400", st)
	}

	// 一次跨多份名单批量删除，重复 ID 与不存在的 ID 不影响结果
	ids := []int64{
		studentIDs["张三"], studentIDs["王五"], studentIDs["张三"],
		teacherIDs["钱老师"], 999999,
	}
	st, out = env.adminJSON("POST", "/api/admin/roster-entries/batch-delete", map[string]any{"ids": ids})
	if st != http.StatusOK {
		t.Fatalf("batch delete status=%d out=%v", st, out)
	}
	if deleted, ok := out["data"].(map[string]any)["deleted"].(float64); !ok || int(deleted) != 3 {
		t.Fatalf("batch delete deleted=%v, want 3", out["data"])
	}

	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=student", nil)
	leftStudents := out["data"].([]any)
	if len(leftStudents) != 1 || leftStudents[0].(map[string]any)["name"] != "李四" {
		t.Fatalf("student entries after batch delete unexpected: %v", out["data"])
	}
	_, out = env.adminJSON("GET", "/api/admin/roster-entries?kind=teacher", nil)
	leftTeachers := out["data"].([]any)
	if len(leftTeachers) != 1 || leftTeachers[0].(map[string]any)["name"] != "孙老师" {
		t.Fatalf("teacher entries after batch delete unexpected: %v", out["data"])
	}

	// 两份下载均反映批量删除结果
	_, body := env.downloadRoster(studentRosterID)
	text := string(body)
	if strings.Contains(text, "张三") || strings.Contains(text, "王五") || !strings.Contains(text, "李四") {
		t.Fatalf("student roster file not synced after batch delete: %s", text)
	}
	_, body = env.downloadRoster(teacherRosterID)
	text = string(body)
	if strings.Contains(text, "钱老师") || !strings.Contains(text, "孙老师") {
		t.Fatalf("teacher roster file not synced after batch delete: %s", text)
	}
}

func TestCSVSchoolEntriesAndDownload(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("测试学校")
	data := []byte("\ufeff姓名,准考证号,班级\r\n\"=测试,同学\",00123,一班\r\n")
	st, out := env.uploadRoster("测试学校", "student", "学生.CSV", data)
	if st != 200 {
		t.Fatalf("upload: %d %v", st, out)
	}
	r := out["data"].(map[string]any)
	if r["entry_count"] != float64(1) {
		t.Fatalf("count: %v", r)
	}
	resp, body := env.downloadRoster(r["id"].(string))
	if resp.StatusCode != 200 || !strings.Contains(string(body), "\"'=测试,同学\",00123") {
		t.Fatalf("download: %q", body)
	}
	resp, body = env.getWithToken(env.srv.URL+"/api/roster-entries", env.tokenForSchool("测试学校"))
	if resp.StatusCode != 200 || !bytes.Contains(body, []byte(`"name":"=测试,同学"`)) || !bytes.Contains(body, []byte(`"exam_no":"00123"`)) {
		t.Fatalf("entries: %s", body)
	}
}
