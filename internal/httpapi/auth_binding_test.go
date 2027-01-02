package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUnboundTokenCannotReportOrPull(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	body := testPayload(t, "room-1", "e_001", sampleRecord("S001", 1, "2026-12-30T02:05:00Z", 35))
	if st, out := env.postReport(body, tok.Token, sign(tok.Token, body), ""); st != http.StatusUnauthorized {
		t.Fatalf("unbound token report status=%d out=%v, want 401", st, out)
	}
	for _, path := range []string{"/api/papers", "/api/roster-entries", "/api/papers/nope/answers"} {
		req, err := http.NewRequest("GET", env.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unbound token GET %s status=%d, want 401", path, resp.StatusCode)
		}
	}
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) {
	return 0, errors.New("request body must not be read before authentication")
}

func TestReportRejectsBeforeReadingBody(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tok, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, authorization := range []string{"", "Bearer " + tok.Token} {
		req := httptest.NewRequest("POST", "/api/report", failingBody{})
		req.RemoteAddr = "203.0.113.10:1234"
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		rec := httptest.NewRecorder()
		env.srv.Config.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("authorization=%q status=%d body=%s, want 401", authorization, rec.Code, rec.Body.String())
		}
	}
}

func TestReportRateLimit(t *testing.T) {
	s := &Server{}
	now := time.Now()
	for i := 0; i < reportRateLimitPerMinute; i++ {
		if !s.allowReportRequest(now) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if s.allowReportRequest(now) {
		t.Fatal("request over limit should be rejected")
	}
	if !s.allowReportRequest(now.Add(time.Minute)) {
		t.Fatal("new window should allow requests")
	}
}
