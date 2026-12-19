package routers

import (
	"sublink/api"
	"sublink/middlewares"

	"github.com/gin-gonic/gin"
)

func Backup(r *gin.Engine) {
	BackupGroup := r.Group("/api/v1/backup")
	BackupGroup.Use(middlewares.AuthToken)
	{
		// 演示模式下禁止备份
		BackupGroup.GET("/download", middlewares.DemoModeRestrict, api.Backup)
		BackupGroup.GET("/download/:filename", middlewares.DemoModeRestrict, api.BackupDownloadFile)
		BackupGroup.GET("/list", middlewares.DemoModeRestrict, api.BackupList)
		BackupGroup.POST("/create", middlewares.DemoModeRestrict, api.BackupCreate)
		BackupGroup.DELETE("/:filename", middlewares.DemoModeRestrict, api.BackupDeleteFile)
		BackupGroup.GET("/config", middlewares.DemoModeRestrict, api.BackupConfigGet)
		BackupGroup.POST("/config", middlewares.DemoModeRestrict, api.BackupConfigSave)
	}

}
