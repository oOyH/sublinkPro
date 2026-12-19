package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	backupSvc "sublink/services/backup"
	"sublink/services/scheduler"
	"sublink/utils"

	"github.com/gin-gonic/gin"
)

func Backup(c *gin.Context) {
	tmpFile, err := os.CreateTemp("", "backup-*.zip")
	if err != nil {
		utils.FailWithMsg(c, "Failed to create temp file")
		return
	}
	defer os.Remove(tmpFile.Name())
	defer tmpFile.Close()

	if err := backupSvc.BuildBackupZip(tmpFile); err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}

	if err := tmpFile.Sync(); err != nil {
		utils.FailWithMsg(c, "Failed to sync temp file: "+err.Error())
		return
	}

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", "attachment; filename=sublink-pro-backup.zip")

	if _, err := tmpFile.Seek(0, 0); err != nil {
		utils.FailWithMsg(c, "Failed to seek temp file: "+err.Error())
		return
	}

	if _, err := io.Copy(c.Writer, tmpFile); err != nil {
		utils.FailWithMsg(c, "Failed to send file to client: "+err.Error())
		return
	}
}

// BackupCreate 创建一份本地快照备份并按保留策略自动轮转清理
func BackupCreate(c *gin.Context) {
	keepCount := backupSvc.DefaultBackupKeepCount
	if raw := c.Query("keep"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			keepCount = parsed
		}
	}

	info, err := backupSvc.CreateLocalBackup(backupSvc.DefaultBackupDir(), keepCount)
	if err != nil {
		utils.FailWithMsg(c, "创建本地备份失败: "+err.Error())
		return
	}
	utils.OkDetailed(c, "创建备份成功", info)
}

// BackupList 列出所有本地历史备份
func BackupList(c *gin.Context) {
	list, err := backupSvc.ListLocalBackups(backupSvc.DefaultBackupDir())
	if err != nil {
		utils.FailWithMsg(c, "获取备份列表失败: "+err.Error())
		return
	}
	utils.OkDetailed(c, "获取成功", list)
}

// BackupDownloadFile 安全下载指定本地备份文件
func BackupDownloadFile(c *gin.Context) {
	filename := c.Param("filename")
	if err := backupSvc.ValidateBackupFilename(filename); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
		return
	}

	fullPath := filepath.Join(backupSvc.DefaultBackupDir(), filename)
	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "备份文件不存在"})
		return
	}

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.File(fullPath)
}

// BackupDeleteFile 安全删除指定本地备份文件
func BackupDeleteFile(c *gin.Context) {
	filename := c.Param("filename")
	if err := backupSvc.ValidateBackupFilename(filename); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
		return
	}

	fullPath := filepath.Join(backupSvc.DefaultBackupDir(), filename)
	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "备份文件不存在"})
		return
	}
	if err := os.Remove(fullPath); err != nil {
		utils.FailWithMsg(c, "删除备份文件失败: "+err.Error())
		return
	}
	utils.OkWithMsg(c, "删除成功")
}

// BackupConfigGet 获取定时自动备份配置
func BackupConfigGet(c *gin.Context) {
	cfg := scheduler.GetAutoBackupConfig()
	utils.OkDetailed(c, "获取成功", cfg)
}

// BackupConfigSave 保存定时自动备份配置并重载定时任务
func BackupConfigSave(c *gin.Context) {
	var req scheduler.AutoBackupConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "参数错误: " + err.Error()})
		return
	}
	saved, err := scheduler.SaveAutoBackupConfig(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
		return
	}
	utils.OkDetailed(c, "保存成功", saved)
}
