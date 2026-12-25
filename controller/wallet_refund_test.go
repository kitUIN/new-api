package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWalletRefundOnBehalf(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.WalletRefund{}, &model.WalletRefundApplication{}))
	const admin, regular, root = common.RoleAdminUser, common.RoleCommonUser, common.RoleRootUser
	require.NoError(t, db.Create(&[]model.User{
		{Id: 1, Username: "admin", AffCode: "admin", Role: admin, Quota: 800},
		{Id: 2, Username: "target", AffCode: "target", Role: regular, Quota: 500, DividendQuota: 2000},
		{Id: 3, Username: "peer", AffCode: "peer", Role: admin},
		{Id: 4, Username: "root", AffCode: "root", Role: root},
		{Id: 5, Username: "disabled-admin", AffCode: "disabled-admin", Role: admin, Status: common.UserStatusDisabled},
	}).Error)
	order := model.TopUp{UserId: 2, TradeNo: "target-paid", Money: 10, CreditedQuota: 1000,
		PaymentMethod: model.PaymentMethodXznPay, ProviderPayType: "alipay", Status: common.TopUpStatusSuccess}
	require.NoError(t, db.Create(&order).Error)

	call := func(actor, role int, target string, submit bool) []byte {
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Set("id", actor)
		ctx.Set("role", role)
		if target != "" {
			ctx.Params = gin.Params{{Key: "id", Value: target}}
		}
		if submit {
			ctx.Request = httptest.NewRequest(http.MethodPost, "/refund", strings.NewReader(
				`{"user_id":2,"requested_by_admin_id":4,"request_key":"refund-for-customer","amount_cents":300}`))
			RequestWalletRefund(ctx)
		} else {
			ctx.Request = httptest.NewRequest(http.MethodGet, "/refund/quote?user_id=2", nil)
			GetWalletRefundQuote(ctx)
		}
		return rec.Body.Bytes()
	}
	for _, tc := range []struct {
		actor, role int
		target      string
	}{
		{2, regular, "3"}, {2, admin, "1"}, {1, admin, "3"}, {1, admin, "4"},
		{5, admin, "2"}, {1, admin, "0"}, {1, admin, "bad"}, {1, admin, "99"},
	} {
		for _, submit := range []bool{false, true} {
			require.Contains(t, string(call(tc.actor, tc.role, tc.target, submit)), `"success":false`)
		}
	}
	require.Contains(t, string(call(4, root, "3", false)), `"success":true`)
	// Neither a query parameter nor the body can substitute for the target path.
	require.Contains(t, string(call(1, admin, "", false)), `"success":false`)
	require.Contains(t, string(call(1, admin, "", true)), `"success":false`)
	require.Contains(t, string(call(1, admin, "2", false)), `"max_amount_cents":500`)
	for range 2 {
		require.Contains(t, string(call(1, admin, "2", true)), `"success":true`)
	}
	// Another actor cannot reuse a key to retrieve the original request.
	require.Contains(t, string(call(2, regular, "", true)), `"success":false`)
	require.Contains(t, string(call(4, root, "2", true)), `"success":false`)
	var parts []model.WalletRefund
	require.NoError(t, db.Find(&parts).Error)
	require.Len(t, parts, 1)
	part := parts[0]
	require.Equal(t, 2, part.UserID)
	require.Equal(t, 1, part.RequestedByAdminID)
	require.Zero(t, part.ReviewerID)
	require.Equal(t, model.RefundPending, part.Status)
	require.Equal(t, order.TradeNo, part.OriginalTradeNo)
	var user, operator model.User
	require.NoError(t, db.First(&user, 2).Error)
	require.NoError(t, db.First(&operator, 1).Error)
	require.EqualValues(t, 200, user.Quota)
	require.EqualValues(t, 2000, user.DividendQuota)
	require.EqualValues(t, 800, operator.Quota)
	page := &common.PageInfo{Page: 1, PageSize: 10}
	filter := model.WalletHistoryFilter{RecordType: "refund"}
	for userID, wantAdminID := range map[int]int{0: 1, 2: 0} {
		items, _, err := model.GetWalletHistory(userID, filter, page)
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.Equal(t, wantAdminID, items[0].RequestedByAdminID)
	}
	rejected, err := model.ReviewWalletRefund(part.ID, 4, false, "reject")
	require.NoError(t, err)
	require.Equal(t, 1, rejected.RequestedByAdminID)
	require.Equal(t, 4, rejected.ReviewerID)
	require.NoError(t, db.First(&user, 2).Error)
	require.EqualValues(t, 500, user.Quota)
}
