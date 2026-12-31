package store

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"tzpythoncenter"
)

func TestMigrateSessionFieldsFromLegacy(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_init.sql", "0002_school_room.sql", "0003_teacher_identity.sql"} {
		raw, err := fs.ReadFile(tzpythoncenter.MigrationsFS, "migrations/"+name)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range strings.Split(string(raw), ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, datetime('now'))`, name); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO submissions(room_id, exam_id, exam_no, first_received_at, last_received_at, last_batch_id)
		VALUES('room-1','e_old','S001','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','b1')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatalf("migrate 0004: %v", err)
	}
	var sessionID, lastBatch string
	if err := db.QueryRow(`SELECT session_id, last_batch_id FROM submissions WHERE exam_no='S001'`).Scan(&sessionID, &lastBatch); err != nil {
		t.Fatal(err)
	}
	if sessionID != "e_old" || lastBatch != "b1" {
		t.Fatalf("legacy row migration unexpected: session=%q batch=%q", sessionID, lastBatch)
	}
	// 新唯一键允许同机房同考试不同场次、同准考证号并存
	if _, err := db.Exec(`INSERT INTO submissions(room_id, exam_id, session_id, exam_no, first_received_at, last_received_at)
		VALUES('room-1','e_old','s_new','S001','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert new session row: %v", err)
	}
}
