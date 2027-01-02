package model

import "encoding/json"

// 与教师机端 internal/service/report.go 上报格式保持一致（见 tzpython/docs/api.md §4）。

type ReportScore struct {
	QuestionID string   `json:"question_id"`
	QType      string   `json:"qtype"`
	MaxScore   float64  `json:"max_score"`
	Score      *float64 `json:"score"`
	Source     string   `json:"source"`
	RunStatus  string   `json:"run_status,omitempty"`
	Stdout     string   `json:"stdout,omitempty"`
	Stderr     string   `json:"stderr,omitempty"`
	Comment    string   `json:"comment,omitempty"`
}

type ReportOption struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type ReportBlank struct {
	Accept     []string `json:"accept"`
	IgnoreCase bool     `json:"ignore_case,omitempty"`
	Trim       *bool    `json:"trim,omitempty"`
}

// ReportQuestion 是教师机随成绩上报的题目快照（仅用于数据中心展示，不参与判分）。
type ReportQuestion struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Stem         string          `json:"stem,omitempty"`
	Score        float64         `json:"score"`
	Scoring      string          `json:"scoring,omitempty"`
	Options      []ReportOption  `json:"options,omitempty"`
	Answer       json.RawMessage `json:"answer,omitempty"`
	Blanks       []ReportBlank   `json:"blanks,omitempty"`
	CodeTemplate string          `json:"code_template,omitempty"`
	Reference    string          `json:"reference,omitempty"`
}

// ReportPaper 是一份试卷的题目快照（不含测试用例等判分细节）。
type ReportPaper struct {
	Version         string           `json:"version,omitempty"`
	MultiplePartial bool             `json:"multiple_partial"`
	Questions       []ReportQuestion `json:"questions"`
}

type ReportRecord struct {
	ScoreVersion int                        `json:"score_version,omitempty"`
	ClientUUID   string                     `json:"client_uuid"`
	Revision     int                        `json:"revision"`
	ExamNo       string                     `json:"exam_no"`
	School       string                     `json:"school,omitempty"`
	Name         string                     `json:"name"`
	ClassName    string                     `json:"class_name"`
	RoomID       string                     `json:"room_id"`
	SessionID    string                     `json:"session_id,omitempty"`
	SessionName  string                     `json:"session_name,omitempty"`
	ExamID       string                     `json:"exam_id"`
	ExamTitle    string                     `json:"exam_title"`
	SubmittedAt  string                     `json:"submitted_at"`
	UpdatedAt    string                     `json:"updated_at"`
	IP           string                     `json:"ip"`
	UA           string                     `json:"ua"`
	Answers      map[string]json.RawMessage `json:"answers"`
	Scores       []ReportScore              `json:"scores"`
	TotalScore   float64                    `json:"total_score"`
}

type ReportBatch struct {
	PaperVersion    string           `json:"paper_version,omitempty"`
	RoomID          string           `json:"room_id"`
	School          string           `json:"school,omitempty"`
	RoomName        string           `json:"room_name,omitempty"`
	TeacherName     string           `json:"teacher_name,omitempty"`
	SessionID       string           `json:"session_id,omitempty"`
	SessionName     string           `json:"session_name,omitempty"`
	ExamID          string           `json:"exam_id"`
	BatchID         string           `json:"batch_id"`
	MultiplePartial bool             `json:"multiple_partial,omitempty"`
	Questions       []ReportQuestion `json:"questions,omitempty"`
	Records         []ReportRecord   `json:"records"`
}
