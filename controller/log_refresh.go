package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func RefreshAllLogs(c *gin.Context) { refreshLogs(c, 0) }

func RefreshUserLogs(c *gin.Context) {
	userID := c.GetInt("id")
	if userID <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	refreshLogs(c, userID)
}

func refreshLogs(c *gin.Context, userID int) {
	parts := strings.Split(c.Query("ids"), ",")
	if len(parts) > model.MaxLogRefreshIDs {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	ids := make([]int, 0, len(parts))
	var live []string
	for _, part := range parts {
		if owner, raw, ok := strings.Cut(part, ":"); ok {
			uid, err := strconv.Atoi(owner)
			if err != nil || uid < 0 || len(raw) != 36 || uuid.Validate(raw) != nil {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			live = append(live, part)
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id <= 0 {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		ids = append(ids, id)
	}
	logs, err := model.RefreshUsageLogs(userID, ids, live)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, logs)
}
