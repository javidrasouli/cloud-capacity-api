package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		lang, ok := c.GetQuery("lang")
		if !ok || lang == "" {
			lang = "fa"
		}
		errorResponse, status := model.GetErrorResponse(c.Errors.Last().Err, lang)
		c.JSON(status, errorResponse)
	}
}
