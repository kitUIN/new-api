package service

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/internal/billing"
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http"

	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// BillingSession — 统一计费会话
// ---------------------------------------------------------------------------

// BillingSession 封装单次请求的预扣费/结算/退款生命周期。
// 实现 relaycommon.BillingSettler 接口。
type BillingSession struct {
	relayInfo        *relaycommon.RelayInfo
	funding          FundingSource
	preConsumedQuota money.USD // 实际预扣额度（信任用户可能为 0）

	charge   model.RelayCharge
	settled  bool // Settle 全部完成（资金 + 令牌）
	refunded bool // Refund 已调用
	mu       sync.Mutex
}

// Settle commits funding and token deltas together. Retry a failed transaction
// with the same receipt, without exposing a partially applied funding split.
func (s *BillingSession) Settle(actual money.USD) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled || s.refunded {
		return nil
	}
	delta := actual - s.preConsumedQuota
	if err := s.charge.Apply(delta, false, false); err != nil {
		return err
	}
	s.settled = true
	s.syncCharge(delta)
	return nil
}
func (s *BillingSession) syncCharge(delta money.USD) {
	if w, ok := s.funding.(*WalletFunding); ok {
		w.dividend, w.debits, w.consumed = s.charge.Dividend, s.charge.Lots, s.charge.Charged
		s.relayInfo.DividendCharged, s.relayInfo.TemporaryDebits = w.dividend, w.debits
	} else {
		s.relayInfo.SubscriptionPostDelta += delta
	}
}

func (s *BillingSession) Refund(c *gin.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.needsRefundLocked() {
		return
	}
	if err := s.charge.Apply(-s.charge.Charged, false, true); err != nil {
		logger.LogError(c, fmt.Sprintf("refund %s failed: %v", s.relayInfo.RequestId, err))
		return
	}
	s.refunded = true
}

// NeedsRefund 返回是否存在需要退还的预扣状态。
func (s *BillingSession) NeedsRefund() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.needsRefundLocked()
}

func (s *BillingSession) needsRefundLocked() bool {
	return !s.settled && !s.refunded && s.charge.Charged > 0
}

// GetPreConsumedQuota 返回实际预扣的额度。
func (s *BillingSession) GetPreConsumedQuota() money.USD {
	return s.preConsumedQuota
}

// ---------------------------------------------------------------------------
// PreConsume — 统一预扣费入口（含信任额度旁路）
// ---------------------------------------------------------------------------

// preConsume 执行预扣费：信任检查 -> 令牌预扣 -> 资金来源预扣。
// 任一步骤失败时原子回滚已完成的步骤。
func (s *BillingSession) preConsume(c *gin.Context, quota money.USD) *types.NewAPIError {
	effectiveQuota := quota

	// ---- 信任额度旁路 ----
	if s.shouldTrust(c) {
		effectiveQuota = 0
		logger.LogInfo(c, fmt.Sprintf("用户 %d 额度充足, 信任且不需要预扣费 (funding=%s)", s.relayInfo.UserId, s.funding.Source()))
	} else if effectiveQuota > 0 {
		logger.LogInfo(c, fmt.Sprintf("用户 %d 需要预扣费 %s (funding=%s)", s.relayInfo.UserId, logger.FormatQuota(effectiveQuota), s.funding.Source()))
	}

	s.charge = model.RelayCharge{UserID: s.relayInfo.UserId, RequestID: s.relayInfo.RequestId}
	if !s.relayInfo.IsPlayground {
		s.charge.TokenID = s.relayInfo.TokenId
	}
	var err error
	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		var res *model.SubscriptionPreConsumeResult
		res, err = s.charge.ReserveSubscription(effectiveQuota)
		if err == nil {
			sub.load(res)
			effectiveQuota = res.PreConsumed
		}
	} else {
		err = s.charge.Apply(effectiveQuota, true, false)
		if err == nil {
			s.syncCharge(0)
		}
	}
	if err != nil {
		if errors.Is(err, model.ErrTaskTokenQuota) {
			return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if errors.Is(err, model.ErrInsufficientWalletQuota) {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if errors.Is(err, model.ErrNoSubscription) || errors.Is(err, model.ErrSubscriptionQuota) {
			errMsg := err.Error()
			return types.NewErrorWithStatusCode(fmt.Errorf("订阅额度不足或未配置订阅: %s", errMsg), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}

	s.preConsumedQuota = effectiveQuota

	// ---- 同步 RelayInfo 兼容字段 ----
	s.syncRelayInfo()

	return nil
}

// shouldTrust 统一信任额度检查，适用于钱包和订阅。
func (s *BillingSession) shouldTrust(c *gin.Context) bool {
	// 异步任务（ForcePreConsume=true）必须预扣全额，不允许信任旁路
	if s.relayInfo.ForcePreConsume {
		return false
	}

	trustQuota := common.GetTrustQuota()
	if trustQuota <= 0 {
		return false
	}

	// 检查令牌是否充足
	tokenTrusted := s.relayInfo.TokenUnlimited
	if !tokenTrusted {
		tokenQuota, _ := c.Get("token_quota")
		amount, _ := tokenQuota.(money.USD)
		tokenTrusted = amount > trustQuota
	}
	if !tokenTrusted {
		return false
	}

	switch s.funding.Source() {
	case BillingSourceWallet:
		return s.relayInfo.UserQuota > trustQuota
	case BillingSourceSubscription:
		// 订阅不能启用信任旁路。原因：
		// 1. PreConsumeUserSubscription 要求 amount>0 来创建预扣记录并锁定订阅
		// 2. SubscriptionFunding.PreConsume 忽略参数，始终用 s.amount 预扣
		// 3. 若信任旁路将 effectiveQuota 设为 0，会导致 preConsumedQuota 与实际订阅预扣不一致
		return false
	default:
		return false
	}
}

// syncRelayInfo 将 BillingSession 的状态同步到 RelayInfo 的兼容字段上。
func (s *BillingSession) syncRelayInfo() {
	info := s.relayInfo
	info.FinalPreConsumedQuota = s.preConsumedQuota
	info.BillingSource = s.funding.Source()
	if wallet, ok := s.funding.(*WalletFunding); ok {
		info.DividendCharged = wallet.dividend
		info.TemporaryDebits = wallet.debits
	}

	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		info.SubscriptionId = sub.subscriptionId
		info.SubscriptionPreConsumed = sub.preConsumed
		info.SubscriptionPostDelta = 0
		info.SubscriptionAmountTotal = sub.AmountTotal
		info.SubscriptionAmountUsedAfterPreConsume = sub.AmountUsedAfter
		info.SubscriptionPlanId = sub.PlanId
		info.SubscriptionPlanTitle = sub.PlanTitle
	} else {
		info.SubscriptionId = 0
		info.SubscriptionPreConsumed = 0
	}
}

// ---------------------------------------------------------------------------
// NewBillingSession 工厂 — 根据计费偏好创建会话并处理回退
// ---------------------------------------------------------------------------

// NewBillingSession 根据用户计费偏好创建 BillingSession，处理 subscription_first / wallet_first 的回退。
func NewBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota money.USD) (*BillingSession, *types.NewAPIError) {
	if relayInfo == nil {
		return nil, types.NewError(fmt.Errorf("relayInfo is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	pref := common.NormalizeBillingPreference(relayInfo.UserSetting.BillingPreference)

	// 钱包路径需要先检查用户额度
	tryWallet := func() (*BillingSession, *types.NewAPIError) {
		userQuota, allowed, err := model.CheckWalletQuota(relayInfo.UserId, max(1, preConsumedQuota))
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		if !allowed && userQuota <= 0 {
			return nil, types.NewErrorWithStatusCode(
				fmt.Errorf("用户额度不足, 剩余额度: %s", logger.FormatQuota(userQuota)),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if !allowed {
			return nil, types.NewErrorWithStatusCode(
				fmt.Errorf("预扣费额度失败, 用户剩余额度: %s, 需要预扣费额度: %s", logger.FormatQuota(userQuota), logger.FormatQuota(preConsumedQuota)),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		relayInfo.UserQuota = userQuota

		session := &BillingSession{
			relayInfo: relayInfo,
			funding:   &WalletFunding{userId: relayInfo.UserId},
		}
		if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	trySubscription := func() (*BillingSession, *types.NewAPIError) {
		subConsume := preConsumedQuota
		if subConsume <= 0 {
			subConsume = 1
		}
		session := &BillingSession{
			relayInfo: relayInfo,
			funding: &SubscriptionFunding{
				requestId: relayInfo.RequestId,
				userId:    relayInfo.UserId,
				modelName: relayInfo.OriginModelName,
				amount:    subConsume,
			},
		}
		// 必须传 subConsume 而非 preConsumedQuota，保证 SubscriptionFunding.amount、
		// preConsume 参数和 FinalPreConsumedQuota 三者一致，避免订阅多扣费。
		if apiErr := session.preConsume(c, subConsume); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	sources := billing.Sources(pref)
	for i, source := range sources {
		if source == billing.Subscription && i == 0 && len(sources) > 1 {
			active, err := model.HasActiveUserSubscription(relayInfo.UserId)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
			}
			if !active {
				continue
			}
		}
		attempt := tryWallet
		if source == billing.Subscription {
			attempt = trySubscription
		}
		session, err := attempt()
		if err == nil || err.GetErrorCode() != types.ErrorCodeInsufficientUserQuota || i == len(sources)-1 {
			return session, err
		}
	}
	panic("empty funding preference")
}

func (s *BillingSession) reserveRealtime(total money.USD) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delta := total - s.preConsumedQuota
	if delta <= 0 || s.settled || s.refunded {
		return nil
	}
	if err := s.charge.Apply(delta, true, false); err != nil {
		return err
	}
	s.preConsumedQuota = total
	s.relayInfo.FinalPreConsumedQuota = total
	s.syncCharge(delta)
	return nil
}
