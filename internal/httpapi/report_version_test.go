package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"tzpythoncenter/internal/service"
)

func TestVersionedReportsAndSnapshots(t *testing.T) {
	e := setup(t)
	tok, err := e.svc.CreateToken("", "", "test", "room")
	if err != nil {
		t.Fatal(err)
	}
	send := func(no string, v, total int, stem string) map[string]any {
		t.Helper()
		body, err := json.Marshal(map[string]any{"exam_id": "e", "session_id": "ss", "paper_version": stem,
			"questions": []any{map[string]any{"id": "q", "type": "judge", "stem": stem}},
			"records":   []any{map[string]any{"exam_no": no, "client_uuid": "id-" + no, "revision": 2, "score_version": v, "total_score": total, "updated_at": "2027-01-02T00:00:00Z"}}})
		if err != nil {
			t.Fatal(err)
		}
		status, out := e.postReport(body, tok.Token, "", "")
		if status != 200 {
			t.Fatalf("%v", out)
		}
		return out["data"].(map[string]any)
	}
	send("S1", 3, 5, "v1")
	if result := send("S1", 4, 2, "v2"); result["updated"] != float64(1) {
		t.Errorf("same-second rescore lost: %+v", result)
	}
	if result := send("S1", 4, 2, "v2"); result["duplicates"] != float64(1) {
		t.Errorf("identical retry not acknowledged: %+v", result)
	}
	if result := send("S1", 4, 9, "v2"); result["ignored"] != float64(1) || result["duplicates"] == float64(1) {
		t.Errorf("conflicting score acknowledged: %+v", result)
	}
	send("S2", 1, 0, "old")
	d, err := e.svc.GetSubmission(1)
	if err != nil || d.TotalScore == nil || *d.TotalScore != 2 || d.Paper == nil || d.Paper.Questions[0].Stem != "v2" {
		t.Fatalf("wrong detail after late report: %+v %v", d, err)
	}
}

func TestSchoolLoginCodes(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.CreateSchool("A"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateRoster("A", "student", "list.csv", []byte("准考证号,姓名,班级\n1,小明,甲\n")); err != nil {
		t.Fatal(err)
	}
	a, err := e.svc.CreateToken("A", "101", "", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.svc.CreateToken("A", "102", "", "")
	if err != nil {
		t.Fatal(err)
	}
	get := func(token, school, reset string, want int) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"school": school, "exam_nos": []string{"1"}, "reset": reset})
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/rosters/login-codes", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("status=%d want %d", res.StatusCode, want)
		}
		if want != 200 {
			return ""
		}
		var out struct {
			Data struct {
				Codes map[string]string `json:"codes"`
			}
		}
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Codes["1"]
	}
	get("", "A", "", 401)
	get(a.Token, "B", "", 403)
	code := get(a.Token, "A", "", 200)
	if len(code) != 8 || code != get(b.Token, "A", "", 200) {
		t.Fatal("inconsistent login codes across rooms")
	}
	reset := get(b.Token, "A", "1", 200)
	if reset == code || reset != get(a.Token, "A", "", 200) {
		t.Fatal("reset did not propagate")
	}
}

func TestSharedTeacherCodesAndRosterScope(t *testing.T) {
	svc := setup(t).svc
	if _, err := svc.CreateSchool("A"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRoster("", "teacher", "global.csv", []byte("学校,姓名,准考证号\n,王老师,\nB,李老师,other\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SchoolLoginCodes("A", []string{"other"}, "", false); err == nil {
		t.Fatal("other school teacher accepted")
	}
	no := service.CenterTeacherExamNo("A", "王老师")
	codes, err := svc.SchoolLoginCodes("A", []string{no}, "", false)
	if err != nil || len(codes[no]) != 8 {
		t.Fatalf("teacher without an explicit school: %v", err)
	}
}
