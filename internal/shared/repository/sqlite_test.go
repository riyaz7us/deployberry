package repository

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
)

// openTestDatabase opens the panel's database at path and closes it after the test.
func openTestDatabase(t *testing.T, path string) {
	t.Helper()
	dataDir, dbPath := globals.DATA_DIR, globals.DB_PATH
	globals.DATA_DIR, globals.DB_PATH = filepath.Dir(path), path
	t.Cleanup(func() {
		_ = Close()
		globals.DATA_DIR, globals.DB_PATH = dataDir, dbPath
	})
	if err := InitDatabase(); err != nil {
		t.Fatal(err)
	}
}

// Databases from native installations have a "backups" table of their own.
func TestBackupsInUpgradedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE `backups` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL,`path` text NOT NULL,`type` text NOT NULL,`size` integer)",
		"INSERT INTO backups (name, path, type) VALUES ('old', '/old.sql', 'mysql')",
	} {
		if _, err := old.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	openTestDatabase(t, path)
	if err := GetDB().Create(&Backup{ApplicationID: 1, AppName: "shop", Status: "queued"}).Error; err != nil {
		t.Fatalf("no backup can be made after an upgrade: %v", err)
	}
	var name string
	if err := GetDB().Raw("SELECT name FROM backups").Scan(&name).Error; err != nil || name != "old" {
		t.Errorf("the old table was changed: %q, %v", name, err)
	}
}
