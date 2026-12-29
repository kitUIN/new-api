package controller

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

var t3CodeInstanceID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

func GetT3CodeUsage(c *gin.Context) {
	scheme, token, ok := strings.Cut(c.GetHeader("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	userID, userGroup, err := model.ValidateT3CodeUsageToken(c.Request.Context(), strings.TrimSpace(token))
	if errors.Is(err, model.ErrTokenInvalid) {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Set("id", userID)
	group := strings.TrimSpace(c.Query("group"))
	instance := strings.TrimSpace(c.Query("providerInstanceId"))
	if instance != "" && !t3CodeInstanceID.MatchString(instance) {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	balance, err := model.GetUserQuota(userID, false)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	upstreams, err := service.T3CodeUpstreamAccounts(userGroup, group, instance)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	// A prepaid wallet has no percentage denominator. T3 Code renders the
	// account label even when its windows array is empty.
	wallet := service.T3CodeAccount{
		ID:      "wallet",
		Label:   common.TranslateMessage(c, i18n.MsgT3CodeBalance) + " · $" + balance.String(),
		Windows: []service.T3CodeWindow{},
	}
	c.JSON(http.StatusOK, gin.H{
		"version":  1,
		"accounts": append([]service.T3CodeAccount{wallet}, upstreams...),
	})
}
