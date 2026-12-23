package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jidoka.db")
	d, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d, path
}

func TestOpenMigratesOnce(t *testing.T) {
	d, path := open(t)
	d.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d.Close()

	files, _ := migrationFiles.ReadDir("migrations")
	var n int
	if err := d.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&n); err != nil || n != len(files) {
		t.Fatalf("migrations recorded: %d, %v", n, err)
	}
	if err := d.QueryRow("SELECT COUNT(*) FROM runs").Scan(&n); err != nil {
		t.Fatalf("runs table: %v", err)
	}
}

func TestWAL(t *testing.T) {
	d, _ := open(t)
	var mode string
	if err := d.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
}

func TestWithTxRollsBack(t *testing.T) {
	d, _ := open(t)
	boom := errors.New("boom")
	err := WithTx(d, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO kv (key, value) VALUES ('a', 'b')"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}

	var n int
	_ = d.QueryRow("SELECT COUNT(*) FROM kv").Scan(&n)
	if n != 0 {
		t.Fatal("rolled back write is visible")
	}
}

func TestWithReadRefusesWrites(t *testing.T) {
	d, _ := open(t)
	err := WithRead(d, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO kv (key, value) VALUES ('a', 'b')")
		return err
	})
	if err == nil {
		t.Fatal("write in a read transaction succeeded")
	}
}

func TestTimeRoundtripAndOrder(t *testing.T) {
	whole := time.Date(2026, 11, 11, 10, 0, 5, 0, time.UTC)
	frac := whole.Add(500 * time.Millisecond)

	// Sorted as text, a whole second must come before the fraction after it.
	if !(TimeStr(whole) < TimeStr(frac)) {
		t.Fatalf("not sortable: %s %s", TimeStr(whole), TimeStr(frac))
	}

	got, err := ParseTime(TimeStr(frac))
	if err != nil || !got.Equal(frac) {
		t.Fatalf("roundtrip: %v %v", got, err)
	}
	zone := time.FixedZone("x", 3600)
	if TimeStr(whole.In(zone)) != TimeStr(whole) {
		t.Fatal("not UTC")
	}
}

func TestSalt(t *testing.T) {
	_, path := open(t)
	if s, err := ReadSalt(path); err != nil || s != nil {
		t.Fatalf("fresh: %v %v", s, err)
	}
	want := []byte("0123456789abcdef")
	if err := WriteSalt(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSalt(path)
	if err != nil || string(got) != string(want) {
		t.Fatalf("got %q, %v", got, err)
	}
}

// Migration 0005: the last valid jidoka.toml (B8) becomes the stored
// settings, so an existing install keeps them.
func TestMigrationKeepsSettings(t *testing.T) {
	d, _ := open(t)

	// Back to the state before 0005: the old key, no new one.
	const doc = "max_parallel = 7\n"
	for _, q := range []string{
		"DELETE FROM kv",
		"DELETE FROM schema_migrations WHERE name = '0005_settings.sql'",
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec("INSERT INTO kv (key, value) VALUES ('jobs.settings_valid', ?)", doc); err != nil {
		t.Fatal(err)
	}

	if err := migrate(d); err != nil {
		t.Fatal(err)
	}

	var got string
	if err := d.QueryRow("SELECT value FROM kv WHERE key = 'settings'").Scan(&got); err != nil || got != doc {
		t.Fatalf("settings: %q %v", got, err)
	}
	var n int
	if err := d.QueryRow("SELECT COUNT(*) FROM kv WHERE key = 'jobs.settings_valid'").Scan(&n); err != nil || n != 0 {
		t.Errorf("old key left: %d %v", n, err)
	}
}

// Migration 0006: the German reasons of older runs become catalog keys.
func TestMigrationKeysRunErrors(t *testing.T) {
	d, _ := open(t)
	for _, q := range []string{
		"ALTER TABLE runs DROP COLUMN error_key",
		"ALTER TABLE runs DROP COLUMN error_names",
		"DELETE FROM schema_migrations WHERE name = '0006_run_error_key.sql'",
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	want := map[string][3]string{
		"MASTER_KEY fehlt":      {"MASTER_KEY is missing.", "run_error.no_key", ""},
		"Geheimnis fehlt: A, B": {"Secret missing: A, B", "run_error.secret", "A, B"},
		"skip.running":          {"The previous run was still running.", "run_error.running", ""},
		"skip.queue":            {"Waited too long for a free place.", "run_error.queue", ""},
		"exec format error":     {"exec format error", "", ""},
		"":                      {"", "", ""},
	}
	for old := range want {
		if _, err := d.Exec(`INSERT INTO runs (job, trigger, state, slot, started_at, error)
			VALUES (?, 'schedule', 'fail', '', '', ?)`, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(d); err != nil {
		t.Fatal(err)
	}

	for old, w := range want {
		var got [3]string
		row := d.QueryRow("SELECT error, error_key, error_names FROM runs WHERE job = ?", old)
		if err := row.Scan(&got[0], &got[1], &got[2]); err != nil || got != w {
			t.Errorf("%q became %q, %v; want %q", old, got, err, w)
		}
	}
}
