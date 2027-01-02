package store

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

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

func TestMigrateSchoolsFromExistingData(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "legacy-schools.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(tzpythoncenter.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") && e.Name() < "0008" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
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
	if _, err := db.Exec(`INSERT INTO report_tokens(name, token, room_id, school, room_name, enabled, created_at)
		VALUES('A 1号机房', 'tok-a', 'room-a', '学校A', '1号机房', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO submissions(room_id, school, room_name, exam_id, session_id, exam_no, first_received_at, last_received_at)
		VALUES('room-b', '学校B', '1号机房', 'e1', 'e1', 'S001', '2026-02-01T00:00:00Z', '2026-02-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT name FROM schools ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if len(got) != 2 || got[0] != "学校A" || got[1] != "学校B" {
		t.Fatalf("schools backfill = %v", got)
	}
}

func TestMigrationsDropLegacyBindingFields(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	columns := func(query string) map[string]bool {
		t.Helper()
		rows, err := db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			out[name] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	bindCols := columns(`SELECT name FROM pragma_table_info('room_bindings')`)
	for _, col := range []string{"claim_id", "poll_hash", "prev_token_id", "prev_token_hash"} {
		if bindCols[col] {
			t.Fatalf("legacy column %s still exists", col)
		}
	}
	for _, col := range []string{"token_id", "remark", "status"} {
		if !bindCols[col] {
			t.Fatalf("required column %s missing", col)
		}
	}
	tokenCols := columns(`SELECT name FROM pragma_table_info('report_tokens')`)
	if tokenCols["enabled"] {
		t.Fatal("report_tokens.enabled should be removed")
	}
	for _, table := range []string{"submissions", "report_batches"} {
		cols := columns(`SELECT name FROM pragma_table_info('` + table + `')`)
		if cols["teacher_name"] {
			t.Fatalf("%s.teacher_name should be removed", table)
		}
	}
	if columns(`SELECT name FROM pragma_table_info('papers')`)["content"] {
		t.Fatal("papers.content should be removed")
	}
	if columns(`SELECT name FROM pragma_table_info('rosters')`)["entries_synced"] {
		t.Fatal("rosters.entries_synced should be removed")
	}
}

func TestMigrationRoomUniqueness(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "rooms.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	indexes := map[string]bool{}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='report_tokens'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		indexes[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"uq_report_tokens_school_room", "uq_report_tokens_room_id"} {
		if !indexes[name] {
			t.Fatalf("unique index %s missing", name)
		}
	}
	insert := func(name, token, roomID, school, roomName string) error {
		_, err := db.Exec(`INSERT INTO report_tokens(name, token, room_id, school, room_name, created_at) VALUES(?,?,?,?,?,'2027-01-02T00:00:00Z')`,
			name, token, roomID, school, roomName)
		return err
	}
	if err := insert("A", "tok-a", "room-a", "学校A", "1号机房"); err != nil {
		t.Fatal(err)
	}
	if err := insert("A2", "tok-a2", "room-a2", "学校A", "1号机房"); err == nil {
		t.Fatal("duplicate school + room name should be rejected")
	}
	if err := insert("A3", "tok-a3", "room-a", "学校A", "2号机房"); err == nil {
		t.Fatal("duplicate room_id should be rejected")
	}
	if err := insert("B", "tok-b", "room-b", "学校B", "1号机房"); err != nil {
		t.Fatalf("same room name in another school: %v", err)
	}
	if err := insert("empty1", "tok-e1", "", "", "全局1"); err != nil {
		t.Fatal(err)
	}
	if err := insert("empty2", "tok-e2", "", "", "全局2"); err != nil {
		t.Fatalf("multiple empty room_id should be allowed: %v", err)
	}
}

func TestMigrateLegacySubmissionSnapshot(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "legacy-paper.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy := fstest.MapFS{}
	files, err := fs.ReadDir(tzpythoncenter.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.IsDir() || f.Name() >= "0017" {
			continue
		}
		path := "migrations/" + f.Name()
		data, err := fs.ReadFile(tzpythoncenter.MigrationsFS, path)
		if err != nil {
			t.Fatal(err)
		}
		legacy[path] = &fstest.MapFile{Data: data}
	}
	if err = Migrate(db, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO submissions(room_id,exam_id,session_id,exam_no,first_received_at,last_received_at)
 VALUES('R','E','A','1','t','t'),('R','E','B','2','t','t')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO submission_papers(room_id,exam_id,session_id,paper_json,updated_at)
 VALUES('R','E','A','{"questions":[]}','t')`); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow(`SELECT COUNT(*) FROM submissions s LEFT JOIN submission_papers p USING(snapshot_key)
 WHERE s.score_version=0 AND ((s.session_id='A' AND p.paper_json='{"questions":[]}') OR (s.session_id='B' AND p.paper_json IS NULL))`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("matching rows=%d, err=%v", count, err)
	}
}
