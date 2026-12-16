package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

func GetAllQuotaDates(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	username := c.Query("username")
	dates, err := model.GetAllQuotaDates(startTimestamp, endTimestamp, username)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetQuotaDatesByUser(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	dates, err := model.GetQuotaDataGroupByUser(startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
}

func quotaBreakdown(c *gin.Context) (userID int, dimension string, ok bool) {
	if raw := c.Query("user_id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "user_id must be a positive integer"})
			return 0, "", false
		}
		userID = id
	}
	dimension = c.DefaultQuery("dimension", "model")
	if dimension != "model" && dimension != "user" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "dimension must be model or user"})
		return 0, "", false
	}
	return userID, dimension, true
}

func GetQuotaDatesByGroup(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	userID, dimension, ok := quotaBreakdown(c)
	if !ok {
		return
	}

	var dates []*model.QuotaData
	var err error
	if dimension == "user" {
		dates, err = model.GetQuotaDataGroupByGroupUser(userID, startTimestamp, endTimestamp)
	} else if userID > 0 {
		dates, err = model.GetQuotaDataGroupByUserGroupModel(userID, startTimestamp, endTimestamp)
	} else {
		dates, err = model.GetQuotaDataGroupByGroupModel(startTimestamp, endTimestamp)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, dates)
}

func channelStatsRange(c *gin.Context) (int64, int64, bool) {
	c.Header("Cache-Control", "private, no-store")
	start, startErr := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if startErr != nil || endErr != nil || start < 0 || end < start {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid time range"})
		return 0, 0, false
	}
	return start, end, true
}

func GetQuotaDatesByChannel(c *gin.Context) {
	start, end, ok := channelStatsRange(c)
	if !ok {
		return
	}
	userID, dimension, ok := quotaBreakdown(c)
	if !ok {
		return
	}
	rows, err := model.GetChannelQuotaData(c.Request.Context(), start, end, userID, dimension, c.Query("performance") == "true")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

func GetChannelQuotaUsers(c *gin.Context) {
	start, end, ok := channelStatsRange(c)
	if !ok {
		return
	}
	users, err := model.GetChannelQuotaUsers(c.Request.Context(), start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, users)
}

func GetQuotaDataUsers(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	users, err := model.GetQuotaDataUsers(startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    users,
	})
}

func GetUserQuotaDatesByGroup(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	dates, err := model.GetQuotaDataGroupByUserGroupModel(userId, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
}

func GetUserQuotaDates(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	// 判断时间跨度是否超过 1 个月
	if endTimestamp-startTimestamp > 2592000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "时间跨度不能超过 1 个月",
		})
		return
	}
	dates, err := model.GetQuotaDataByUserId(userId, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}
