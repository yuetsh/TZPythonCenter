package service

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"tzpythoncenter/internal/auth"
)

const DefaultAdminUser = "admin"

// EnsureInitialAdmin 在没有任何管理员时创建初始管理员。
// 未指定密码则生成随机密码；返回 created 表示本次是否新建，password 为明文初始密码。
func (s *Service) EnsureInitialAdmin(providedPassword string) (created bool, password string, err error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&n); err != nil {
		return false, "", err
	}
	if n > 0 {
		return false, "", nil
	}
	password = strings.TrimSpace(providedPassword)
	if password == "" {
		password = auth.RandomTeacherPassword()
	}
	if len(password) < 6 {
		return false, "", badRequest("管理员密码至少 6 位")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return false, "", err
	}
	if _, err := s.db.Exec(`INSERT INTO admins(username, password_hash, updated_at) VALUES(?,?,?)`,
		DefaultAdminUser, hash, nowStr()); err != nil {
		return false, "", err
	}
	return true, password, nil
}

// ResetAdminPassword 把 admin 重置为随机密码并清空管理员会话，返回新密码。
func (s *Service) ResetAdminPassword() (string, error) {
	pw := auth.RandomTeacherPassword()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return "", err
	}
	now := nowStr()
	var dbUser string
	if err := s.db.QueryRow(`SELECT username FROM admins WHERE username=? COLLATE NOCASE LIMIT 1`, DefaultAdminUser).Scan(&dbUser); err == nil {
		if _, err := s.db.Exec(`UPDATE admins SET password_hash=?, updated_at=? WHERE username=?`, hash, now, dbUser); err != nil {
			return "", err
		}
	} else if _, err := s.db.Exec(`INSERT INTO admins(username, password_hash, updated_at) VALUES(?,?,?)`,
		DefaultAdminUser, hash, now); err != nil {
		return "", err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin'`)
	return pw, nil
}

func (s *Service) AdminExists(username string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM admins WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)).Scan(&n)
	return n > 0
}

// AdminUsername 返回数据库中实际存储的用户名（用户名不区分大小写）。
func (s *Service) AdminUsername(username string) string {
	username = strings.TrimSpace(username)
	var dbUser string
	if err := s.db.QueryRow(`SELECT username FROM admins WHERE username=? COLLATE NOCASE LIMIT 1`, username).Scan(&dbUser); err == nil {
		return dbUser
	}
	return username
}

// CheckAdminLogin 校验管理员账号密码（用户名不区分大小写）。
func (s *Service) CheckAdminLogin(username, password string) bool {
	var hash string
	if err := s.db.QueryRow(`SELECT password_hash FROM admins WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)).Scan(&hash); err != nil {
		return false
	}
	return auth.CheckPassword(hash, password)
}

// ChangeAdminPassword 校验旧密码后修改密码。修改成功后使该账号其他会话失效（保留当前会话 token）。
func (s *Service) ChangeAdminPassword(username, oldPassword, newPassword, keepToken string) error {
	if len(newPassword) < 6 {
		return badRequest("新密码至少 6 位")
	}
	var dbUser, hash string
	if err := s.db.QueryRow(`SELECT username, password_hash FROM admins WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)).Scan(&dbUser, &hash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return unauthorized("账号不存在")
		}
		return err
	}
	if !auth.CheckPassword(hash, oldPassword) {
		return badRequest("原密码不正确")
	}
	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE admins SET password_hash=?, updated_at=? WHERE username=?`, newHash, nowStr(), dbUser); err != nil {
		return err
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE kind='admin' AND subject=? COLLATE NOCASE AND token<>?`, dbUser, keepToken)
	return nil
}

// ---------- 会话 ----------

func (s *Service) CreateSession(kind, subject string, ttl time.Duration) (string, error) {
	token := auth.RandomToken(32)
	now := time.Now().UTC()
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now.Format(time.RFC3339))
	if _, err := s.db.Exec(`INSERT INTO sessions(token, kind, subject, expires_at, created_at) VALUES(?,?,?,?,?)`,
		token, kind, subject, now.Add(ttl).Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) GetSession(kind, token string) (subject string, ok bool) {
	var expires string
	if err := s.db.QueryRow(`SELECT subject, expires_at FROM sessions WHERE token=? AND kind=?`, token, kind).Scan(&subject, &expires); err != nil {
		return "", false
	}
	exp, okParse := parseTime(expires)
	if !okParse || time.Now().After(exp) {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
		return "", false
	}
	return subject, true
}

func (s *Service) DeleteSession(token string) {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
}
