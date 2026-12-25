package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func ListUpstreamProxies(c *gin.Context) {
	proxies, err := model.ListUpstreamProxies()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, proxies)
}

func AddUpstreamProxies(c *gin.Context) {
	var req struct {
		Items []service.UpstreamProxyInput `json:"items"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorMsg(c, "无效的代理列表")
		return
	}
	if err := service.AddUpstreamProxies(req.Items); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func UpdateUpstreamProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	var req service.UpstreamProxyInput
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		common.ApiErrorMsg(c, "无效的代理配置")
		return
	}
	if err = service.UpdateUpstreamProxy(id, req); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func SetUpstreamProxyEnabled(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil || req.Enabled == nil {
		common.ApiErrorMsg(c, "无效的代理配置")
		return
	}
	if err := model.SetUpstreamProxyEnabled(id, *req.Enabled); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func ProbeUpstreamProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的代理 ID")
		return
	}
	result, err := service.ProbeUpstreamProxy(c.Request.Context(), id, c.Param("kind"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func DeleteUpstreamProxy(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的代理 ID")
		return
	}
	if err = model.DeleteUpstreamProxy(id); err != nil {
		common.ApiError(c, err)
		return
	}
	service.ResetProxyClientCache()
	common.ApiSuccess(c, nil)
}

func SetOpenAIAccountProxy(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var req service.OpenAIProxyChoice
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorMsg(c, "无效的代理配置")
		return
	}
	if err := service.SetOpenAIAccountProxy(id, req); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
