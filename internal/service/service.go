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

// newerIncoming 判断传入记录是否应覆盖已有记录：先比 revision，相同再比 updated_at。
func newerIncoming(rev int, updated string, oldRev int, oldUpdated string) bool {
	if rev != oldRev {
		return rev > oldRev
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
