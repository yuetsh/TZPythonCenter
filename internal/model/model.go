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
	Model      string   `json:"model,omitempty"`
}

type ReportRecord struct {
	ClientUUID  string                     `json:"client_uuid"`
	Revision    int                        `json:"revision"`
	ExamNo      string                     `json:"exam_no"`
	School      string                     `json:"school,omitempty"`
	Name        string                     `json:"name"`
	ClassName   string                     `json:"class_name"`
	RoomID      string                     `json:"room_id"`
	SessionID   string                     `json:"session_id,omitempty"`
	SessionName string                     `json:"session_name,omitempty"`
	ExamID      string                     `json:"exam_id"`
	ExamTitle   string                     `json:"exam_title"`
	SubmittedAt string                     `json:"submitted_at"`
	UpdatedAt   string                     `json:"updated_at"`
	IP          string                     `json:"ip"`
	UA          string                     `json:"ua"`
	Answers     map[string]json.RawMessage `json:"answers"`
	Scores      []ReportScore              `json:"scores"`
	TotalScore  float64                    `json:"total_score"`
}

type ReportBatch struct {
	RoomID      string         `json:"room_id"`
	School      string         `json:"school,omitempty"`
	RoomName    string         `json:"room_name,omitempty"`
	TeacherName string         `json:"teacher_name,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
	SessionName string         `json:"session_name,omitempty"`
	ExamID      string         `json:"exam_id"`
	BatchID     string         `json:"batch_id"`
	Records     []ReportRecord `json:"records"`
}
