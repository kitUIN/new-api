package service

import (
	"github.com/QuantumNous/new-api/pkg/money"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
)

// ---------------------------------------------------------------------------
// FundingSource — 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

type WalletFunding struct {
	dividend money.USD // Dividend-funded portion of the outstanding charge.
	debits   types.TemporaryLots
	consumed money.USD // 实际预扣的用户额度
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	subscriptionId int
	preConsumed    money.USD
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     money.USD
	AmountUsedAfter money.USD
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) load(res *model.SubscriptionPreConsumeResult) {
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	// 获取订阅计划信息
	if planInfo, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(res.UserSubscriptionId); err == nil && planInfo != nil {
		s.PlanId = planInfo.PlanId
		s.PlanTitle = planInfo.PlanTitle
	}
}
