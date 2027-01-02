package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestVersionedReportsAndSnapshots(t *testing.T) {
	e := setup(t)
	tok, err := e.svc.CreateToken("", "", "test", "room")
	if err != nil {
		t.Fatal(err)
	}
	tok = e.bindToken(tok)
	send := func(no string, v, total int, stem string) map[string]any {
		t.Helper()
		body, err := json.Marshal(map[string]any{"exam_id": "e", "session_id": "ss",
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

func TestStudentLoginCodeEndpointRemoved(t *testing.T) {
	e := setup(t)
	res, err := http.Post(e.srv.URL+"/api/rosters/login-codes", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("obsolete login code endpoint returned %d", res.StatusCode)
	}
}
