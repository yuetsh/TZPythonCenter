package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tzpythoncenter"
	"tzpythoncenter/internal/model"
	"tzpythoncenter/internal/service"
	"tzpythoncenter/internal/store"
)

type testEnv struct {
	t      *testing.T
	srv    *httptest.Server
	svc    *service.Service
	client *http.Client
	csrf   string
}

func setup(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "center.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := service.New(db, dir, "test", t.Logf)
	if _, _, err := svc.EnsureInitialAdmin("secret1"); err != nil {
		t.Fatalf("init admin: %v", err)
	}
	jar, _ := cookiejar.New(nil)
	h := New(svc, "test-center", tzpythoncenter.WebFS())
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	return &testEnv{t: t, srv: srv, svc: svc, client: &http.Client{Jar: jar}}
}

func testPayload(t *testing.T, roomID, examID string, recs ...model.ReportRecord) []byte {
	t.Helper()
	b := model.ReportBatch{RoomID: roomID, ExamID: examID, BatchID: "batch-1", Records: recs}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sampleRecord(examNo string, revision int, updatedAt string, total float64) model.ReportRecord {
	s := total
	return model.ReportRecord{
		ClientUUID: "uuid-" + examNo, Revision: revision, ExamNo: examNo, Name: "张三", ClassName: "计算机1班",
		RoomID: "room-1", ExamID: "e_001", ExamTitle: "第一次模拟测试",
		SubmittedAt: "2026-12-30T02:00:00Z", UpdatedAt: updatedAt, IP: "192.168.1.20", UA: "Chrome/109",
		Answers: map[string]json.RawMessage{"q1": json.RawMessage(`{"choice":"B"}`), "q5": json.RawMessage(`{"code":"print(1)"}`)},
		Scores: []model.ReportScore{
			{QuestionID: "q1", QType: "single", MaxScore: 5, Score: floatPtr(5), Source: "objective"},
			{QuestionID: "q5", QType: "program", MaxScore: 30, Score: &s, Source: "human", RunStatus: "success", Stdout: "1\n", Comment: "ok"},
		},
		TotalScore: total,
	}
}

func floatPtr(v float64) *float64 { return &v }

func (e *testEnv) postReport(body []byte, token, sig, roomHeader string) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/report", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if sig != "" {
		req.Header.Set("X-Signature", sig)
	}
	if roomHeader != "" {
		req.Header.Set("X-Room-Id", roomHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("post report: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func sign(token string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (e *testEnv) login() {
	e.t.Helper()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret1"})
	resp, err := e.client.Post(e.srv.URL+"/api/admin/login", "application/json", bytes.NewReader(body))
	if err != nil {
		e.t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		e.t.Fatalf("login status %d: %s", resp.StatusCode, b)
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			CSRF string `json:"csrf_token"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Code != 0 || out.Data.CSRF == "" {
		e.t.Fatalf("login unexpected response: %+v", out)
	}
	e.csrf = out.Data.CSRF
}

func (e *testEnv) adminJSON(method, path string, payload any) (int, map[string]any) {
	e.t.Helper()
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", e.csrf)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestReportIngestAuthAndUpsert(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "1号机房", "room-1")
	if err != nil {
		t.Fatal(err)
	}
	body := testPayload(t, "room-1", "e_001", sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35))

	// 无令牌
	if st, _ := env.postReport(body, "", "", "room-1"); st != http.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", st)
	}
	// 错误令牌
	if st, _ := env.postReport(body, "wrong", "", "room-1"); st != http.StatusUnauthorized {
		t.Fatalf("bad token status = %d, want 401", st)
	}
	// 签名错误
	if st, _ := env.postReport(body, tok.Token, "deadbeef", "room-1"); st != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d, want 401", st)
	}
	// 正常上报（带签名）
	st, out := env.postReport(body, tok.Token, sign(tok.Token, body), "room-1")
	if st != http.StatusOK {
		t.Fatalf("ingest status = %d, body=%v", st, out)
	}
	data := out["data"].(map[string]any)
	if int(data["inserted"].(float64)) != 1 || int(data["received"].(float64)) != 1 {
		t.Fatalf("ingest result unexpected: %v", data)
	}
	// 重复同版本 -> ignored
	_, out = env.postReport(body, tok.Token, sign(tok.Token, body), "room-1")
	data = out["data"].(map[string]any)
	if int(data["inserted"].(float64)) != 0 || int(data["ignored"].(float64)) != 1 {
		t.Fatalf("dedup result unexpected: %v", data)
	}
	// 新 revision -> updated
	body2 := testPayload(t, "room-1", "e_001", sampleRecord("S001", 2, "2026-12-30T02:10:00Z", 40))
	_, out = env.postReport(body2, tok.Token, sign(tok.Token, body2), "room-1")
	data = out["data"].(map[string]any)
	if int(data["updated"].(float64)) != 1 {
		t.Fatalf("update result unexpected: %v", data)
	}
	// 旧 revision -> ignored
	body3 := testPayload(t, "room-1", "e_001", sampleRecord("S001", 1, "2026-12-30T02:20:00Z", 1))
	_, out = env.postReport(body3, tok.Token, sign(tok.Token, body3), "room-1")
	data = out["data"].(map[string]any)
	if int(data["ignored"].(float64)) != 1 {
		t.Fatalf("stale result unexpected: %v", data)
	}

	// 管理员查询验证最终数据为 revision 2
	env.login()
	st, out = env.adminJSON("GET", "/api/admin/submissions?room_id=room-1&exam_id=e_001", nil)
	if st != 200 {
		t.Fatalf("list status = %d", st)
	}
	d := out["data"].(map[string]any)
	if int(d["total"].(float64)) != 1 {
		t.Fatalf("total = %v", d["total"])
	}
	st, out = env.adminJSON("GET", "/api/admin/submissions?school="+urlQueryEscape("测试学校"), nil)
	if st != 200 || int(out["data"].(map[string]any)["total"].(float64)) != 1 {
		t.Fatalf("filter by school unexpected: %d %v", st, out)
	}
	st, out = env.adminJSON("GET", "/api/admin/exams?school="+urlQueryEscape("测试学校"), nil)
	if st != 200 || len(out["data"].([]any)) != 1 {
		t.Fatalf("exams by school unexpected: %d %v", st, out)
	}
	items := d["items"].([]any)
	rec := items[0].(map[string]any)
	if rec["total_score"].(float64) != 40 || int(rec["revision"].(float64)) != 2 {
		t.Fatalf("record not updated: %v", rec)
	}
	if rec["school"] != "测试学校" || rec["room_name"] != "1号机房" {
		t.Fatalf("school/room not recorded: %v", rec)
	}
	id := int(rec["id"].(float64))
	st, out = env.adminJSON("GET", "/api/admin/submissions/"+itoa(id), nil)
	if st != 200 {
		t.Fatalf("detail status = %d", st)
	}
	detail := out["data"].(map[string]any)
	if detail["exam_no"] != "S001" || detail["answers"].(map[string]any)["q1"] == nil {
		t.Fatalf("detail unexpected: %v", detail)
	}
	scores := detail["scores"].([]any)
	if len(scores) != 2 || scores[1].(map[string]any)["stdout"] != "1\n" {
		t.Fatalf("scores unexpected: %v", scores)
	}

	// 导出
	st, out = env.adminJSON("GET", "/api/admin/export/submissions.json?room_id=room-1&exam_id=e_001", nil)
	if st != 200 || out["records"] == nil {
		t.Fatalf("export json unexpected: %d %v", st, out)
	}
	req, _ := http.NewRequest("GET", env.srv.URL+"/api/admin/export/submissions.csv?room_id=room-1", nil)
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csvBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.HasPrefix(csvBody, []byte{0xef, 0xbb, 0xbf}) || !strings.Contains(string(csvBody), "S001") || !strings.Contains(string(csvBody), "q5_得分") {
		t.Fatalf("csv export unexpected: %s", csvBody)
	}

	// 批次日志包含成功与被拒绝
	_, out = env.adminJSON("GET", "/api/admin/batches", nil)
	batches := out["data"].([]any)
	if len(batches) < 5 {
		t.Fatalf("batches count = %d", len(batches))
	}
}

func TestReportValidation(t *testing.T) {
	env := setup(t)
	tok, _ := env.svc.CreateToken("", "", "global", "")
	// 空 records
	body := testPayload(t, "room-x", "e_001")
	if st, _ := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusBadRequest {
		t.Fatalf("empty records status = %d, want 400", st)
	}
	// 缺 exam_no
	rec := sampleRecord("", 1, "2026-12-30T02:05:00Z", 10)
	body = testPayload(t, "room-x", "e_001", rec)
	if st, _ := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusBadRequest {
		t.Fatalf("missing exam_no status = %d, want 400", st)
	}
	// 非法 JSON
	if st, _ := env.postReport([]byte("{bad"), tok.Token, "", ""); st != http.StatusBadRequest {
		t.Fatalf("bad json status = %d, want 400", st)
	}
	// 全局令牌 + 记录缺 room_id 时使用 X-Room-Id
	rec = sampleRecord("S002", 1, "2026-12-30T02:05:00Z", 10)
	rec.RoomID = ""
	body = testPayload(t, "", "e_001", rec)
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), "room-hdr"); st != http.StatusOK {
		t.Fatalf("header room ingest status = %d %v", st, out)
	}
	d, err := env.svc.GetSubmission(1)
	if err != nil || d.RoomID != "room-hdr" {
		t.Fatalf("expected room-hdr, got %+v err=%v", d, err)
	}
}

func TestAdminAuthAndTokens(t *testing.T) {
	env := setup(t)
	// 未登录
	if st, _ := env.adminJSON("GET", "/api/admin/info", nil); st != http.StatusUnauthorized {
		t.Fatalf("unauth admin status = %d", st)
	}
	// 错误密码
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})
	resp, err := http.Post(env.srv.URL+"/api/admin/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Fatalf("wrong password should fail")
	}

	env.login()
	// 先添加学校，才能在学校下添加机房
	st, out := env.adminJSON("POST", "/api/admin/tokens", map[string]string{"school": "测试学校", "room_name": "1号机房"})
	if st != http.StatusBadRequest {
		t.Fatalf("create token without school should fail: %d %v", st, out)
	}
	st, out = env.adminJSON("POST", "/api/admin/schools", map[string]string{"name": "测试学校"})
	if st != 200 || out["data"].(map[string]any)["name"] != "测试学校" {
		t.Fatalf("create school status = %d %v", st, out)
	}
	if st, _ = env.adminJSON("POST", "/api/admin/schools", map[string]string{"name": "测试学校"}); st != http.StatusBadRequest {
		t.Fatalf("duplicate school status = %d, want 400", st)
	}
	_, out = env.adminJSON("GET", "/api/admin/schools", nil)
	if schools := out["data"].([]any); len(schools) != 1 || schools[0].(map[string]any)["name"] != "测试学校" {
		t.Fatalf("schools list unexpected: %v", out["data"])
	}
	// 创建令牌需要 CSRF
	st, out = env.adminJSON("POST", "/api/admin/tokens", map[string]string{"school": "测试学校", "room_name": "1号机房"})
	if st != 200 {
		t.Fatalf("create token status = %d %v", st, out)
	}
	tokData := out["data"].(map[string]any)
	if len(tokData["token"].(string)) < 32 {
		t.Fatalf("token too short: %v", tokData)
	}
	if tokData["school"] != "测试学校" || tokData["room_name"] != "1号机房" {
		t.Fatalf("token school/room unexpected: %v", tokData)
	}
	putID := itoa(int(tokData["id"].(float64)))
	st, out = env.adminJSON("PUT", "/api/admin/tokens/"+putID, map[string]string{"school": "测试学校", "room_name": "2号机房"})
	if st != 200 || out["data"].(map[string]any)["room_name"] != "2号机房" {
		t.Fatalf("update token unexpected: %d %v", st, out)
	}
	// 学校下有机房时不能删除学校
	if st, _ = env.adminJSON("DELETE", "/api/admin/schools/"+urlQueryEscape("测试学校"), nil); st != http.StatusBadRequest {
		t.Fatalf("delete school with room status = %d, want 400", st)
	}
	// 学校改名同步到机房
	st, out = env.adminJSON("PUT", "/api/admin/schools/"+urlQueryEscape("测试学校"), map[string]string{"name": "新学校"})
	if st != 200 || out["data"].(map[string]any)["name"] != "新学校" {
		t.Fatalf("rename school unexpected: %d %v", st, out)
	}
	_, out = env.adminJSON("GET", "/api/admin/tokens", nil)
	list := out["data"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["school"] != "新学校" {
		t.Fatalf("tokens after rename len = %d data=%v", len(list), list)
	}
	id := int(tokData["id"].(float64))
	st, out = env.adminJSON("DELETE", "/api/admin/tokens/"+itoa(id), nil)
	if st != 200 {
		t.Fatalf("delete token status = %d %v", st, out)
	}
	_, out = env.adminJSON("GET", "/api/admin/tokens", nil)
	if len(out["data"].([]any)) != 0 {
		t.Fatalf("token not deleted")
	}
	if st, out = env.adminJSON("DELETE", "/api/admin/schools/"+urlQueryEscape("新学校"), nil); st != 200 {
		t.Fatalf("delete empty school status = %d %v", st, out)
	}

	// 改密
	st, out = env.adminJSON("POST", "/api/admin/password", map[string]string{"old_password": "secret1", "new_password": "secret2"})
	if st != 200 {
		t.Fatalf("change password status = %d %v", st, out)
	}
	if !env.svc.CheckAdminLogin("admin", "secret2") {
		t.Fatalf("password not changed")
	}

	// 概览
	st, out = env.adminJSON("GET", "/api/admin/info", nil)
	if st != 200 || out["data"].(map[string]any)["app_name"] != "test-center" {
		t.Fatalf("info unexpected: %d %v", st, out)
	}
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), " ", "%20")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestClearAllData(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	body := testPayload(t, "room-1", "e_001", sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35))
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusOK {
		t.Fatalf("ingest status = %d %v", st, out)
	}
	env.login()
	if st, _ := env.adminJSON("POST", "/api/admin/clear-data", map[string]string{"confirm": "wrong"}); st != http.StatusBadRequest {
		t.Fatalf("wrong confirm status = %d, want 400", st)
	}
	st, out := env.adminJSON("POST", "/api/admin/clear-data", map[string]string{"confirm": "DELETE_ALL"})
	if st != http.StatusOK {
		t.Fatalf("clear status = %d %v", st, out)
	}
	data := out["data"].(map[string]any)
	if int(data["submissions"].(float64)) != 1 || int(data["batches"].(float64)) != 1 || int(data["tokens"].(float64)) != 1 || int(data["schools"].(float64)) != 1 {
		t.Fatalf("clear result unexpected: %v", data)
	}
	if schools, _ := env.svc.ListSchools(); len(schools) != 0 {
		t.Fatalf("schools not cleared")
	}
	if n, _ := env.svc.ListTokens(); len(n) != 0 {
		t.Fatalf("tokens not cleared")
	}
	if rooms, _ := env.svc.ListRooms(); len(rooms) != 0 {
		t.Fatalf("submissions not cleared")
	}
}

func TestReportIngestByRoomBinding(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("台州市第一职业技术学校"); err != nil {
		t.Fatal(err)
	}
	initial, err := env.svc.CreateToken("台州市第一职业技术学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rec := sampleRecord("S100", 1, "2026-12-30T03:00:00Z", 35)
	rec.ExamID = "e_002"
	body, err := json.Marshal(model.ReportBatch{
		School: "台州市第一职业技术学校", RoomName: "1号机房",
		ExamID: "e_002", BatchID: "batch-bind-1", Records: []model.ReportRecord{rec},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 未绑定机房、未带令牌，拒绝上报
	if st, out := env.postReport(body, "", "", ""); st != http.StatusUnauthorized {
		t.Fatalf("no-token ingest status = %d %v", st, out)
	}

	ticket, err := env.svc.CreateBindClaim(service.BindClaimInput{
		School: "台州市第一职业技术学校", RoomName: "1号机房",
		ClientName: "teacher-pc", ClientIP: "127.0.0.1", UserAgent: "test", Remark: "张老师",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ticket.Status != "approved" {
		t.Fatalf("first bind should auto-approve: %+v", ticket)
	}
	bs, err := env.svc.BindClaimStatus(ticket.ClaimID, ticket.PollToken)
	if err != nil || bs.Status != "approved" || bs.Token == "" {
		t.Fatalf("bind status approved = %+v err=%v", bs, err)
	}
	if _, err := env.svc.BindClaimStatus(ticket.ClaimID, "wrong-token"); err == nil {
		t.Fatalf("wrong poll token should fail")
	}
	list, err := env.svc.ListRoomBindings()
	if err != nil || len(list) != 1 || list[0].Status != "approved" || list[0].Remark != "张老师" {
		t.Fatalf("bindings = %+v err=%v", list, err)
	}
	boundToken := bs.Token

	// 绑定后使用下发的令牌上报成功
	if st, out := env.postReport(body, boundToken, sign(boundToken, body), ""); st != http.StatusOK {
		t.Fatalf("bound ingest status = %d %v", st, out)
	}
	// 同版本重复 -> ignored
	if _, out := env.postReport(body, boundToken, sign(boundToken, body), ""); out["data"] != nil {
		d := out["data"].(map[string]any)
		if int(d["ignored"].(float64)) != 1 {
			t.Fatalf("dedup result unexpected: %v", d)
		}
	}
	// 确认绑定前创建的令牌已轮换失效
	if st, _ := env.postReport(body, initial.Token, sign(initial.Token, body), ""); st != http.StatusUnauthorized {
		t.Fatalf("old token should be invalidated, status = %d", st)
	}

	env.login()
	st, out := env.adminJSON("GET", "/api/admin/submissions?exam_id=e_002", nil)
	if st != 200 {
		t.Fatalf("list status = %d", st)
	}
	items := out["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %v", items)
	}
	got := items[0].(map[string]any)
	if got["school"] != "台州市第一职业技术学校" || got["room_name"] != "1号机房" {
		t.Fatalf("school/room unexpected: %v", got)
	}
	_, out = env.adminJSON("GET", "/api/admin/tokens", nil)
	toks := out["data"].([]any)
	if len(toks) != 1 || toks[0].(map[string]any)["bound"] != true {
		t.Fatalf("token binding state unexpected: %v", toks)
	}

	// 解除绑定后原令牌失效，状态变为 revoked
	if err := env.svc.UnbindRoom(initial.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if st, _ := env.postReport(body, boundToken, sign(boundToken, body), ""); st != http.StatusUnauthorized {
		t.Fatalf("unbound token should be invalid, status = %d", st)
	}
	bs, err = env.svc.BindClaimStatus(ticket.ClaimID, ticket.PollToken)
	if err != nil || bs.Status != "revoked" {
		t.Fatalf("bind status revoked = %+v err=%v", bs, err)
	}
}

func TestClientIPBehindProxy(t *testing.T) {
	// 来自己方反向代理（内网地址）时采用 X-Forwarded-For 首地址
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "172.18.0.2:12345"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 172.18.0.2")
	if got := clientIP(req); got != "203.0.113.9" {
		t.Fatalf("proxied clientIP = %q", got)
	}
	req.Header.Del("X-Forwarded-For")
	req.Header.Set("X-Real-IP", "203.0.113.10")
	if got := clientIP(req); got != "203.0.113.10" {
		t.Fatalf("X-Real-IP clientIP = %q", got)
	}
	// 公网直连不信任转发头，防止伪造
	direct := httptest.NewRequest("GET", "/", nil)
	direct.RemoteAddr = "203.0.113.50:12345"
	direct.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(direct); got != "203.0.113.50" {
		t.Fatalf("direct clientIP = %q", got)
	}
}

func TestRebindReleasesPreviousRoom(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	ta, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tb, err := env.svc.CreateToken("测试学校", "2号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tc, err := env.svc.CreateToken("测试学校", "3号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}

	bound := func(roomID, roomName, prevRoom, prevToken string) service.BindTicket {
		t.Helper()
		tk, err := env.svc.CreateBindClaim(service.BindClaimInput{
			School: "测试学校", RoomName: roomName, RoomID: roomID, ClientName: "pc-1",
			PreviousRoomID: prevRoom, PreviousToken: prevToken,
		})
		if err != nil {
			t.Fatal(err)
		}
		return tk
	}
	tokenOf := func(tk service.BindTicket) string {
		t.Helper()
		bs, err := env.svc.BindClaimStatus(tk.ClaimID, tk.PollToken)
		if err != nil || bs.Status != "approved" || bs.Token == "" {
			t.Fatalf("binding status = %+v err=%v", bs, err)
		}
		return bs.Token
	}
	tokensState := func() map[string]bool {
		t.Helper()
		list, err := env.svc.ListTokens()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, tk := range list {
			out[tk.RoomName] = tk.Bound
		}
		return out
	}

	claimA := bound(ta.RoomID, "1号机房", "", "")
	tokenA := tokenOf(claimA)
	// 换绑到未绑定的 2 号机房：没有他人冲突，自动通过，并释放本机原 1 号机房绑定
	claimB := bound(tb.RoomID, "2号机房", ta.RoomID, tokenA)
	if claimB.Status != "approved" {
		t.Fatalf("rebind to unbound room should auto-approve: %+v", claimB)
	}
	_ = tokenOf(claimB)
	state := tokensState()
	if state["1号机房"] || !state["2号机房"] {
		t.Fatalf("previous room should be released: %v", state)
	}
	if bs, err := env.svc.BindClaimStatus(claimA.ClaimID, claimA.PollToken); err != nil || bs.Status != "revoked" {
		t.Fatalf("old claim should be revoked: %+v err=%v", bs, err)
	}

	// 旧令牌不匹配时不能释放原机房（防止冒充解除他人绑定）
	claimC := bound(tc.RoomID, "3号机房", tb.RoomID, "wrong-token")
	if claimC.Status != "approved" {
		t.Fatalf("bind to unbound room should auto-approve: %+v", claimC)
	}
	if state = tokensState(); !state["2号机房"] || !state["3号机房"] {
		t.Fatalf("mismatched previous token must not release old room: %v", state)
	}

	// 换绑到已被其他教师机绑定的机房：冲突待裁决，管理员通过后同样释放旧机房
	conflict := bound(tb.RoomID, "2号机房", tc.RoomID, tokenOf(claimC))
	if conflict.Status != "pending" {
		t.Fatalf("rebind to occupied room should be pending: %+v", conflict)
	}
	list, err := env.svc.ListRoomBindings()
	if err != nil {
		t.Fatal(err)
	}
	var pendingID int64
	for _, b := range list {
		if b.Status == "pending" {
			pendingID = b.ID
		}
	}
	if pendingID == 0 {
		t.Fatalf("pending conflict binding not found: %+v", list)
	}
	if err := env.svc.ApproveRoomBinding(pendingID, "admin"); err != nil {
		t.Fatal(err)
	}
	if state = tokensState(); state["3号机房"] || !state["2号机房"] {
		t.Fatalf("approval should release previous room: %v", state)
	}
}

func TestSelfUnbindRoom(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tk, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	claim, err := env.svc.CreateBindClaim(service.BindClaimInput{School: "测试学校", RoomName: "1号机房", RoomID: tk.RoomID, ClientName: "pc"})
	if err != nil || claim.Status != "approved" {
		t.Fatalf("claim = %+v err=%v", claim, err)
	}
	bs, err := env.svc.BindClaimStatus(claim.ClaimID, claim.PollToken)
	if err != nil || bs.Token == "" {
		t.Fatalf("bind status = %+v err=%v", bs, err)
	}
	// 凭据不匹配不能解除
	if err := env.svc.SelfUnbindRoom(tk.RoomID, "wrong-token", "", ""); err == nil {
		t.Fatalf("wrong token should fail")
	}
	if err := env.svc.SelfUnbindRoom(tk.RoomID, bs.Token, "", ""); err != nil {
		t.Fatal(err)
	}
	list, err := env.svc.ListTokens()
	if err != nil || len(list) != 1 || list[0].Bound {
		t.Fatalf("token should be unbound after self unbind: %+v err=%v", list, err)
	}
	if bs, err := env.svc.BindClaimStatus(claim.ClaimID, claim.PollToken); err != nil || bs.Status != "revoked" || bs.Token != "" {
		t.Fatalf("claim should be revoked: %+v err=%v", bs, err)
	}

	// 待裁决申请可凭 claim 凭据撤销
	tk2, err := env.svc.CreateToken("测试学校", "2号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := env.svc.CreateBindClaim(service.BindClaimInput{School: "测试学校", RoomName: "2号机房", RoomID: tk2.RoomID})
	if err != nil || first.Status != "approved" {
		t.Fatalf("first claim = %+v err=%v", first, err)
	}
	second, err := env.svc.CreateBindClaim(service.BindClaimInput{School: "测试学校", RoomName: "2号机房", RoomID: tk2.RoomID})
	if err != nil || second.Status != "pending" {
		t.Fatalf("second claim should be pending: %+v err=%v", second, err)
	}
	if err := env.svc.SelfUnbindRoom("", "", second.ClaimID, "wrong-poll"); err == nil {
		t.Fatalf("wrong poll token should fail")
	}
	if err := env.svc.SelfUnbindRoom("", "", second.ClaimID, second.PollToken); err != nil {
		t.Fatal(err)
	}
	if bs, err := env.svc.BindClaimStatus(second.ClaimID, second.PollToken); err != nil || bs.Status != "revoked" {
		t.Fatalf("pending claim should be revoked: %+v err=%v", bs, err)
	}
	if list, _ := env.svc.ListTokens(); len(list) != 2 || !list[0].Bound {
		t.Fatalf("first binding should stay bound: %+v", list)
	}
}

func TestPublicDirectory(t *testing.T) {
	env := setup(t)

	// 尚未上报时返回空目录
	resp, err := http.Get(env.srv.URL + "/api/directory")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			Schools []string                `json:"schools"`
			Rooms   []service.DirectoryRoom `json:"rooms"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if resp.StatusCode != 200 || out.Code != 0 || out.Data.Schools == nil || len(out.Data.Schools) != 0 || len(out.Data.Rooms) != 0 {
		t.Fatalf("empty directory unexpected: status=%d out=%+v", resp.StatusCode, out)
	}

	// 管理员登记学校与机房后，公开目录可拉取（含机房 ID）
	if _, err := env.svc.CreateSchool("台州市第一职业技术学校"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateToken("台州市第一职业技术学校", "1号机房", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateSchool("台州市第二职业技术学校"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateToken("台州市第二职业技术学校", "2号机房", "", ""); err != nil {
		t.Fatal(err)
	}

	resp, err = http.Get(env.srv.URL + "/api/directory")
	if err != nil {
		t.Fatal(err)
	}
	out.Code, out.Data.Schools, out.Data.Rooms = 0, nil, nil
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if resp.StatusCode != 200 || out.Code != 0 {
		t.Fatalf("directory status=%d out=%+v", resp.StatusCode, out)
	}
	if len(out.Data.Schools) != 2 || out.Data.Schools[0] != "台州市第一职业技术学校" || out.Data.Schools[1] != "台州市第二职业技术学校" {
		t.Fatalf("schools = %v", out.Data.Schools)
	}
	if len(out.Data.Rooms) != 2 || out.Data.Rooms[0].RoomName != "1号机房" || out.Data.Rooms[1].RoomName != "2号机房" {
		t.Fatalf("rooms = %+v", out.Data.Rooms)
	}
	if out.Data.Rooms[0].RoomID == "" || out.Data.Rooms[1].RoomID == "" || out.Data.Rooms[0].RoomID == out.Data.Rooms[1].RoomID {
		t.Fatalf("room ids unexpected: %+v", out.Data.Rooms)
	}
}

func TestDirectoryIncludesSchoolWithoutRooms(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("尚无机房的学校"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(env.srv.URL + "/api/directory")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Code int `json:"code"`
		Data struct {
			Schools []string                `json:"schools"`
			Rooms   []service.DirectoryRoom `json:"rooms"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.Schools) != 1 || out.Data.Schools[0] != "尚无机房的学校" || len(out.Data.Rooms) != 0 {
		t.Fatalf("directory unexpected: %+v", out.Data)
	}
	// 删除空学校后目录中不再出现
	if err := env.svc.DeleteSchool("尚无机房的学校"); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Get(env.srv.URL + "/api/directory")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	out.Data.Schools, out.Data.Rooms = nil, nil
	_ = json.NewDecoder(resp2.Body).Decode(&out)
	if len(out.Data.Schools) != 0 || len(out.Data.Rooms) != 0 {
		t.Fatalf("directory after delete unexpected: %+v", out.Data)
	}
}

func TestReportSessionDistinctAndFilter(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "1号机房", "room-1")
	if err != nil {
		t.Fatal(err)
	}
	recA := sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35)
	recA.SessionID = "sess-a"
	recA.SessionName = "上午场"
	bodyA, _ := json.Marshal(model.ReportBatch{
		RoomID: "room-1", SessionID: "sess-a", SessionName: "上午场", ExamID: "e_001", BatchID: "batch-a",
		Records: []model.ReportRecord{recA},
	})
	if st, out := env.postReport(bodyA, tok.Token, sign(tok.Token, bodyA), "room-1"); st != http.StatusOK {
		t.Fatalf("ingest session A status = %d %v", st, out)
	}
	recB := sampleRecord("S001", 1, "2026-12-30T03:05:00Z", 42)
	recB.SessionID = "sess-b"
	recB.SessionName = "下午场"
	bodyB, _ := json.Marshal(model.ReportBatch{
		RoomID: "room-1", SessionID: "sess-b", SessionName: "下午场", ExamID: "e_001", BatchID: "batch-b",
		Records: []model.ReportRecord{recB},
	})
	if st, out := env.postReport(bodyB, tok.Token, sign(tok.Token, bodyB), "room-1"); st != http.StatusOK {
		t.Fatalf("ingest session B status = %d %v", st, out)
	}
	// 同场次再次上报更高 revision 才更新
	recB2 := recB
	recB2.Revision = 2
	recB2.TotalScore = 50
	bodyB2, _ := json.Marshal(model.ReportBatch{
		RoomID: "room-1", SessionID: "sess-b", SessionName: "下午场", ExamID: "e_001", BatchID: "batch-b2",
		Records: []model.ReportRecord{recB2},
	})
	_, out := env.postReport(bodyB2, tok.Token, sign(tok.Token, bodyB2), "room-1")
	if int(out["data"].(map[string]any)["updated"].(float64)) != 1 {
		t.Fatalf("update session B unexpected: %v", out)
	}

	env.login()
	_, out = env.adminJSON("GET", "/api/admin/submissions?room_id=room-1&exam_id=e_001", nil)
	d := out["data"].(map[string]any)
	if int(d["total"].(float64)) != 2 {
		t.Fatalf("same exam two sessions total = %v", d["total"])
	}
	_, out = env.adminJSON("GET", "/api/admin/submissions?session_id=sess-b", nil)
	d = out["data"].(map[string]any)
	if int(d["total"].(float64)) != 1 {
		t.Fatalf("filter session_b total = %v", d["total"])
	}
	got := d["items"].([]any)[0].(map[string]any)
	if got["session_id"] != "sess-b" || got["session_name"] != "下午场" || got["total_score"].(float64) != 50 {
		t.Fatalf("session b record unexpected: %v", got)
	}
	_, out = env.adminJSON("GET", "/api/admin/exams?room_id=room-1", nil)
	exams := out["data"].([]any)
	if len(exams) != 2 {
		t.Fatalf("exams should split by session: %v", exams)
	}
	_, out = env.adminJSON("GET", "/api/admin/export/submissions.json?session_id=sess-a", nil)
	recs := out["records"].([]any)
	if len(recs) != 1 || recs[0].(map[string]any)["session_id"] != "sess-a" || recs[0].(map[string]any)["session_name"] != "上午场" {
		t.Fatalf("export session unexpected: %v", out)
	}
	_, out = env.adminJSON("GET", "/api/admin/batches", nil)
	found := false
	for _, b := range out["data"].([]any) {
		bm := b.(map[string]any)
		if bm["batch_id"] == "batch-a" && bm["session_id"] == "sess-a" && bm["session_name"] == "上午场" {
			found = true
		}
	}
	if !found {
		t.Fatalf("batch session not recorded: %v", out["data"])
	}
}

func TestHTTPRoomBindingFlow(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateToken("测试学校", "1号机房", "", ""); err != nil {
		t.Fatal(err)
	}
	postJSON := func(path string, payload any, out any) int {
		b, _ := json.Marshal(payload)
		resp, err := http.Post(env.srv.URL+path, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}
	var bindOut struct {
		Code int `json:"code"`
		Data struct {
			ClaimID   string `json:"claim_id"`
			PollToken string `json:"poll_token"`
			Status    string `json:"status"`
		} `json:"data"`
	}
	if st := postJSON("/api/rooms/bind", map[string]string{"school": "测试学校", "room_name": "1号机房", "room_id": "", "client_name": "pc-1"}, &bindOut); st != 200 || bindOut.Data.Status != "approved" || bindOut.Data.ClaimID == "" || bindOut.Data.PollToken == "" {
		t.Fatalf("first bind should auto-approve status=%d out=%+v", st, bindOut)
	}
	var statusOut struct {
		Code int `json:"code"`
		Data struct {
			Status string `json:"status"`
			Token  string `json:"token"`
		} `json:"data"`
	}
	if st := postJSON("/api/rooms/bind/status", map[string]string{"claim_id": bindOut.Data.ClaimID, "poll_token": bindOut.Data.PollToken}, &statusOut); st != 200 || statusOut.Data.Status != "approved" || statusOut.Data.Token == "" {
		t.Fatalf("status approved=%d out=%+v", st, statusOut)
	}
	firstToken := statusOut.Data.Token
	firstClaim := bindOut.Data

	// 已绑定机房再次申请 -> 冲突，转 pending 待管理员裁决
	var conflictOut struct {
		Code int `json:"code"`
		Data struct {
			ClaimID   string `json:"claim_id"`
			PollToken string `json:"poll_token"`
			Status    string `json:"status"`
		} `json:"data"`
	}
	if st := postJSON("/api/rooms/bind", map[string]string{"school": "测试学校", "room_name": "1号机房", "room_id": "", "client_name": "pc-2"}, &conflictOut); st != 200 || conflictOut.Data.Status != "pending" {
		t.Fatalf("conflict bind should be pending status=%d out=%+v", st, conflictOut)
	}

	env.login()
	_, list := env.adminJSON("GET", "/api/admin/room-bindings", nil)
	items := list["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("bindings=%v", items)
	}
	var pendingID int
	for _, it := range items {
		m := it.(map[string]any)
		if m["status"] == "pending" && m["client_name"] == "pc-2" {
			if m["bound_name"] != "pc-1" {
				t.Fatalf("conflict should show current bound client: %v", m)
			}
			pendingID = int(m["id"].(float64))
		}
	}
	if pendingID == 0 {
		t.Fatalf("pending conflict binding not found: %v", items)
	}
	if st, out := env.adminJSON("POST", "/api/admin/room-bindings/"+itoa(pendingID)+"/approve", nil); st != 200 {
		t.Fatalf("approve status=%d out=%v", st, out)
	}
	statusOut.Data.Token = ""
	if st := postJSON("/api/rooms/bind/status", map[string]string{"claim_id": conflictOut.Data.ClaimID, "poll_token": conflictOut.Data.PollToken}, &statusOut); st != 200 || statusOut.Data.Status != "approved" || statusOut.Data.Token == "" || statusOut.Data.Token == firstToken {
		t.Fatalf("conflict approved=%d out=%+v", st, statusOut)
	}
	// 原绑定被新通过的解绑（令牌已轮换）
	firstStatus := statusOut
	firstStatus.Data.Token = ""
	if st := postJSON("/api/rooms/bind/status", map[string]string{"claim_id": firstClaim.ClaimID, "poll_token": firstClaim.PollToken}, &firstStatus); st != 200 || firstStatus.Data.Status != "revoked" {
		t.Fatalf("old binding should be revoked=%d out=%+v", st, firstStatus)
	}
	if st, out := env.adminJSON("POST", "/api/admin/tokens/1/unbind", nil); st != 200 {
		t.Fatalf("unbind status=%d out=%v", st, out)
	}
	statusOut.Data.Token = ""
	if st := postJSON("/api/rooms/bind/status", map[string]string{"claim_id": conflictOut.Data.ClaimID, "poll_token": conflictOut.Data.PollToken}, &statusOut); st != 200 || statusOut.Data.Status != "revoked" || statusOut.Data.Token != "" {
		t.Fatalf("status revoked=%d out=%+v", st, statusOut)
	}
}

func TestHTTPApproveAllRoomBindings(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("学校A"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateSchool("学校B"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateToken("学校A", "301", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.CreateToken("学校B", "301", "", ""); err != nil {
		t.Fatal(err)
	}
	tickets := make([]service.BindTicket, 0, 3)
	for _, req := range []struct{ school, room string }{{"学校A", "301"}, {"学校A", "301"}, {"学校B", "301"}} {
		tk, err := env.svc.CreateBindClaim(service.BindClaimInput{School: req.school, RoomName: req.room, ClientName: "pc", ClientIP: "127.0.0.1", UserAgent: "ua"})
		if err != nil {
			t.Fatal(err)
		}
		tickets = append(tickets, tk)
	}
	env.login()
	st, out := env.adminJSON("POST", "/api/admin/room-bindings/approve-all", nil)
	if st != 200 {
		t.Fatalf("approve-all status=%d out=%v", st, out)
	}
	data := out["data"].(map[string]any)
	// 学校A、学校B 首次申请均已自动通过，仅学校A 的重复申请为冲突待裁决
	if tickets[0].Status != "approved" || tickets[1].Status != "pending" || tickets[2].Status != "approved" {
		t.Fatalf("ticket statuses unexpected: %+v", tickets)
	}
	if data["approved"].(float64) != 1 || data["skipped"].(float64) != 0 {
		t.Fatalf("approve-all result unexpected: %v", data)
	}
	// 同一机房的两条申请只通过最新一条（教师机本地记录），较早的申请被撤销；两个机房均已返回令牌。
	statuses := []string{}
	for _, tk := range tickets {
		bs, err := env.svc.BindClaimStatus(tk.ClaimID, tk.PollToken)
		if err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, bs.Status)
		if bs.Status == "approved" && bs.Token == "" {
			t.Fatalf("approved binding missing token: %+v", bs)
		}
	}
	if statuses[0] != "revoked" || statuses[1] != "approved" || statuses[2] != "approved" {
		t.Fatalf("unexpected statuses: %v", statuses)
	}
	// 没有待确认申请时再调用应安全返回 0。
	st, out = env.adminJSON("POST", "/api/admin/room-bindings/approve-all", nil)
	if st != 200 || out["data"].(map[string]any)["approved"].(float64) != 0 {
		t.Fatalf("second approve-all status=%d out=%v", st, out)
	}
}

func TestReportPaperSnapshotRoundTrip(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "1号机房", "room-1")
	if err != nil {
		t.Fatal(err)
	}
	trimTrue := true
	batch := model.ReportBatch{
		RoomID: "room-1", ExamID: "e_001", BatchID: "batch-paper-1", MultiplePartial: true,
		Questions: []model.ReportQuestion{
			{
				ID: "q1", Type: "single", Stem: "下列说法正确的是？", Score: 5,
				Options: []model.ReportOption{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}},
				Answer:  json.RawMessage(`["B"]`),
			},
			{
				ID: "q2", Type: "blank", Stem: "补全代码", Score: 6,
				Blanks:       []model.ReportBlank{{Accept: []string{"print(1)", "print( 1 )"}, IgnoreCase: false, Trim: &trimTrue}},
				CodeTemplate: "for i in range(2):\n    {{1}}",
			},
		},
		Records: []model.ReportRecord{sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 11)},
	}
	body, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), "room-1"); st != http.StatusOK {
		t.Fatalf("ingest status = %d %v", st, out)
	}

	d, err := env.svc.GetSubmission(1)
	if err != nil {
		t.Fatal(err)
	}
	if d.Paper == nil || !d.Paper.MultiplePartial || len(d.Paper.Questions) != 2 {
		t.Fatalf("paper not stored: %+v", d.Paper)
	}
	q1 := d.Paper.Questions[0]
	if q1.Stem != "下列说法正确的是？" || len(q1.Options) != 2 || string(q1.Answer) != `["B"]` {
		t.Fatalf("q1 snapshot unexpected: %+v", q1)
	}
	q2 := d.Paper.Questions[1]
	if len(q2.Blanks) != 1 || len(q2.Blanks[0].Accept) != 2 || q2.Blanks[0].Trim == nil || !*q2.Blanks[0].Trim {
		t.Fatalf("q2 blanks unexpected: %+v", q2.Blanks)
	}
	if q2.CodeTemplate == "" {
		t.Fatalf("code template missing")
	}

	// HTTP 详情接口返回 paper。
	env.login()
	st, out := env.adminJSON("GET", "/api/admin/submissions/1", nil)
	if st != http.StatusOK {
		t.Fatalf("detail status = %d %v", st, out)
	}
	detail := out["data"].(map[string]any)
	paper := detail["paper"].(map[string]any)
	if paper["multiple_partial"] != true || len(paper["questions"].([]any)) != 2 {
		t.Fatalf("detail paper unexpected: %v", paper)
	}

	// 旧 revision 携带不同题目快照：被忽略，不覆盖已存快照。
	stale := batch
	stale.BatchID = "batch-paper-stale"
	stale.Questions = []model.ReportQuestion{{ID: "q9", Type: "program", Stem: "旧快照", Score: 1}}
	stale.Records = []model.ReportRecord{sampleRecord("S001", 1, "2026-12-30T02:04:00Z", 1)}
	staleBody, _ := json.Marshal(stale)
	if st, out := env.postReport(staleBody, tok.Token, sign(tok.Token, staleBody), "room-1"); st != http.StatusOK {
		t.Fatalf("stale ingest status = %d %v", st, out)
	}
	d, _ = env.svc.GetSubmission(1)
	if d.Paper == nil || len(d.Paper.Questions) != 2 || d.Paper.Questions[0].ID != "q1" {
		t.Fatalf("stale snapshot overwrote paper: %+v", d.Paper)
	}

	// 新版教师机更新成绩但未携带题目快照：保留原快照。
	noMeta := model.ReportBatch{
		RoomID: "room-1", ExamID: "e_001", BatchID: "batch-paper-2",
		Records: []model.ReportRecord{sampleRecord("S001", 2, "2026-12-30T02:10:00Z", 12)},
	}
	noMetaBody, _ := json.Marshal(noMeta)
	if st, out := env.postReport(noMetaBody, tok.Token, sign(tok.Token, noMetaBody), "room-1"); st != http.StatusOK {
		t.Fatalf("no-meta update status = %d %v", st, out)
	}
	d, _ = env.svc.GetSubmission(1)
	if d.Paper == nil || len(d.Paper.Questions) != 2 {
		t.Fatalf("paper lost after metadata-less update: %+v", d.Paper)
	}

	// 其他场次没有快照时 paper 为空。
	other := model.ReportBatch{
		RoomID: "room-1", ExamID: "e_001", SessionID: "s_other", BatchID: "batch-paper-3",
		Records: []model.ReportRecord{sampleRecord("S002", 1, "2026-12-30T02:05:00Z", 11)},
	}
	otherBody, _ := json.Marshal(other)
	if st, out := env.postReport(otherBody, tok.Token, sign(tok.Token, otherBody), "room-1"); st != http.StatusOK {
		t.Fatalf("other session status = %d %v", st, out)
	}
	otherDetail, err := env.svc.GetSubmission(2)
	if err != nil {
		t.Fatal(err)
	}
	if otherDetail.Paper != nil {
		t.Fatalf("other session should not have paper: %+v", otherDetail.Paper)
	}
}
