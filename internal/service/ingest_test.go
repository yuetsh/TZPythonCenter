package service

import (
	"path/filepath"
	"testing"

	"tzpythoncenter"
	"tzpythoncenter/internal/store"
)

func TestTrimReportLogsKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "center.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)
	for i := 0; i < 5; i++ {
		if _, err := db.Exec(`INSERT INTO report_batches(status, created_at) VALUES('rejected','2027-01-02T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
	}
	svc.trimReportLogs(2)
	rows, err := db.Query(`SELECT id FROM report_batches ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != 4 || ids[1] != 5 {
		t.Fatalf("remaining report log ids = %v, want [4 5]", ids)
	}
}
