package service

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// RequestTrafficFee measures the decoded client body, not the upstream body
// (which can change with a retry, compression or a WS continuation).
func RequestTrafficFee(c *gin.Context, info *relaycommon.RelayInfo) *relaycommon.RequestTrafficFee {
	if info.IsCountTokens || info.ResponsesWebSocketWarmup {
		return nil
	}
	body := common.GetRequestBodyInfo(c, constant.ContextKeyClientRequestBodyInfo)
	if body == nil || body.RawSize == nil {
		return nil
	}
	common.OptionMapRWMutex.RLock()
	settings := *operation_setting.GetQuotaSetting()
	quotaPerUnit := common.QuotaPerUnit
	common.OptionMapRWMutex.RUnlock()
	return calculateTrafficFee(*body.RawSize, settings.TrafficFreeMiB, settings.TrafficUSDPerMiB, quotaPerUnit)
}

func calculateTrafficFee(size int64, free int, price, quotaPerUnit float64) *relaycommon.RequestTrafficFee {
	if size <= 0 || free < 0 || free > 1048576 || !(price > 0 && price <= 1000) || !(quotaPerUnit > 0) || math.IsInf(quotaPerUnit, 0) {
		return nil
	}
	const mib = 1 << 20
	excess := size - int64(free)*mib
	if excess <= 0 {
		return nil
	}
	billableMiB := decimal.NewFromInt(excess).DivRound(decimal.NewFromInt(mib), 2)
	quota := billableMiB.Mul(decimal.NewFromFloat(price)).Mul(decimal.NewFromFloat(quotaPerUnit)).Round(0)
	if !quota.IsPositive() || quota.GreaterThan(decimal.NewFromInt(math.MaxInt)) {
		return nil
	}
	return &relaycommon.RequestTrafficFee{
		FreeMiB:     free,
		BillableMiB: billableMiB.InexactFloat64(),
		USDPerMiB:   price,
		Quota:       int(quota.IntPart()),
	}
}
