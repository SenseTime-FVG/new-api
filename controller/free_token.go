package controller

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func CreateFreeTokenBundle(c *gin.Context) {
	provided, valid := common.ValidateFreeTokenRequestAPIKey(c.Request.Header)
	if !provided {
		common.ApiErrorMsg(c, "missing X-Free-Token-API-Key header")
		return
	}
	if !valid {
		common.ApiErrorMsg(c, "free token api key invalid")
		return
	}

	var req service.FreeTokenBundleRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := common.DecodeJson(c.Request.Body, &req); err != nil {
			if !errors.Is(err, io.EOF) {
				common.ApiError(c, err)
				return
			}
		}
	}

	data, err := service.BuildFreeTokenBundle(req, getRequestBaseURL(c), c.ClientIP(), true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    data,
	})
}

func GetFreeTokenBundleByUsername(c *gin.Context) {
	username := strings.TrimSpace(c.Query("username"))
	if username == "" {
		common.ApiErrorMsg(c, "username is required")
		return
	}

	data, err := service.BuildFreeTokenBundleByUsername(username, getRequestBaseURL(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    data,
	})
}

func getRequestBaseURL(c *gin.Context) string {
	scheme := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
	if scheme == "" {
		if c.Request.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}
