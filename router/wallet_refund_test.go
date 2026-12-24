package router

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminWalletRefundRoutes(t *testing.T) {
	setupRelayRouterTestDB(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.WalletRefund{}, &model.WalletRefundApplication{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "operator", Role: common.RoleAdminUser, AffCode: "op"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 2, Username: "customer", Quota: 500, AffCode: "customer"}).Error)
	require.NoError(t, db.Create(&model.TopUp{UserId: 2, TradeNo: "ALI", PaymentMethod: model.PaymentMethodXznPay,
		ProviderPayType: "alipay", Money: 10, CreditedQuota: 1000, Status: common.TopUpStatusSuccess}).Error)

	role := common.RoleCommonUser
	engine := gin.New()
	engine.Use(sessions.Sessions("test", cookie.NewStore([]byte("refund-route-test"))))
	engine.Use(func(c *gin.Context) {
		session := sessions.Default(c)
		session.Set("id", 1)
		session.Set("username", "operator")
		session.Set("role", role)
		session.Set("status", common.UserStatusEnabled)
		c.Next()
	})
	SetApiRouter(engine)
	for _, route := range engine.Routes() {
		require.NotEqual(t, "/api/user/refund/quote", route.Path)
		require.NotEqual(t, "/api/user/refund", route.Path)
	}
	call := func(method, path string) string {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"request_key":"admin-refund-test","amount_cents":441}`))
		req.Header.Set("New-Api-User", "1")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	const path = "/api/user/2/refund"
	require.Contains(t, call("GET", path+"/quote"), `"success":false`)
	require.Contains(t, call("POST", path), `"success":false`)
	role = common.RoleAdminUser
	require.Contains(t, call("GET", path+"/quote"), `"max_amount_cents":500`)
	require.Contains(t, call("POST", path), `"status":"refund_pending"`)
	require.Contains(t, call("GET", path+"/quote"), `"frozen_amount_cents":441`)
	require.Contains(t, call("GET", "/api/user/refund/pending"), `"pending_count":1`)
}
