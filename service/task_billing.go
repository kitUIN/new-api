package service

import (
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 提交记录和资金调整已在主库提交。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo) {
	tokenName := c.GetString("token_name")
	logContent := fmt.Sprintf("操作 %s", info.Action)
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = fmt.Sprintf("%s，按次计费", logContent)
	} else {
		if len(info.PriceData.OtherRatios) > 0 {
			var contents []string
			for key, ra := range info.PriceData.OtherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
			if len(contents) > 0 {
				logContent = fmt.Sprintf("%s, 计算参数：%s", logContent, strings.Join(contents, ", "))
			}
		}
	}
	other := make(map[string]interface{})
	other["is_task"] = true
	if info.TrafficFee != nil {
		other["traffic_fee"] = info.TrafficFee
	}
	other["request_path"] = c.Request.URL.Path
	appendBillingInfo(info, other)
	other["group_ratio"] = info.PriceData.GroupRatioInfo.GroupRatio
	appendGroupPricingSnapshot(other, info.PriceData.GroupRatioInfo)
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
	}
	if info.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = info.UpstreamModelName
	}
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		RelayInfo:     info,
		DividendQuota: info.DividendCharged,
		ChannelId:     info.ChannelId,
		ModelName:     info.OriginModelName,
		TokenName:     tokenName,
		Quota:         info.PriceData.Quota,
		Content:       logContent,
		TokenId:       info.TokenId,
		Group:         info.UsingGroup,
		Other:         other,
	})
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, info.PriceData.Quota)
	model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) map[string]interface{} {
	other := make(map[string]interface{})
	if bc := task.PrivateData.BillingContext; bc != nil {
		other["currency"] = "USD"
		if bc.TokenPrices != nil {
			other["token_prices"] = bc.TokenPrices
		} else {
			other["model_price"] = bc.ModelPrice
		}
		other["group_ratio"] = bc.GroupRatio
		appendGroupPricingSnapshot(other, types.GroupRatioInfo{
			OriginalGroupRatio:     bc.OriginalGroupRatio,
			SubscriptionModelRatio: bc.SubscriptionModelRatio,
			TimedRatio:             bc.TimedRatio,
		})
		if len(bc.OtherRatios) > 0 {
			for k, v := range bc.OtherRatios {
				other[k] = v
			}
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = props.UpstreamModelName
	}
	return other
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

func taskTokenCost(task *model.Task, totalTokens int) (money.USD, string) {
	if totalTokens <= 0 {
		return 0, ""
	}

	modelName := taskModelName(task)

	// Use submission-time prices for queued tasks; older records may lack a snapshot.
	bc := task.PrivateData.BillingContext
	var inputUSD, finalGroupRatio float64
	if bc != nil {
		if bc.PerCallBilling {
			return 0, ""
		}
		if bc.TokenPrices != nil {
			inputUSD = bc.TokenPrices.Input
		}
		finalGroupRatio = bc.GroupRatio
	} else {
		group := task.Group
		if group == "" {
			user, err := model.GetUserById(task.UserId, false)
			if err != nil || user.Group == "" {
				return 0, ""
			}
			group = user.Group
		}
		finalGroupRatio = ratio_setting.ResolveGroupRatioAt(group, group, time.Now()).GroupRatio
	}
	if bc == nil || bc.TokenPrices == nil {
		prices, ok := ratio_setting.GetTokenPrices(modelName)
		if !ok {
			return 0, ""
		}
		inputUSD = prices.Input
	}
	// Legacy tasks were submitted with an unadjusted group and a scaled model price.
	if bc != nil && bc.OriginalGroupRatio == nil && bc.SubscriptionModelRatio != nil {
		inputUSD *= *bc.SubscriptionModelRatio
	}

	// 计算 OtherRatios 乘积（视频折扣、时长等）
	otherMultiplier := decimal.NewFromInt(1)
	if bc != nil {
		for _, r := range bc.OtherRatios {
			if r != 1.0 && r > 0 {
				otherMultiplier = otherMultiplier.Mul(decimal.NewFromFloat(r))
			}
		}
	}

	// 计算实际应扣费额度: totalTokens * inputUSD * groupRatio * otherMultiplier
	actualQuota := money.Round(decimal.NewFromInt(int64(totalTokens)).Shift(-6).
		Mul(decimal.NewFromFloat(inputUSD)).Mul(decimal.NewFromFloat(finalGroupRatio)).
		Mul(otherMultiplier))

	reason := fmt.Sprintf("token重算：tokens=%d, inputUSD=%.2f, groupRatio=%g, otherMultiplier=%.4f", totalTokens, inputUSD, finalGroupRatio, otherMultiplier.InexactFloat64())
	return actualQuota, reason
}
