package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func PreviewBillingDividend(c *gin.Context) { billingDividend(c, false) }

func ConfirmBillingDividend(c *gin.Context) { billingDividend(c, true) }

func billingDividend(c *gin.Context, confirm bool) {
	var input struct {
		model.DividendFilters
		Month     string `json:"month"`
		StartTime int64  `json:"start_time"`
		EndTime   int64  `json:"end_time"`
		PreviewID string `json:"preview_id"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || (confirm && len(input.PreviewID) != 64) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid dividend request"})
		return
	}
	if input.Month != "" {
		_, start, end, err := service.BillingAuditMonth(input.Month)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		input.StartTime, input.EndTime = start, end
	} else if input.StartTime <= 0 || input.EndTime <= input.StartTime || input.RequestKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择有效的消费时间范围"})
		return
	}
	if !confirm {
		input.PreviewID = ""
	}
	result, err := model.DistributeTemporaryQuota(input.Month, input.StartTime, input.EndTime, input.DividendFilters, input.PreviewID, c.GetInt("id"))
	if errors.Is(err, model.ErrDividendChanged) || errors.Is(err, model.ErrNoDividend) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func GetBillingAudit(c *gin.Context) {
	month, _, _, err := service.BillingAuditMonth(c.Query("month"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	result, err := service.GetBillingAuditSummary(month)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func SaveBillingAuditExcludedGroups(c *gin.Context) {
	var input struct {
		Month  string   `json:"month" binding:"required"`
		Groups []string `json:"excluded_groups" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "month and excluded_groups are required"})
		return
	}
	month, _, _, err := service.BillingAuditMonth(input.Month)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := model.SaveBillingAuditExcludedGroups(month, input.Groups, c.GetInt("id")); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func GetBillingAuditTopUps(c *gin.Context) {
	_, start, end, err := service.BillingAuditMonth(c.Query("month"))
	page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || pageErr != nil || sizeErr != nil || page < 1 || page > 1000000 || size < 1 || size > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid month or pagination"})
		return
	}
	view := c.DefaultQuery("view", "orders")
	if view != "orders" && view != "users" && view != "days" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid view"})
		return
	}
	if view == "days" {
		rows, total, err := model.GetBillingDailyTopUps(start, end, page, size)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "total": total}})
		return
	}
	if view == "users" {
		rows, total, err := model.GetBillingUserTopUps(start, end, page, size)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "total": total}})
		return
	}
	rows, total, err := model.GetBillingTopUps(start, end, page, size)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "total": total}})
}

func SaveBillingAuditCost(c *gin.Context) {
	id := 0
	if c.Param("id") != "" {
		parsed, err := strconv.Atoi(c.Param("id"))
		if err != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid cost id"})
			return
		}
		id = parsed
	}
	var input service.BillingCostInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid cost input"})
		return
	}
	if err := service.SaveBillingCost(id, c.GetInt("id"), input, c.Request.Method == http.MethodDelete); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
