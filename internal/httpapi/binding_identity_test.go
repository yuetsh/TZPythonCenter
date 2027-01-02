package httpapi

import (
	"net/http"
	"net/url"
	"testing"

	"tzpythoncenter/internal/service"
)

func TestBoundSchoolAndRoomNamesCannotChange(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.BindRoom(service.BindInput{
		School: "测试学校", RoomName: "1号机房", RoomID: tok.RoomID,
		ClientName: "teacher-pc", ClientIP: "127.0.0.1", Remark: "张老师",
	}); err != nil {
		t.Fatal(err)
	}
	env.login()
	if st, _ := env.adminJSON("PUT", "/api/admin/schools/"+url.QueryEscape("测试学校"), map[string]string{"name": "新学校"}); st != http.StatusBadRequest {
		t.Fatalf("rename bound school status=%d, want 400", st)
	}
	tokPath := "/api/admin/tokens/" + itoa(int(tok.ID))
	if st, _ := env.adminJSON("PUT", tokPath, map[string]string{"school": "测试学校", "room_name": "2号机房"}); st != http.StatusBadRequest {
		t.Fatalf("rename bound token status=%d, want 400", st)
	}
	if err := env.svc.UnbindRoom(tok.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if st, out := env.adminJSON("PUT", "/api/admin/schools/"+url.QueryEscape("测试学校"), map[string]string{"name": "新学校"}); st != http.StatusOK {
		t.Fatalf("rename unbound school status=%d out=%v", st, out)
	}
	if st, out := env.adminJSON("PUT", tokPath, map[string]string{"school": "新学校", "room_name": "2号机房"}); st != http.StatusOK {
		t.Fatalf("rename unbound token status=%d out=%v", st, out)
	}
}

func TestIngestUsesBoundSchoolInsteadOfRecordSchool(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tok = env.bindToken(tok)
	rec := sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35)
	rec.School = "记录里的另一所学校"
	body := testPayload(t, "room-1", "e_001", rec)
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusOK {
		t.Fatalf("ingest status=%d out=%v", st, out)
	}
	got, err := env.svc.GetSubmission(1)
	if err != nil || got.School != "测试学校" {
		t.Fatalf("stored school=%q err=%v, want token school", got.School, err)
	}
}
