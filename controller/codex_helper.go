package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func helperError(c *gin.Context, err error) {
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(err, h.ErrInput):
		status = 400
	case errors.Is(err, h.ErrInvalid):
		status = 401
	case errors.Is(err, h.ErrDenied), errors.Is(err, h.ErrChanged):
		status = 403
	case errors.Is(err, h.ErrConflict), errors.Is(err, h.ErrCheck), errors.Is(err, h.ErrKeyLimit):
		status = 409
	case errors.Is(err, h.ErrExpired):
		status = 410
	default:
		err = h.ErrUnavailable
	}
	c.JSON(status, gin.H{"success": false, "code": err.Error(), "message": http.StatusText(status), "request_id": c.GetString(common.RequestIdKey)})
}

func DownloadCodexHelper(c *gin.Context) {
	var d h.Download
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &d) != nil {
		helperError(c, h.ErrInput)
		return
	}
	svc, err := service.CodexHelper(c.Request.Context(), c.ClientIP())
	if err != nil {
		helperError(c, err)
		return
	}
	data, err := svc.Issue(c.Request.Context(), c.GetInt("id"), d)
	if err != nil {
		helperError(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Accept-Ranges", "none")
	c.Header("Content-Disposition", `attachment; filename="ChatGPTHelper.exe"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/octet-stream", data)
}

func CodexHelperConfig(c *gin.Context) {
	var req h.Request
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &req) != nil {
		helperError(c, h.ErrInput)
		return
	}
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || len(c.GetHeader("X-Helper-Instance")) != 43 {
		helperError(c, h.ErrInvalid)
		return
	}
	svc, err := service.CodexHelper(c.Request.Context(), c.ClientIP())
	if err != nil {
		helperError(c, err)
		return
	}
	data, err := svc.Redeem(c.Request.Context(), req, token, c.GetHeader("X-Helper-Instance"))
	if err != nil {
		helperError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}
