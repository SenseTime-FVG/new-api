package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

func GetClientIP(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"client_ip":       c.ClientIP(),
		"remote_addr":     c.Request.RemoteAddr,
		"x_forwarded_for": c.GetHeader("X-Forwarded-For"),
		"x_real_ip":       c.GetHeader("X-Real-IP"),
	})
}
