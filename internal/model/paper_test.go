package model

import (
	"encoding/json"
	"testing"
)

func TestJudgeAnswerNullRejected(t *testing.T) {
	cases := []struct {
		name    string
		answer  string
		wantErr bool
		want    bool
	}{
		{name: "null", answer: "null", wantErr: true},
		{name: "empty", answer: "", wantErr: true},
		{name: "true", answer: "true", want: true},
		{name: "false", answer: "false", want: false},
		{name: "non-bool", answer: `"true"`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := &Question{Type: "judge", Answer: json.RawMessage(tc.answer)}
			got, err := q.BoolAnswer()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("BoolAnswer(%q) err=nil, want error", tc.answer)
				}
				return
			}
			if err != nil {
				t.Fatalf("BoolAnswer(%q) err=%v", tc.answer, err)
			}
			if got != tc.want {
				t.Fatalf("BoolAnswer(%q)=%v, want %v", tc.answer, got, tc.want)
			}
		})
	}
}
