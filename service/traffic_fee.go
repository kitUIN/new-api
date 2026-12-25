package service

import (
	"github.com/QuantumNous/new-api/pkg/money"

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
	common.OptionMapRWMutex.RUnlock()
	return calculateTrafficFee(*body.RawSize, settings.TrafficFreeMiB, settings.TrafficUSDPerMiB)
}

func calculateTrafficFee(size int64, free int, price float64) *relaycommon.RequestTrafficFee {
	if size <= 0 || free < 0 || free > 1048576 || !(price > 0 && price <= 1000) {
		return nil
	}
	const mib = 1 << 20
	excess := size - int64(free)*mib
	if excess <= 0 {
		return nil
	}
	billableMiB := decimal.NewFromInt(excess).DivRound(decimal.NewFromInt(mib), 2)
	quota, err := money.FromDecimal(billableMiB.Mul(decimal.NewFromFloat(price)))
	if err != nil || quota <= 0 {
		return nil
	}
	return &relaycommon.RequestTrafficFee{
		FreeMiB:     free,
		BillableMiB: billableMiB.InexactFloat64(),
		USDPerMiB:   price,
		Quota:       quota,
	}
}
