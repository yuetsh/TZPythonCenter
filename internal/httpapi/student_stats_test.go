package httpapi

import (
	"net/http"
	"testing"
)

func TestStudentReportOverview(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("椒江二职")

	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\nS002,李四,计算机1班\nS003,王五,计算机2班\n")
	if st, out := env.uploadRoster("椒江二职", "student", "学生名单.csv", csvData); st != http.StatusOK {
		t.Fatalf("upload roster status=%d out=%v", st, out)
	}
	tok, err := env.svc.CreateToken("椒江二职", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	body := testPayload(t, "room-1", "e_001", sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35))
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusOK {
		t.Fatalf("ingest status = %d %v", st, out)
	}

	st, out := env.adminJSON("GET", "/api/admin/info", nil)
	if st != http.StatusOK {
		t.Fatalf("info status = %d %v", st, out)
	}
	data := out["data"].(map[string]any)
	if data["schools"].(float64) != 1 || data["classes"].(float64) != 2 || data["students"].(float64) != 3 {
		t.Fatalf("roster counts unexpected: %v", data)
	}
	if data["reported_students"].(float64) != 1 {
		t.Fatalf("reported_students = %v, want 1", data["reported_students"])
	}
	stats := data["school_student_stats"].([]any)
	if len(stats) != 1 {
		t.Fatalf("school_student_stats len = %d, want 1", len(stats))
	}
	s0 := stats[0].(map[string]any)
	if s0["school"] != "椒江二职" || s0["students"].(float64) != 3 || s0["reported"].(float64) != 1 || s0["unreported"].(float64) != 2 {
		t.Fatalf("school stat unexpected: %v", s0)
	}

	st, out = env.adminJSON("GET", "/api/admin/student-report-status", nil)
	if st != http.StatusOK {
		t.Fatalf("student-report-status status = %d %v", st, out)
	}
	rows := out["data"].([]any)
	if len(rows) != 3 {
		t.Fatalf("status rows len = %d, want 3", len(rows))
	}
	byExamNo := map[string]map[string]any{}
	for _, raw := range rows {
		r := raw.(map[string]any)
		byExamNo[r["exam_no"].(string)] = r
	}
	if byExamNo["S001"]["reported"] != true || byExamNo["S001"]["last_reported_at"] == "" {
		t.Fatalf("S001 status unexpected: %v", byExamNo["S001"])
	}
	if byExamNo["S002"]["reported"] != false || byExamNo["S003"]["reported"] != false {
		t.Fatalf("unreported students unexpected: %v %v", byExamNo["S002"], byExamNo["S003"])
	}
	if byExamNo["S002"]["class_name"] != "计算机1班" || byExamNo["S002"]["name"] != "李四" {
		t.Fatalf("S002 detail unexpected: %v", byExamNo["S002"])
	}
}
