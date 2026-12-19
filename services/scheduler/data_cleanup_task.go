package scheduler

import (
	"sublink/models"
	"sublink/utils"
	"time"
)

const (
	defaultDataCleanupCron          = "0 4 * * *" // 每天凌晨 4 点执行
	defaultDataCleanupRetentionDays = 30
)

// StartDataCleanupTask 启动访问日志与历史任务自动清理定时任务
func (sm *SchedulerManager) StartDataCleanupTask() error {
	sm.mutex.Lock()
	defer sm.mutex.Unlock()

	if entryID, exists := sm.jobs[JobIDDataCleanup]; exists {
		sm.cron.Remove(entryID)
		delete(sm.jobs, JobIDDataCleanup)
	}

	entryID, err := sm.cron.AddFunc(defaultDataCleanupCron, func() {
		ExecuteDataCleanupTask(defaultDataCleanupRetentionDays)
	})
	if err != nil {
		utils.Error("添加历史数据清理任务失败 - Cron: %s, Error: %v", defaultDataCleanupCron, err)
		return err
	}

	sm.jobs[JobIDDataCleanup] = entryID
	utils.Info("成功添加历史数据清理任务 - Cron: %s (保留 %d 天)", defaultDataCleanupCron, defaultDataCleanupRetentionDays)
	return nil
}

// ExecuteDataCleanupTask 清理超期的历史任务与订阅访问日志
func ExecuteDataCleanupTask(retentionDays int) (deletedTasks int64, deletedLogs int64) {
	if retentionDays <= 0 {
		retentionDays = defaultDataCleanupRetentionDays
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)

	tasksDeleted, err := models.CleanupOldTasks(cutoff)
	if err != nil {
		utils.Error("清理历史任务失败: %v", err)
	} else {
		deletedTasks = tasksDeleted
	}

	logsDeleted, err := models.CleanupOldSubLogs(cutoff)
	if err != nil {
		utils.Error("清理历史访问日志失败: %v", err)
	} else {
		deletedLogs = logsDeleted
	}

	if deletedTasks > 0 || deletedLogs > 0 {
		utils.Info("历史数据自动清理完成: 删除任务 %d 条，删除访问日志 %d 条（保留 %d 天）", deletedTasks, deletedLogs, retentionDays)
	}
	return deletedTasks, deletedLogs
}
