package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetWalletRefundQuote(c *gin.Context) {
	quote, err := model.GetWalletRefundQuote(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, quote)
}

func GetPendingWalletRefundCount(c *gin.Context) {
	count, err := model.GetPendingWalletRefundCount()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"pending_count": count})
}

func RequestWalletRefund(c *gin.Context) {
	var req struct {
		AmountCents int64  `json:"amount_cents"`
		RequestKey  string `json:"request_key"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	parts, err := model.CreateWalletRefund(c.GetInt("id"), req.AmountCents, req.RequestKey)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, parts)
}

func AdminReviewWalletRefund(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil || len(req.Reason) > 1000 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	switch req.Action {
	case "approve":
		client, clientErr := getXznPayClient()
		if clientErr != nil {
			common.ApiError(c, clientErr)
			return
		}
		err = service.ApproveWalletRefund(c.Request.Context(), client, id, c.GetInt("id"), req.Reason)
	case "reject":
		_, err = model.ReviewWalletRefund(id, c.GetInt("id"), false, req.Reason)
	case "resolve_success", "resolve_failed":
		err = model.ReconcileWalletRefund(id, c.GetInt("id"), req.Action == "resolve_success", req.Reason)
	default:
		common.ApiErrorMsg(c, "无效的审核操作")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
