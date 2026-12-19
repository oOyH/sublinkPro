package routers

import (
	"sublink/api"
	"sublink/middlewares"

	"github.com/gin-gonic/gin"
)

func Templates(r *gin.Engine) {
	TempsGroup := r.Group("/api/v1/template")
	TempsGroup.Use(middlewares.AuthToken)
	{
		TempsGroup.POST("/add", middlewares.DemoModeRestrict, api.AddTemp)
		TempsGroup.POST("/delete", middlewares.DemoModeRestrict, api.DelTemp)
		TempsGroup.GET("/usage", api.GetTemplateUsage)
		TempsGroup.GET("/get", api.GetTempS)
		TempsGroup.POST("/update", middlewares.DemoModeRestrict, api.UpdateTemp)
		TempsGroup.GET("/presets", api.GetACL4SSRPresets)
		TempsGroup.POST("/convert", middlewares.DemoModeRestrict, api.ConvertRules)
		TempsGroup.POST("/ai/generate", middlewares.DemoModeRestrict, api.GenerateTemplateAICandidate)
		TempsGroup.POST("/ai/generate-stream", middlewares.DemoModeRestrict, api.GenerateTemplateAICandidateStream)
		TempsGroup.POST("/ai/validate", middlewares.DemoModeRestrict, api.ValidateTemplateAICandidate)
		TempsGroup.POST("/ai/apply", middlewares.DemoModeRestrict, api.ApplyTemplateAICandidate)
	}

}
