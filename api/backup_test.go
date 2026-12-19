package api

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sublink/config"
	"sublink/database"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestBackupSQLiteWALConsistencySnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)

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

	// 写入测试数据，确保 WAL 文件产生最新事务
	if err := database.DB.Exec("CREATE TABLE backup_probe (id INTEGER PRIMARY KEY, val TEXT)").Error; err != nil {
		t.Fatalf("create table failed: %v", err)
	}
	if err := database.DB.Exec("INSERT INTO backup_probe (val) VALUES (?)", "wal-snapshot-ok").Error; err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/backup/download", nil)

	Backup(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}

	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("open backup zip failed: %v", err)
	}

	var snapshotBytes []byte
	for _, f := range zr.File {
		if f.Name == "db/sublink.db-wal" || f.Name == "db/sublink.db-shm" || f.Name == "db/sublink.db-journal" {
			t.Fatalf("backup zip should not contain live WAL/SHM/journal file: %s", f.Name)
		}
		if f.Name == "db/sublink.db" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open db/sublink.db in zip failed: %v", err)
			}
			snapshotBytes, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read db/sublink.db in zip failed: %v", err)
			}
		}
	}
	if len(snapshotBytes) == 0 {
		t.Fatalf("backup zip missing db/sublink.db")
	}

	// 将快照解压到独立目录并用 SQLite 打开校验完整性与最新数据
	restorePath := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(restorePath, snapshotBytes, 0o600); err != nil {
		t.Fatalf("write restored db failed: %v", err)
	}
	restored, err := gorm.Open(sqlite.Open(restorePath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open restored db failed: %v", err)
	}
	restoredSQL, _ := restored.DB()
	defer func() { _ = restoredSQL.Close() }()

	var integrity string
	if err := restored.Raw("PRAGMA integrity_check").Scan(&integrity).Error; err != nil || integrity != "ok" {
		t.Fatalf("integrity_check = %q, err = %v", integrity, err)
	}
	var gotVal string
	if err := restored.Raw("SELECT val FROM backup_probe LIMIT 1").Scan(&gotVal).Error; err != nil || gotVal != "wal-snapshot-ok" {
		t.Fatalf("restored val = %q, err = %v, want wal-snapshot-ok", gotVal, err)
	}
}
