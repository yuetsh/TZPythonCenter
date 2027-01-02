package service

import (
	"database/sql"
	"strings"

	"tzpythoncenter/internal/auth"
)

// SchoolLoginCodes 只对当前学校名单中的考号发码。定时同步跳过已移出名单的考号。
func (s *Service) SchoolLoginCodes(school string, nos []string, reset string, refresh bool) (map[string]string, error) {
	if len(nos) == 0 || len(nos) > 10000 || (reset != "" && (refresh || len(nos) != 1 || nos[0] != reset)) {
		return nil, badRequest("考号列表或重置请求无效")
	}
	if err := s.ensureRosterEntries(); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// 旧版全市教师名单可能省略学校和考号。教师机用本机学校生成考号。
	global, err := tx.Query(`SELECT e.exam_no, e.name FROM roster_entries e JOIN rosters r ON r.id=e.roster_id
		WHERE e.school='' AND r.kind='teacher'`)
	if err != nil {
		return nil, err
	}
	teachers := map[string]bool{}
	for global.Next() {
		var no, name string
		if err := global.Scan(&no, &name); err != nil {
			global.Close()
			return nil, err
		}
		teachers[no] = true
		if no == CenterTeacherExamNo("", name) {
			teachers[CenterTeacherExamNo(school, name)] = true
		}
	}
	global.Close()
	if err := global.Err(); err != nil {
		return nil, err
	}
	lookup, err := tx.Prepare(`SELECT COALESCE((SELECT login_code FROM school_login_codes WHERE school=? AND exam_no=?),'')
		WHERE ? OR EXISTS(SELECT 1 FROM roster_entries e JOIN rosters r ON r.id=e.roster_id
			WHERE e.school=? AND e.exam_no=? AND (r.school=? OR r.kind='teacher'))`)
	if err != nil {
		return nil, err
	}
	defer lookup.Close()
	codes := make(map[string]string, len(nos))
	for _, no := range nos {
		if strings.TrimSpace(no) == "" {
			return nil, badRequest("考号不能为空")
		}
		if codes[no] != "" {
			continue
		}
		var code string
		err := lookup.QueryRow(school, no, teachers[no], school, no, school).Scan(&code)
		if err == sql.ErrNoRows {
			if refresh {
				continue
			}
			return nil, forbidden("考号不在本校名单中，请重新拉取名单")
		}
		if err != nil {
			return nil, err
		}
		if code == "" || reset == no {
			next := auth.RandomToken(4)
			for next == code {
				next = auth.RandomToken(4)
			}
			if _, err = tx.Exec(`INSERT INTO school_login_codes(school,exam_no,login_code) VALUES(?,?,?)
				ON CONFLICT(school,exam_no) DO UPDATE SET login_code=excluded.login_code`, school, no, next); err != nil {
				return nil, err
			}
			code = next
		}
		codes[no] = code
	}
	return codes, tx.Commit()
}
