package backup

import (
	"archive/zip"
	"strings"
	"sublink/config"
	"sublink/database"
	"testing"
	"time"
)

func TestValidateBackupFilename(t *testing.T) {
	valid := []string{"sublink-backup-20261219-112233.000.zip", "manual.ZIP"}
	for _, name := range valid {
		if err := ValidateBackupFilename(name); err != nil {
			t.Fatalf("expected valid filename %q, got err: %v", name, err)
		}
	}

	invalid := []string{"", "   ", "../evil.zip", `..\evil.zip`, "dir/sub.zip", "sublink.db", "..zip"}
	for _, name := range invalid {
		if err := ValidateBackupFilename(name); err == nil {
			t.Fatalf("expected invalid filename %q to fail validation", name)
		}
	}
}

func TestCreateListPruneLocalBackupsAndNoRecursion(t *testing.T) {
	origDB := database.DB
	origDialect := database.Dialect
	t.Cleanup(func() {
		database.DB = origDB
		database.Dialect = origDialect
	})

	dbDir := t.TempDir()
	t.Setenv("SUBLINK_DB_PATH", dbDir)
	t.Setenv("SUBLINK_DSN", "")
	t.Setenv("SUBLINK_DEMO_MODE", "false")
	config.Load()

	if err := database.Init(); err != nil {
		t.Fatalf("database.Init failed: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatalf("database.DB.DB() failed: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	backupDir := DefaultBackupDir()

	// 连续创建 3 份备份，设置 keepCount=2 验证自动轮转
	for i := 0; i < 3; i++ {
		if _, err := CreateLocalBackup(backupDir, 2); err != nil {
			t.Fatalf("CreateLocalBackup #%d failed: %v", i+1, err)
		}
		time.Sleep(15 * time.Millisecond)
	}

	list, err := ListLocalBackups(backupDir)
	if err != nil {
		t.Fatalf("ListLocalBackups failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 backups after pruning, got %d", len(list))
	}

	// 验证最新的备份包里不包含 db/backups/ 递归目录，且包含 db/sublink.db
	zr, err := zip.OpenReader(backupDir + "/" + list[0].Filename)
	if err != nil {
		t.Fatalf("open backup zip failed: %v", err)
	}
	defer func() { _ = zr.Close() }()

	hasDB := false
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "db/backups/") || f.Name == "db/backups/" {
			t.Fatalf("backup zip should not recursively include db/backups/: %s", f.Name)
		}
		if f.Name == "db/sublink.db" {
			hasDB = true
		}
	}
	if !hasDB {
		t.Fatalf("backup zip missing db/sublink.db")
	}
}
