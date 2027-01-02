package service

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
	header := []string{"学校", "机房", "考试ID", "考试名称", "场次ID", "场次名称", "准考证号", "姓名", "班级", "总分", "版本",
		"提交时间", "更新时间", "首次上报时间", "最近上报时间", "client_uuid"}
	for _, q := range qids {
		header = append(header, q+"_得分")
	}
	_ = w.Write(csvTextRow(header))
	for _, d := range rows {
		roomName := d.RoomName
		if roomName == "" {
			roomName = d.RoomID
		}
		rec := []string{d.School, roomName, d.ExamID, d.ExamTitle, d.SessionID, d.SessionName, d.ExamNo, d.Name, d.ClassName, fmtScore(d.TotalScore),
			fmt.Sprintf("%d", d.Revision), d.SubmittedAt, d.UpdatedAt, d.FirstReceivedAt, d.LastReceivedAt, d.ClientUUID}
		scoreMap := make(map[string]string, len(d.Scores))
		for _, sc := range d.Scores {
			scoreMap[sc.QuestionID] = fmtScore(sc.Score)
		}
		for _, q := range qids {
			rec = append(rec, scoreMap[q])
		}
		_ = w.Write(csvTextRow(rec))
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

// csvTextRow 避免表格软件把姓名、题号或作答等文本解释为公式。只处理导出副本。
func csvTextRow(row []string) []string {
	for i, v := range row {
		text := strings.TrimSpace(v)
		if len(text) > 0 && strings.ContainsAny(text[:1], "=+-@") {
			row[i] = "'" + v
		}
	}
	return row
}
