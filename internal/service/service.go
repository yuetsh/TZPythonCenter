package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

// HTTPError 携带 HTTP 状态码与业务错误码，HTTP 层据此返回响应。
type HTTPError struct {
	Status  int
	Code    int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

func httpErr(status, code int, msg string) *HTTPError {
	return &HTTPError{Status: status, Code: code, Message: msg}
}

func badRequest(msg string) *HTTPError   { return httpErr(400, 40001, msg) }
func unauthorized(msg string) *HTTPError { return httpErr(401, 40100, msg) }
func forbidden(msg string) *HTTPError    { return httpErr(403, 40301, msg) }
func notFound(msg string) *HTTPError     { return httpErr(404, 40401, msg) }

func nowStr() string { return time.Now().UTC().Format(time.RFC3339) }

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// newerIncoming 判断传入记录是否应覆盖已有记录：先比交卷版本，再比成绩版本。旧教师机兼容时间戳。
func newerIncoming(rev, scoreVersion int, updated string, oldRev, oldScoreVersion int, oldUpdated string) bool {
	if rev != oldRev {
		return rev > oldRev
	}
	if oldScoreVersion > 0 {
		return scoreVersion > oldScoreVersion
	}
	if scoreVersion > 0 && updated == oldUpdated {
		return true
	}
	tu, oku := parseTime(updated)
	to, oko := parseTime(oldUpdated)
	if oku && oko {
		return tu.After(to)
	}
	return strings.TrimSpace(updated) > strings.TrimSpace(oldUpdated)
}

type Service struct {
	db      *sql.DB
	dataDir string
	version string
	logf    func(format string, args ...any)
}

func New(db *sql.DB, dataDir, version string, logf func(string, ...any)) *Service {
	if logf == nil {
		logf = log.Printf
	}
	return &Service{db: db, dataDir: dataDir, version: version, logf: logf}
}

func (s *Service) SetVersion(v string) { s.version = v }

func (s *Service) LogError(format string, args ...any) { s.logf(format, args...) }

func (s *Service) Version() string { return s.version }

func (s *Service) DataDir() string { return s.dataDir }

// isUniqueErr 粗略判断是否唯一约束冲突（modernc/sqlite 错误文本包含 UNIQUE constraint）。
func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE CONSTRAINT")
}

func fmtScore(p *float64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%g", *p)
}

var errNotFound = errors.New("not found")

// ClearResult 清空数据后返回各表删除的记录数。
type ClearResult struct {
	Submissions   int64 `json:"submissions"`
	Batches       int64 `json:"batches"`
	Tokens        int64 `json:"tokens"`
	Schools       int64 `json:"schools"`
	Papers        int64 `json:"papers"`
	Rosters       int64 `json:"rosters"`
	RosterEntries int64 `json:"roster_entries"`
}

// ClearAllData 删除所有上报数据、批次日志、学校机房上报码和试卷库（保留管理员账号）。
func (s *Service) ClearAllData() (ClearResult, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ClearResult{}, err
	}
	defer tx.Rollback()
	var res ClearResult
	if res.Submissions, err = deleteCount(tx, `DELETE FROM submissions`); err != nil {
		return ClearResult{}, err
	}
	if _, err = deleteCount(tx, `DELETE FROM submission_papers`); err != nil {
		return ClearResult{}, err
	}
	if res.Batches, err = deleteCount(tx, `DELETE FROM report_batches`); err != nil {
		return ClearResult{}, err
	}
	if _, err = deleteCount(tx, `DELETE FROM room_bindings`); err != nil {
		return ClearResult{}, err
	}
	if res.Tokens, err = deleteCount(tx, `DELETE FROM report_tokens`); err != nil {
		return ClearResult{}, err
	}
	if res.Schools, err = deleteCount(tx, `DELETE FROM schools`); err != nil {
		return ClearResult{}, err
	}
	if _, err := tx.Exec(`DELETE FROM paper_images`); err != nil {
		return ClearResult{}, err
	}
	if res.Papers, err = deleteCount(tx, `DELETE FROM papers`); err != nil {
		return ClearResult{}, err
	}
	if res.Rosters, err = deleteCount(tx, `DELETE FROM rosters`); err != nil {
		return ClearResult{}, err
	}
	if res.RosterEntries, err = deleteCount(tx, `DELETE FROM roster_entries`); err != nil {
		return ClearResult{}, err
	}
	_, _ = tx.Exec(`DELETE FROM sqlite_sequence WHERE name IN ('submissions','report_batches','report_tokens','room_bindings','roster_entries')`)
	if err := tx.Commit(); err != nil {
		return ClearResult{}, err
	}
	return res, nil
}

func deleteCount(tx *sql.Tx, query string) (int64, error) {
	r, err := tx.Exec(query)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return n, nil
}
