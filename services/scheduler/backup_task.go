package scheduler

import (
	"fmt"
	"strconv"
	"strings"
	"sublink/models"
	backupSvc "sublink/services/backup"
	"sublink/utils"

	"github.com/robfig/cron/v3"
)

func cleanCronExpr(expr string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(expr)), " ")
}

func validate5FieldCron(expr string) error {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	_, err := parser.Parse(expr)
	return err
}

const (
	SettingAutoBackupEnabled   = "auto_backup_enabled"
	SettingAutoBackupCron      = "auto_backup_cron"
	SettingAutoBackupKeepCount = "auto_backup_keep_count"

	DefaultAutoBackupCron = "0 3 * * *" // 每天凌晨 3 点
)

// AutoBackupConfig 定时自动备份配置
type AutoBackupConfig struct {
	Enabled   bool   `json:"enabled"`
	CronExpr  string `json:"cron_expr"`
	KeepCount int    `json:"keep_count"`
}

// GetAutoBackupConfig 读取定时自动备份配置（带安全默认值）
func GetAutoBackupConfig() AutoBackupConfig {
	cfg := AutoBackupConfig{
		Enabled:   false,
		CronExpr:  DefaultAutoBackupCron,
		KeepCount: backupSvc.DefaultBackupKeepCount,
	}

	if val, err := models.GetSetting(SettingAutoBackupEnabled); err == nil {
		cfg.Enabled = strings.EqualFold(strings.TrimSpace(val), "true") || strings.TrimSpace(val) == "1"
	}
	if val, err := models.GetSetting(SettingAutoBackupCron); err == nil && strings.TrimSpace(val) != "" {
		cfg.CronExpr = strings.TrimSpace(val)
	}
	if val, err := models.GetSetting(SettingAutoBackupKeepCount); err == nil {
		if n, parseErr := strconv.Atoi(strings.TrimSpace(val)); parseErr == nil && n > 0 {
			cfg.KeepCount = n
		}
	}
	return cfg
}

// SaveAutoBackupConfig 校验并持久化定时自动备份配置，同时重载调度器
func SaveAutoBackupConfig(cfg AutoBackupConfig) (AutoBackupConfig, error) {
	cfg.CronExpr = cleanCronExpr(cfg.CronExpr)
	if cfg.CronExpr == "" {
		cfg.CronExpr = DefaultAutoBackupCron
	}
	if cfg.KeepCount <= 0 {
		cfg.KeepCount = backupSvc.DefaultBackupKeepCount
	}
	if cfg.KeepCount > 100 {
		cfg.KeepCount = 100
	}

	if err := validate5FieldCron(cfg.CronExpr); err != nil {
		return cfg, fmt.Errorf("无效的 Cron 表达式: %w", err)
	}

	enabledStr := "false"
	if cfg.Enabled {
		enabledStr = "true"
	}
	if err := models.SetSetting(SettingAutoBackupEnabled, enabledStr); err != nil {
		return cfg, err
	}
	if err := models.SetSetting(SettingAutoBackupCron, cfg.CronExpr); err != nil {
		return cfg, err
	}
	if err := models.SetSetting(SettingAutoBackupKeepCount, strconv.Itoa(cfg.KeepCount)); err != nil {
		return cfg, err
	}

	if err := GetSchedulerManager().ReloadAutoBackupTask(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// StartAutoBackupTask 按当前配置启动或移除定时自动备份任务
func (sm *SchedulerManager) StartAutoBackupTask() error {
	return sm.ReloadAutoBackupTask()
}

// ReloadAutoBackupTask 根据数据库配置重载定时自动备份任务
func (sm *SchedulerManager) ReloadAutoBackupTask() error {
	sm.mutex.Lock()
	defer sm.mutex.Unlock()

	if entryID, exists := sm.jobs[JobIDAutoBackup]; exists {
		sm.cron.Remove(entryID)
		delete(sm.jobs, JobIDAutoBackup)
	}

	cfg := GetAutoBackupConfig()
	if !cfg.Enabled {
		utils.Debug("定时自动备份未启用")
		return nil
	}

	cronExpr := cleanCronExpr(cfg.CronExpr)
	if cronExpr == "" {
		cronExpr = DefaultAutoBackupCron
	}
	keepCount := cfg.KeepCount
	if keepCount <= 0 {
		keepCount = backupSvc.DefaultBackupKeepCount
	}

	entryID, err := sm.cron.AddFunc(cronExpr, func() {
		ExecuteAutoBackupTask(keepCount)
	})
	if err != nil {
		utils.Error("添加定时自动备份任务失败 - Cron: %s, Error: %v", cronExpr, err)
		return err
	}

	sm.jobs[JobIDAutoBackup] = entryID
	utils.Info("成功添加定时自动备份任务 - Cron: %s, KeepCount: %d", cronExpr, keepCount)
	return nil
}

// ExecuteAutoBackupTask 执行一次自动本地备份
func ExecuteAutoBackupTask(keepCount int) {
	if models.IsDemoMode() {
		return
	}
	info, err := backupSvc.CreateLocalBackup(backupSvc.DefaultBackupDir(), keepCount)
	if err != nil {
		utils.Error("定时自动备份执行失败: %v", err)
		return
	}
	utils.Info("定时自动备份完成: %s (%d bytes)", info.Filename, info.Size)
}
