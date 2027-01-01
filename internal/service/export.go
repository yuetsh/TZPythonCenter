package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tzpythoncenter/internal/model"
)

// ExportJSON 导出筛选条件下的全部记录，records 结构与教师机上报格式一致。
func (s *Service) ExportJSON(f SubmissionFilter) ([]byte, error) {
	rows, err := s.loadExportRows(f)
	if err != nil {
		return nil, err
	}
	records := make([]model.ReportRecord, 0, len(rows))
	for _, d := range rows {
		total := 0.0
		if d.TotalScore != nil {
			total = *d.TotalScore
		}
		records = append(records, model.ReportRecord{
			ClientUUID: d.ClientUUID, Revision: d.Revision, ExamNo: d.ExamNo, Name: d.Name, ClassName: d.ClassName,
			RoomID: d.RoomID, SessionID: d.SessionID, SessionName: d.SessionName, ExamID: d.ExamID, ExamTitle: d.ExamTitle, SubmittedAt: d.SubmittedAt, UpdatedAt: d.UpdatedAt,
			IP: d.IP, UA: d.UA, Answers: d.Answers, Scores: d.Scores, TotalScore: total,
		})
	}
	payload := struct {
		ExportedAt string               `json:"exported_at"`
		RoomID     string               `json:"room_id,omitempty"`
		ExamID     string               `json:"exam_id,omitempty"`
		SessionID  string               `json:"session_id,omitempty"`
		Records    []model.ReportRecord `json:"records"`
	}{
		ExportedAt: nowStr(),
		RoomID:     strings.TrimSpace(f.RoomID),
		ExamID:     strings.TrimSpace(f.ExamID),
		SessionID:  strings.TrimSpace(f.SessionID),
		Records:    records,
	}
	return json.MarshalIndent(payload, "", "  ")
}

// ExportCSV 导出成绩 CSV（UTF-8 BOM，Excel 可直接打开），包含每题得分列。
func (s *Service) ExportCSV(f SubmissionFilter) ([]byte, error) {
	rows, err := s.loadExportRows(f)
	if err != nil {
		return nil, err
	}
	// 按首次出现顺序收集题号
	var qids []string
	seen := map[string]bool{}
	for _, d := range rows {
		for _, sc := range d.Scores {
			if sc.QuestionID != "" && !seen[sc.QuestionID] {
				seen[sc.QuestionID] = true
				qids = append(qids, sc.QuestionID)
			}
		}
	}
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	header := []string{"学校", "机房", "教师", "考试ID", "考试名称", "场次ID", "场次名称", "准考证号", "姓名", "班级", "总分", "版本",
		"提交时间", "更新时间", "首次上报时间", "最近上报时间", "client_uuid"}
	for _, q := range qids {
		header = append(header, q+"_得分")
	}
	_ = w.Write(header)
	for _, d := range rows {
		roomName := d.RoomName
		if roomName == "" {
			roomName = d.RoomID
		}
		rec := []string{d.School, roomName, d.TeacherName, d.ExamID, d.ExamTitle, d.SessionID, d.SessionName, d.ExamNo, d.Name, d.ClassName, fmtScore(d.TotalScore),
			fmt.Sprintf("%d", d.Revision), d.SubmittedAt, d.UpdatedAt, d.FirstReceivedAt, d.LastReceivedAt, d.ClientUUID}
		scoreMap := make(map[string]string, len(d.Scores))
		for _, sc := range d.Scores {
			scoreMap[sc.QuestionID] = fmtScore(sc.Score)
			if sc.Source == "void" {
				scoreMap[sc.QuestionID] = "作废"
			}
		}
		for _, q := range qids {
			rec = append(rec, scoreMap[q])
		}
		_ = w.Write(rec)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Backup 使用 VACUUM INTO 备份数据库到数据目录，返回备份文件路径。
func (s *Service) Backup() (string, error) {
	name := "backup-" + time.Now().Format("20060102-150405") + ".db"
	path := filepath.Join(s.dataDir, name)
	esc := strings.ReplaceAll(path, "'", "''")
	if _, err := s.db.Exec(`VACUUM INTO '` + esc + `'`); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	return path, nil
}
