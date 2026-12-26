package service

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"math"

	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

var quotaWarningCooldownStore sync.Map

func realtimeUsage(u *dto.RealtimeUsage) *dto.Usage {
	return &dto.Usage{TotalTokens: u.TotalTokens, PromptTokens: u.InputTokens, CompletionTokens: u.OutputTokens, PromptTokensDetails: u.InputTokenDetails, CompletionTokenDetails: u.OutputTokenDetails}
}

// Each response reports cumulative usage to the same billing session. Reserve
// only the increase; the final post reconciles it like any other request.
func PreWssConsumeQuota(ctx *gin.Context, info *relaycommon.RelayInfo, total *dto.RealtimeUsage) error {
	session, ok := info.Billing.(*BillingSession)
	if !ok {
		return nil
	}
	usage := realtimeUsage(total)
	summary := calculateTextQuotaSummary(ctx, info, usage)
	applyTieredTextQuota(info, &summary, usage)
	return session.reserveRealtime(summary.Quota + info.TrafficFeeQuota())
}

func PostWssConsumeQuota(ctx *gin.Context, info *relaycommon.RelayInfo, _ string, total *dto.RealtimeUsage, extra string) {
	PostAudioConsumeQuota(ctx, info, realtimeUsage(total), extra)
}

func CalcOpenRouterCacheCreateTokens(usage dto.Usage, priceData types.PriceData) int {
	cost, ok := usage.Cost.(float64)
	if !ok || cost <= 0 || priceData.TokenPrices == nil {
		return 0
	}
	prices := priceData.TokenPrices
	quotaPrice := prices.Input / 1e6
	promptCacheCreatePrice := types.PriceOr(prices.CacheWrite, prices.Input) / 1e6
	if promptCacheCreatePrice == quotaPrice {
		return 0
	}
	promptCacheReadPrice := types.PriceOr(prices.CacheRead, prices.Input) / 1e6
	completionPrice := prices.Output / 1e6
	totalPromptTokens := float64(usage.PromptTokens)
	completionTokens := float64(usage.CompletionTokens)
	promptCacheReadTokens := float64(usage.PromptTokensDetails.CachedTokens)

	return int(math.Round((cost -
		totalPromptTokens*quotaPrice +
		promptCacheReadTokens*(quotaPrice-promptCacheReadPrice) -
		completionTokens*completionPrice) /
		(promptCacheCreatePrice - quotaPrice)))
}

func PostAudioConsumeQuota(ctx *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, extra string) {
	normalized := *usage
	if normalized.PromptTokens == 0 {
		normalized.PromptTokens = usage.PromptTokensDetails.TextTokens + usage.PromptTokensDetails.AudioTokens
	}
	if normalized.CompletionTokens == 0 {
		normalized.CompletionTokens = usage.CompletionTokenDetails.TextTokens + usage.CompletionTokenDetails.AudioTokens
	}
	var notes []string
	if extra != "" {
		notes = append(notes, extra)
	}
	PostTextConsumeQuota(ctx, info, &normalized, notes)
}

func PreConsumeTokenQuota(relayInfo *relaycommon.RelayInfo, quota money.USD) error {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	if relayInfo.IsPlayground {
		return nil
	}
	//if relayInfo.TokenUnlimited {
	//	return nil
	//}
	token, err := model.GetTokenByKey(relayInfo.TokenKey, false)
	if err != nil {
		return err
	}
	if !relayInfo.TokenUnlimited && token.RemainQuota < quota {
		return fmt.Errorf("token quota is not enough, token remain quota: %s, need quota: %s", logger.FormatQuota(token.RemainQuota), logger.FormatQuota(quota))
	}
	err = model.DecreaseTokenQuota(relayInfo.TokenId, relayInfo.TokenKey, quota)
	if err != nil {
		return err
	}
	return nil
}

func PostConsumeQuota(relayInfo *relaycommon.RelayInfo, quota money.USD, preConsumedQuota money.USD, sendEmail bool) (err error) {

	return postUsage(relayInfo, quota, preConsumedQuota, sendEmail, nil)
}

func PostFixedUsage(c *gin.Context, info *relaycommon.RelayInfo, amount money.USD, name string) error {
	sample := model.RelayUsage(c, info.UserId, model.RecordConsumeLogParams{ChannelId: info.ChannelId, ModelName: name, Group: info.UsingGroup, Quota: amount, RelayInfo: info})
	return postUsage(info, amount, 0, true, sample)
}

func postUsage(relayInfo *relaycommon.RelayInfo, quota, preConsumedQuota money.USD, sendEmail bool, sample *model.QuotaData) error {
	charge := model.RelayCharge{UserID: relayInfo.UserId, RequestID: relayInfo.RequestId, Charged: preConsumedQuota, Dividend: relayInfo.DividendCharged, Lots: relayInfo.TemporaryDebits}
	if !relayInfo.IsPlayground {
		charge.TokenID = relayInfo.TokenId
	}
	if relayInfo.BillingSource == BillingSourceSubscription {
		if relayInfo.SubscriptionId == 0 {
			return errors.New("subscription id is missing")
		}
		charge.SubscriptionID = relayInfo.SubscriptionId
	}
	if err := charge.ApplyUsage(quota, false, false, sample); err != nil {
		return err
	}
	if charge.SubscriptionID > 0 {
		relayInfo.SubscriptionPostDelta += quota
	} else {
		relayInfo.DividendCharged, relayInfo.TemporaryDebits = charge.Dividend, charge.Lots
	}

	if sendEmail {
		if (quota + preConsumedQuota) != 0 {
			checkAndSendQuotaNotify(relayInfo, quota, preConsumedQuota)
		}
	}

	return nil
}

func checkAndSendQuotaNotify(relayInfo *relaycommon.RelayInfo, quota money.USD, preConsumedQuota money.USD) {

	userSetting := relayInfo.UserSetting
	threshold := common.QuotaRemindThreshold
	if userSetting.QuotaWarningThreshold != 0 {
		threshold = money.Round(decimal.NewFromFloat(userSetting.QuotaWarningThreshold))
	}

	//noMoreQuota := userCache.Quota-(quota+preConsumedQuota) <= 0
	quotaTooLow := false
	consumeQuota := quota + preConsumedQuota
	if relayInfo.UserQuota-consumeQuota < threshold {
		quotaTooLow = true
	}
	if quotaTooLow {
		if !shouldSendQuotaWarning(relayInfo.UserId, userSetting, "wallet") {
			return
		}
		prompt := "您的额度即将用尽"
		topUpLink := fmt.Sprintf("%s/console/topup", system_setting.ServerAddress)

		// 根据通知方式生成不同的内容格式
		var content string
		var values []interface{}

		notifyType := userSetting.NotifyType
		if notifyType == "" {
			notifyType = dto.NotifyTypeEmail
		}

		if notifyType == dto.NotifyTypeBark {
			// Bark推送使用简短文本，不支持HTML
			content = "{{value}}，剩余额度：{{value}}，请及时充值"
			values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota)}
		} else if notifyType == dto.NotifyTypeGotify {
			content = "{{value}}，当前剩余额度为 {{value}}，请及时充值。"
			values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota)}
		} else {
			// 默认内容格式，适用于Email和Webhook（支持HTML）
			content = "{{value}}，当前剩余额度为 {{value}}，为了不影响您的使用，请及时充值。<br/>充值链接：<a href='{{value}}'>{{value}}</a>"
			values = []interface{}{prompt, logger.FormatQuota(relayInfo.UserQuota), topUpLink, topUpLink}
		}

		queueQuotaNotification(relayInfo.UserId, relayInfo.UserEmail, userSetting, dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values))
	}
}

func checkAndSendSubscriptionQuotaNotify(relayInfo *relaycommon.RelayInfo) {

	if relayInfo == nil {
		return
	}
	if relayInfo.SubscriptionId == 0 || relayInfo.SubscriptionAmountTotal <= 0 {
		return
	}

	userSetting := relayInfo.UserSetting
	threshold := common.QuotaRemindThreshold
	if userSetting.QuotaWarningThreshold != 0 {
		threshold = money.Round(decimal.NewFromFloat(userSetting.QuotaWarningThreshold))
	}

	usedAfter := relayInfo.SubscriptionAmountUsedAfterPreConsume + relayInfo.SubscriptionPostDelta
	remaining := relayInfo.SubscriptionAmountTotal - usedAfter
	if remaining >= threshold {
		return
	}

	if !shouldSendQuotaWarning(relayInfo.UserId, userSetting, "subscription") {
		return
	}
	prompt := "您的订阅额度即将用尽"
	topUpLink := fmt.Sprintf("%s/console/topup", system_setting.ServerAddress)

	var content string
	var values []interface{}
	notifyType := userSetting.NotifyType
	if notifyType == "" {
		notifyType = dto.NotifyTypeEmail
	}

	if notifyType == dto.NotifyTypeBark {
		content = "{{value}}，剩余额度：{{value}}，请及时充值"
		values = []interface{}{prompt, logger.FormatQuota(remaining)}
	} else if notifyType == dto.NotifyTypeGotify {
		content = "{{value}}，当前剩余额度为 {{value}}，请及时充值。"
		values = []interface{}{prompt, logger.FormatQuota(remaining)}
	} else {
		content = "{{value}}，当前剩余额度为 {{value}}，为了不影响您的使用，请及时充值。<br/>充值链接：<a href='{{value}}'>{{value}}</a>"
		values = []interface{}{prompt, logger.FormatQuota(remaining), topUpLink, topUpLink}
	}

	queueQuotaNotification(relayInfo.UserId, relayInfo.UserEmail, userSetting, dto.NewNotify(dto.NotifyTypeQuotaExceed, prompt, content, values))
}

func shouldSendQuotaWarning(userId int, userSetting dto.UserSetting, scope string) bool {
	minutes := userSetting.QuotaWarningRepeatMinutes
	if minutes == 0 {
		minutes = constant.NotificationLimitDurationMinute
	}
	if minutes <= 0 {
		return true
	}

	key := fmt.Sprintf("quota_warning_notify:%d:%s", userId, scope)
	cooldown := time.Duration(minutes) * time.Minute
	if common.RedisEnabled {
		if _, err := common.RedisGet(key); err == nil {
			return false
		}
		if err := common.RedisSet(key, "1", cooldown); err != nil {
			common.SysError(fmt.Sprintf("failed to set quota warning notify redis key for user %d: %s", userId, err.Error()))
		}
		return true
	}

	now := time.Now()
	if value, ok := quotaWarningCooldownStore.Load(key); ok {
		if limit, ok := value.(limitCount); ok && now.Sub(limit.Timestamp) < cooldown {
			return false
		}
	}
	quotaWarningCooldownStore.Store(key, limitCount{Count: 1, Timestamp: now})
	return true
}

func queueQuotaNotification(id int, email string, settings dto.UserSetting, data dto.Notify) {
	if (settings.NotifyType == "" || settings.NotifyType == dto.NotifyTypeEmail) && email == "" && settings.NotificationEmail == "" {
		return
	}
	gopool.Go(func() {
		if err := NotifyUser(id, email, settings, data); err != nil {
			common.SysError(fmt.Sprintf("failed to send quota notify to user %d: %s", id, err))
		}
	})
}
