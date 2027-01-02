package httpapi

import (
	"archive/zip"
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

func (e *testEnv) tokenForSchool(school string) string {
	e.t.Helper()
	e.ensureSchool(school)
	tok, err := e.svc.CreateToken(school, "1号机房", "", "")
	if err != nil {
		e.t.Fatalf("create token for %s: %v", school, err)
	}
	return e.bindToken(tok).Token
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
	resp, body := e.getWithToken(e.srv.URL+"/api/rosters"+query, token)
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
	jsonData := []byte(`[{"exam_no":"S003","name":"王五"}]`)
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
	st, out = env.uploadRoster("临海职校", "student", "转学名单.json", jsonData)
	if st != http.StatusOK {
		t.Fatalf("upload json status=%d out=%v", st, out)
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
	// 不传 school 时使用令牌绑定学校
	st, listOut := env.getPublicRosters("", tokenA)
	if st != 200 || len(listOut.Data.Rosters) != 2 {
		t.Fatalf("public list with token unexpected: status=%d out=%+v", st, listOut)
	}
	st, listOut = env.getPublicRosters("?school="+url.QueryEscape("椒江二职"), tokenA)
	if st != 200 || listOut.Code != 0 || len(listOut.Data.Rosters) != 2 {
		t.Fatalf("public rosters unexpected: status=%d out=%+v", st, listOut)
	}
	found := false
	for _, r := range listOut.Data.Rosters {
		if r.Kind == "student" && r.School != "椒江二职" {
			t.Fatalf("unexpected student roster from another school: %+v", r)
		}
		if r.Kind == "teacher" && r.School != "" {
			t.Fatalf("teacher roster should be global: %+v", r)
		}
		if r.ID == rosterID && r.Kind == "student" && r.Title == "全校学生名单" && r.Size == int64(len(csvData)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded roster not in public list: %+v", listOut.Data.Rosters)
	}

	st, listOut = env.getPublicRosters("?school="+url.QueryEscape("椒江二职")+"&kind=teacher", tokenA)
	if st != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != teacherID {
		t.Fatalf("teacher rosters unexpected: status=%d out=%+v", st, listOut)
	}
	if st, _ := env.getPublicRosters("?school="+url.QueryEscape("椒江二职")+"&kind=bad", tokenA); st != http.StatusBadRequest {
		t.Fatalf("invalid kind list status=%d, want 400", st)
	}
	// 其他学校只能拉取自己学校的名单
	st, listOut = env.getPublicRosters("?school="+url.QueryEscape("临海职校")+"&kind=student", tokenB)
	if st != 200 || len(listOut.Data.Rosters) != 1 || listOut.Data.Rosters[0].ID != otherID {
		t.Fatalf("other school rosters unexpected: status=%d out=%+v", st, listOut)
	}
	if st, _ := env.getPublicRosters("?school="+url.QueryEscape("临海职校")+"&kind=student", tokenA); st != http.StatusForbidden {
		t.Fatalf("cross-school roster access status=%d, want 403", st)
	}
	if st, _ := env.getPublicRosters("?school="+url.QueryEscape("不存在的学校")+"&kind=student", tokenA); st != http.StatusForbidden {
		t.Fatalf("unknown school rosters status=%d, want 403", st)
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

	// 名单下载同样需要令牌且仅限本校
	if resp, _ := env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("download without token status=%d, want 401", resp.StatusCode)
	}
	if resp, _ := env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", tokenB); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-school download status=%d, want 403", resp.StatusCode)
	}
	resp, got := env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", tokenA)
	if resp.StatusCode != 200 || !bytes.Equal(got, csvData) {
		t.Fatalf("download status=%d body=%q", resp.StatusCode, got)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment header: %q", resp.Header.Get("Content-Disposition"))
	}
	if resp, _ := env.getWithToken(env.srv.URL+"/api/rosters/"+teacherID+"/download", tokenB); resp.StatusCode != 200 {
		t.Fatalf("global teacher roster download status=%d, want 200", resp.StatusCode)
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
	if st != 200 || len(listOut.Data.Rosters) != 2 {
		t.Fatalf("rosters after rename unexpected: status=%d out=%+v", st, listOut)
	}
	for _, r := range listOut.Data.Rosters {
		if r.Kind == "student" && r.School != "新学校" {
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
	resp, _ = env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", tokenA)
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
	// 每所学校拉取教师名单都能看到同一份全局名单
	for _, school := range []string{"椒江二职", "临海职校"} {
		st, listOut := env.getPublicRosters("?school="+url.QueryEscape(school)+"&kind=teacher", env.tokenForSchool(school))
		if st != 200 || len(listOut.Data.Rosters) != 2 {
			t.Fatalf("public teacher rosters for %s unexpected: status=%d out=%+v", school, st, listOut)
		}
		found := false
		for _, r := range listOut.Data.Rosters {
			if r.ID == id {
				found = true
			}
			if r.School != "" {
				t.Fatalf("teacher roster should have empty school: %+v", r)
			}
		}
		if !found {
			t.Fatalf("global teacher roster missing for %s: %+v", school, listOut.Data.Rosters)
		}
	}
	// 教师名单不受学校删除限制
	env.deleteTokensForSchool("椒江二职")
	if st, out := env.adminJSON("DELETE", "/api/admin/schools/"+url.QueryEscape("椒江二职"), nil); st != http.StatusOK {
		t.Fatalf("delete school without student rosters status=%d out=%v", st, out)
	}
}

func buildTestXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	index := map[string]int{}
	var items []string
	var sheetRows strings.Builder
	for ri, row := range rows {
		rowNum := strconv.Itoa(ri + 1)
		sheetRows.WriteString(`<row r="` + rowNum + `">`)
		for ci, val := range row {
			idx, ok := index[val]
			if !ok {
				idx = len(items)
				index[val] = idx
				items = append(items, val)
			}
			ref := string(rune('A'+ci)) + rowNum
			sheetRows.WriteString(`<c r="` + ref + `" t="s"><v>` + strconv.Itoa(idx) + `</v></c>`)
		}
		sheetRows.WriteString(`</row>`)
	}
	var shared strings.Builder
	shared.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	for _, item := range items {
		shared.WriteString(`<si><t>` + r.Replace(item) + `</t></si>`)
	}
	shared.WriteString(`</sst>`)
	add("xl/sharedStrings.xml", shared.String())
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	add("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+sheetRows.String()+`</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRosterXLSX(t *testing.T) {
	env := setup(t)
	env.login()
	xlsxData := buildTestXLSX(t, [][]string{
		{"学校", "班级", "姓名", "准考证号"},
		{"椒江二职", "教师", "王老师", "T001"},
		{"临海职校", "教师", "李老师", ""},
	})
	st, out := env.uploadRoster("", "teacher", "教师名单.xlsx", xlsxData)
	if st != http.StatusOK {
		t.Fatalf("upload xlsx status=%d out=%v", st, out)
	}
	roster, _ := out["data"].(map[string]any)
	if roster["filename"] != "教师名单.xlsx" || roster["title"] != "教师名单" || roster["kind"] != "teacher" {
		t.Fatalf("xlsx roster unexpected: %v", roster)
	}
	_, entriesOut := env.adminJSON("GET", "/api/admin/roster-entries?kind=teacher", nil)
	entries, _ := entriesOut["data"].([]any)
	if len(entries) != 2 {
		t.Fatalf("xlsx entries len=%d out=%v", len(entries), entriesOut)
	}
	names := map[string]string{}
	for _, it := range entries {
		e := it.(map[string]any)
		names[e["name"].(string)] = e["school"].(string)
	}
	if names["王老师"] != "椒江二职" || names["李老师"] != "临海职校" {
		t.Fatalf("xlsx entries parsed unexpected: %v", names)
	}
	if st, _ := env.uploadRoster("", "teacher", "损坏.xlsx", []byte("not a zip")); st != http.StatusBadRequest {
		t.Fatalf("invalid xlsx status=%d, want 400", st)
	}
	// 数值单元格的准考证号按文本解析
	numXLSX := buildTestXLSXNumbers(t)
	if st, _ := env.uploadRoster("", "teacher", "数值考号.xlsx", numXLSX); st != http.StatusOK {
		t.Fatalf("upload numeric xlsx status=%d", st)
	}
	_, entriesOut = env.adminJSON("GET", "/api/admin/roster-entries?kind=teacher&q="+url.QueryEscape("2026001"), nil)
	entries, _ = entriesOut["data"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["exam_no"] != "2026001" {
		t.Fatalf("numeric exam_no should be text: %v", entriesOut)
	}
}

func buildTestXLSXNumbers(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	add("xl/workbook.xml", `<?xml version="1.0"?><workbook><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0"?><Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`)
	add("xl/worksheets/sheet1.xml", `<?xml version="1.0"?><worksheet><sheetData>`+
		`<row r="1"><c r="A1" t="inlineStr"><is><t>准考证号</t></is></c><c r="B1" t="inlineStr"><is><t>姓名</t></is></c><c r="C1" t="inlineStr"><is><t>学校</t></is></c></row>`+
		`<row r="2"><c r="A2"><v>2026001</v></c><c r="B2" t="inlineStr"><is><t>张三</t></is></c><c r="C2" t="inlineStr"><is><t>椒江二职</t></is></c></row>`+
		`</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRosterEntryCRUD(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")
	token := env.tokenForSchool("椒江二职")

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

	// 名单文件内容已同步
	_, body := env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", token)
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
	_, body = env.getWithToken(env.srv.URL+"/api/rosters/"+rosterID+"/download", token)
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
	_, body = env.getWithToken(env.srv.URL+"/api/rosters/"+teacherRosterID+"/download", token)
	if !strings.Contains(string(body), "孙老师改") || !strings.Contains(string(body), examNo) {
		t.Fatalf("teacher roster file not synced: %s", body)
	}
}

func TestRosterEntryBatchDelete(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")
	token := env.tokenForSchool("椒江二职")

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

	// 两份名单文件均同步重写
	_, body := env.getWithToken(env.srv.URL+"/api/rosters/"+studentRosterID+"/download", token)
	text := string(body)
	if strings.Contains(text, "张三") || strings.Contains(text, "王五") || !strings.Contains(text, "李四") {
		t.Fatalf("student roster file not synced after batch delete: %s", text)
	}
	_, body = env.getWithToken(env.srv.URL+"/api/rosters/"+teacherRosterID+"/download", token)
	text = string(body)
	if strings.Contains(text, "钱老师") || !strings.Contains(text, "孙老师") {
		t.Fatalf("teacher roster file not synced after batch delete: %s", text)
	}
}
