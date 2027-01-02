package service

import (
	"database/sql"
	"strings"
)

type School struct {
	Name      string `json:"name"`
	RoomCount int    `json:"room_count"`
	CreatedAt string `json:"created_at"`
}

func validateSchoolName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", badRequest("请填写学校名称")
	}
	if len(name) > 100 {
		return "", badRequest("学校名称过长")
	}
	return name, nil
}

func (s *Service) schoolExists(name string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM schools WHERE name=?`, name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Service) ListSchools() ([]School, error) {
	rows, err := s.db.Query(`SELECT s.name, s.created_at,
		(SELECT COUNT(*) FROM report_tokens t WHERE t.school = s.name)
		FROM schools s ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]School, 0)
	for rows.Next() {
		var sc School
		if err := rows.Scan(&sc.Name, &sc.CreatedAt, &sc.RoomCount); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Service) CreateSchool(rawName string) (School, error) {
	name, err := validateSchoolName(rawName)
	if err != nil {
		return School{}, err
	}
	now := nowStr()
	if _, err := s.db.Exec(`INSERT INTO schools(name, created_at) VALUES(?,?)`, name, now); err != nil {
		if isUniqueErr(err) {
			return School{}, badRequest("学校已存在")
		}
		return School{}, err
	}
	return School{Name: name, CreatedAt: now}, nil
}

// RenameSchool 修改学校名称，并同步更新该校机房与历史上报数据中的学校名称。
func (s *Service) RenameSchool(oldRaw, newRaw string) (School, error) {
	oldName := strings.TrimSpace(oldRaw)
	if oldName == "" {
		return School{}, badRequest("学校名称不能为空")
	}
	newName, err := validateSchoolName(newRaw)
	if err != nil {
		return School{}, err
	}
	if newName != oldName {
		if err := s.ensureRosterEntries(); err != nil {
			return School{}, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return School{}, err
	}
	defer tx.Rollback()

	var createdAt string
	err = tx.QueryRow(`SELECT created_at FROM schools WHERE name=?`, oldName).Scan(&createdAt)
	if err == sql.ErrNoRows {
		return School{}, notFound("学校不存在")
	}
	if err != nil {
		return School{}, err
	}
	affectedRosters := []string{}
	if newName != oldName {
		var bound int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM room_bindings rb
			JOIN report_tokens t ON t.id=rb.token_id
			WHERE rb.status='approved' AND t.school=?`, oldName).Scan(&bound); err != nil {
			return School{}, err
		}
		if bound > 0 {
			return School{}, badRequest("该学校下有机房已被教师机绑定，请先解除绑定后再改名")
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM schools WHERE name=?`, newName).Scan(&n); err != nil {
			return School{}, err
		}
		if n > 0 {
			return School{}, badRequest("学校已存在")
		}
		if _, err := tx.Exec(`UPDATE schools SET name=? WHERE name=?`, newName, oldName); err != nil {
			return School{}, err
		}
		if _, err := tx.Exec(`UPDATE report_tokens SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
		if _, err := tx.Exec(`UPDATE room_bindings SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
		if _, err := tx.Exec(`UPDATE submissions SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
		if _, err := tx.Exec(`UPDATE report_batches SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
		if _, err := tx.Exec(`UPDATE rosters SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
		erse, qerr := tx.Query(`SELECT DISTINCT roster_id FROM roster_entries WHERE school=?`, oldName)
		if qerr != nil {
			return School{}, qerr
		}
		for erse.Next() {
			var rid string
			if err := erse.Scan(&rid); err != nil {
				erse.Close()
				return School{}, err
			}
			affectedRosters = append(affectedRosters, rid)
		}
		if err := erse.Err(); err != nil {
			erse.Close()
			return School{}, err
		}
		erse.Close()
		if _, err := tx.Exec(`UPDATE roster_entries SET school=? WHERE school=?`, newName, oldName); err != nil {
			return School{}, err
		}
	}
	var roomCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM report_tokens WHERE school=?`, newName).Scan(&roomCount); err != nil {
		return School{}, err
	}
	if err := tx.Commit(); err != nil {
		return School{}, err
	}
	for _, rid := range affectedRosters {
		if err := s.rebuildRosterContent(rid); err != nil {
			return School{}, err
		}
	}
	return School{Name: newName, RoomCount: roomCount, CreatedAt: createdAt}, nil
}

// DeleteSchool 删除学校：该校下已有上报数据时拒绝。
func (s *Service) DeleteSchool(rawName string) error {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return badRequest("学校名称不能为空")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM schools WHERE name=?`, name).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return notFound("学校不存在")
	}
	var roomCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM report_tokens WHERE school=?`, name).Scan(&roomCount); err != nil {
		return err
	}
	if roomCount > 0 {
		return badRequest("该学校下还有机房，请先删除机房")
	}
	var subCount, batchCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM submissions WHERE school=?`, name).Scan(&subCount); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM report_batches WHERE school=?`, name).Scan(&batchCount); err != nil {
		return err
	}
	var rosterCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM rosters WHERE school=?`, name).Scan(&rosterCount); err != nil {
		return err
	}
	if rosterCount > 0 {
		return badRequest("该学校下还有名单，请先删除名单")
	}
	if subCount > 0 || batchCount > 0 {
		return badRequest("该学校已有历史上报数据，不能删除")
	}
	if _, err := tx.Exec(`DELETE FROM schools WHERE name=?`, name); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}
