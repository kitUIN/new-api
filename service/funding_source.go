package service

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"time"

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
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount money.USD) error
	// Settle 根据差额调整资金来源（正数补扣，负数退还）
	Settle(delta money.USD) error
	// Refund 退还所有预扣费
	Refund() error
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

type WalletFunding struct {
	userId   int
	dividend money.USD // Dividend-funded portion of the outstanding charge.
	debits   types.TemporaryLots
	consumed money.USD // 实际预扣的用户额度
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

func (w *WalletFunding) PreConsume(amount money.USD) error {
	if amount <= 0 {
		return nil
	}
	change, err := model.PreConsumeWalletQuota(w.userId, amount, &w.debits)
	if err == nil {
		w.consumed += amount
		w.dividend += change
	}
	return err
}

func (w *WalletFunding) Settle(delta money.USD) error {
	change, err := model.AdjustWalletCharge(w.userId, delta, w.consumed, w.dividend, &w.debits)
	if err == nil {
		w.consumed += delta
		w.dividend += change
	}
	return err
}

func (w *WalletFunding) Refund() error {
	return w.Settle(-w.consumed)
}

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	requestId      string
	userId         int
	modelName      string
	amount         money.USD // 预扣的订阅额度（subConsume）
	subscriptionId int
	preConsumed    money.USD
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     money.USD
	AmountUsedAfter money.USD
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) PreConsume(_ money.USD) error {
	// amount 参数被忽略，使用内部 s.amount（已在构造时根据 preConsumedQuota 计算）
	res, err := model.PreConsumeUserSubscription(s.requestId, s.userId, s.modelName, 0, s.amount)
	if err != nil {
		return err
	}
	s.load(res)
	return nil
}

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

func (s *SubscriptionFunding) Settle(delta money.USD) error {
	if delta == 0 {
		return nil
	}
	return model.PostConsumeUserSubscriptionDelta(s.subscriptionId, delta)
}

func (s *SubscriptionFunding) Refund() error {
	if s.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionPreConsume(s.requestId)
	})
}

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}
