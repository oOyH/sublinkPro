package scheduler

import (
	"path/filepath"
	"sublink/database"
	"sublink/models"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupMaintenanceTestDB(t *testing.T) {
	t.Helper()
	origDB := database.DB
	origDialect := database.Dialect
	t.Cleanup(func() {
		database.DB = origDB
		database.Dialect = origDialect
	})

	dsn := filepath.Join(t.TempDir(), "maintenance_test.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB(): %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(&models.SystemSetting{}, &models.SubLogs{}, &models.Task{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	database.DB = db
	database.Dialect = database.DialectSQLite
	if err := models.InitSettingCache(); err != nil {
		t.Fatalf("InitSettingCache: %v", err)
	}
	if err := models.InitSubLogsCache(); err != nil {
		t.Fatalf("InitSubLogsCache: %v", err)
	}
	if err := models.InitTaskCache(); err != nil {
		t.Fatalf("InitTaskCache: %v", err)
	}
}

func TestAutoBackupConfigSaveAndSchedulerReload(t *testing.T) {
	setupMaintenanceTestDB(t)

	if _, err := SaveAutoBackupConfig(AutoBackupConfig{Enabled: true, CronExpr: "not-a-cron", KeepCount: 5}); err == nil {
		t.Fatalf("expected invalid cron expression to fail")
	}

	saved, err := SaveAutoBackupConfig(AutoBackupConfig{Enabled: true, CronExpr: "15 2 * * *", KeepCount: 7})
	if err != nil {
		t.Fatalf("SaveAutoBackupConfig failed: %v", err)
	}
	if !saved.Enabled || saved.CronExpr != "15 2 * * *" || saved.KeepCount != 7 {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	got := GetAutoBackupConfig()
	if !got.Enabled || got.CronExpr != "15 2 * * *" || got.KeepCount != 7 {
		t.Fatalf("unexpected loaded config: %+v", got)
	}

	sm := GetSchedulerManager()
	sm.mutex.RLock()
	_, exists := sm.jobs[JobIDAutoBackup]
	sm.mutex.RUnlock()
	if !exists {
		t.Fatalf("expected JobIDAutoBackup registered when enabled")
	}

	if _, err := SaveAutoBackupConfig(AutoBackupConfig{Enabled: false, CronExpr: "15 2 * * *", KeepCount: 7}); err != nil {
		t.Fatalf("disable auto backup failed: %v", err)
	}
	sm.mutex.RLock()
	_, exists = sm.jobs[JobIDAutoBackup]
	sm.mutex.RUnlock()
	if exists {
		t.Fatalf("expected JobIDAutoBackup removed when disabled")
	}
}

func TestExecuteDataCleanupTaskCleansOldSubLogsAndKeepsRecent(t *testing.T) {
	setupMaintenanceTestDB(t)

	oldLog := &models.SubLogs{
		IP:            "1.1.1.1",
		Date:          time.Now().AddDate(0, 0, -45).Format("2006-01-02 15:04:05"),
		Addr:          "old",
		Count:         1,
		SubcriptionID: 1,
		ShareID:       10,
	}
	recentLog := &models.SubLogs{
		IP:            "2.2.2.2",
		Date:          time.Now().AddDate(0, 0, -5).Format("2006-01-02 15:04:05"),
		Addr:          "recent",
		Count:         2,
		SubcriptionID: 1,
		ShareID:       10,
	}
	if err := oldLog.Add(); err != nil {
		t.Fatalf("add oldLog: %v", err)
	}
	if err := recentLog.Add(); err != nil {
		t.Fatalf("add recentLog: %v", err)
	}

	_, deletedLogs := ExecuteDataCleanupTask(30)
	if deletedLogs != 1 {
		t.Fatalf("deletedLogs = %d, want 1", deletedLogs)
	}

	remaining := models.GetSubLogsByShareID(10)
	if len(remaining) != 1 || remaining[0].IP != "2.2.2.2" {
		t.Fatalf("unexpected remaining sublogs in cache: %+v", remaining)
	}
}
