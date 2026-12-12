package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestRejectedRuleSuggestionsAreStoredPerRepoAndTicket(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	for _, r := range []RejectedRuleSuggestion{
		{Repo: "/work/app", Ticket: "ABC-2", RejectedAt: base},
		{Repo: "/work/app", Ticket: "ABC-1", RejectedAt: base},
		{Repo: "/work/app", Ticket: "ABC-1", RejectedAt: base.Add(time.Hour)},
	} {
		if err := s.InTx(ctx, func(tx Tx) error { return tx.RejectRuleSuggestion(ctx, r) }); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RejectedRuleSuggestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []RejectedRuleSuggestion{
		{Repo: "/work/app", Ticket: "ABC-1", RejectedAt: base},
		{Repo: "/work/app", Ticket: "ABC-2", RejectedAt: base},
	}
	if len(got) != len(want) {
		t.Fatalf("rejections = %+v, want %+v", got, want)
	}
	for i, w := range want {
		if got[i].Repo != w.Repo || got[i].Ticket != w.Ticket || !got[i].RejectedAt.Equal(w.RejectedAt) {
			t.Errorf("rejection %d = %+v, want %+v", i, got[i], w)
		}
	}
}

// A database that predates the rejections table keeps its rows and gets an
// empty table when it is opened.
func TestMigrationAddsRejectedSuggestionsToAnExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (name TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.Name() < "0012" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (name, applied_at) VALUES (?, 0)`, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO confirmations (day, issue, type, minutes, confirmed_at) VALUES ('2026-01-05', 'ABC-1', 'Development', 60, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.RejectedRuleSuggestions(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("rejections = %+v err=%v", got, err)
	}
	confs, err := s.Confirmations(context.Background(), "2026-01-05")
	if err != nil || len(confs) != 1 {
		t.Fatalf("confirmations = %+v err=%v", confs, err)
	}
}
