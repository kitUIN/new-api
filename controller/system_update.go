package controller

import (
	"context"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

type systemUpdateRequest struct {
	Repository string `json:"repository"`
	Version    string `json:"version"`
}

func configuredUpdateRepository() string {
	common.OptionMapRWMutex.RLock()
	repository := common.OptionMap["GitHubUpdateRepository"]
	common.OptionMapRWMutex.RUnlock()
	return repository
}

func CheckSystemUpdate(c *gin.Context) {
	repository := strings.TrimSpace(c.Query("repository"))
	if repository == "" {
		repository = configuredUpdateRepository()
	}

	info, err := service.CheckSystemUpdate(c.Request.Context(), repository)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, info)
}

func ApplySystemUpdate(c *gin.Context) {
	applySystemUpdate(c, service.ApplySystemUpdate)
}

func applySystemUpdate(c *gin.Context, apply func(context.Context, string, string) (*service.SystemUpdateInfo, error)) {
	var request systemUpdateRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiError(c, err)
		return
	}
	if strings.TrimSpace(request.Repository) == "" {
		request.Repository = configuredUpdateRepository()
	}

	// Once authorized, the update must survive a browser disconnect. Allow for
	// three two-minute GitHub requests plus version checks and systemd handoff.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 8*time.Minute)
	defer cancel()
	info, err := apply(ctx, request.Repository, strings.TrimSpace(request.Version))
	if err != nil {
		if c.Request.Context().Err() != nil {
			common.SysError("system update failed after client disconnected")
		}
		common.ApiError(c, err)
		return
	}
	common.SysLog("system update installed, restart scheduled")
	common.ApiSuccess(c, info)
}
