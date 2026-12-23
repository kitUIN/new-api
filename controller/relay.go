package controller

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const maxUpstreamErrorBodyBytes = 4096

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {

	requestId := c.GetString(common.RequestIdKey)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		relayInfo   *relaycommon.RelayInfo
		ws          *websocket.Conn
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIErrorForResponse())
			return
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil {
			if model.RelayInterruptionStatus(c, relayInfo, newAPIError) != "" {
				logger.LogInfo(c, "relay interrupted: "+newAPIError.Error())
			} else {
				logger.LogError(c, "relay error: "+newAPIError.Error())
			}
			if newAPIError.GetErrorCode() != types.ErrorCodeRelayConcurrency {
				newAPIError.SetMessage(common.MessageWithRequestId(newAPIError.Error(), requestId))
			}
			if newAPIError.ResponseMessage != "" {
				newAPIError.ResponseMessage = common.MessageWithRequestId(newAPIError.ResponseMessage, requestId)
			}
			// A started Responses stream cannot switch to a JSON error document.
			if relayInfo != nil && relayInfo.IsStream && c.Writer.Written() &&
				(relayFormat == types.RelayFormatOpenAIResponses || relayFormat == types.RelayFormatOpenAI) &&
				relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatOpenAIResponses {
				errBody := newAPIError.ToOpenAIErrorForResponse()
				if relayFormat == types.RelayFormatOpenAIResponses {
					data, _ := common.Marshal(gin.H{"type": "error", "code": errBody.Code, "message": errBody.Message})
					helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "error"}, string(data))
				} else {
					_ = helper.ObjectData(c, gin.H{"error": errBody})
				}
				return
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, newAPIError.ToOpenAIErrorForResponse())
			case types.RelayFormatClaude:
				c.JSON(newAPIError.StatusCode, gin.H{
					"type":  "error",
					"error": newAPIError.ToClaudeErrorForResponse(),
				})
			default:
				c.JSON(newAPIError.StatusCode, gin.H{
					"error": newAPIError.ToOpenAIErrorForResponse(),
				})
			}
		}
	}()

	decodeStart := time.Now()
	request, err := helper.GetAndValidateRequest(c, relayFormat)
	decodeEnd := time.Now()
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest)
		}
		return
	}

	relayInfo, err = relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}

	needSensitiveCheck := setting.ShouldCheckPromptSensitive()
	defer func() { model.FinishRequestLog(c, relayInfo, newAPIError) }()
	if newAPIError = beginRoutedRelayLog(c, relayInfo); newAPIError != nil {
		return
	}
	if received := relayInfo.RequestBodyReceivedTime; received.After(decodeStart) {
		decodeStart = received
	}
	relayInfo.RecordPreparationDuration("request_decode", decodeEnd.Sub(decodeStart))
	needCountToken := constant.CountToken
	// Avoid building huge CombineText (strings.Join) when token counting and sensitive check are both disabled.
	var meta *types.TokenCountMeta
	stageStart := time.Now()
	if needSensitiveCheck || needCountToken {
		meta = request.GetTokenCountMeta()
	} else {
		meta = fastTokenCountMetaForPricing(request)
	}
	relayInfo.RecordPreparationDuration("token_metadata", time.Since(stageStart))

	if needSensitiveCheck && meta != nil {
		stageStart = time.Now()
		contains, words := service.CheckSensitiveText(meta.CombineText)
		relayInfo.RecordPreparationDuration("sensitive_check", time.Since(stageStart))
		if contains {
			logger.LogWarn(c, fmt.Sprintf("user sensitive words detected: %s", strings.Join(words, ", ")))
			newAPIError = types.NewError(err, types.ErrorCodeSensitiveWordsDetected)
			return
		}
	}

	stageStart = time.Now()
	tokens, err := service.EstimateRequestToken(c, meta, relayInfo)
	relayInfo.RecordPreparationDuration("token_estimate", time.Since(stageStart))
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
		return
	}

	relayInfo.SetEstimatePromptTokens(tokens)

	stageStart = time.Now()
	priceData, err := helper.ModelPriceHelper(c, relayInfo, tokens, meta)
	relayInfo.RecordPreparationDuration("pricing", time.Since(stageStart))
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
		return
	}

	// common.SetContextKey(c, constant.ContextKeyTokenCountMeta, meta)

	if !relayInfo.IsCountTokens {
		stageStart = time.Now()
		newAPIError = service.PreConsumeBilling(c, priceData.QuotaToPreConsume, relayInfo)
		relayInfo.RecordPreparationDuration("preconsume", time.Since(stageStart))
		if newAPIError != nil {
			return
		}
	}

	defer func() {
		// Only return quota if downstream failed and quota was actually pre-consumed
		if newAPIError != nil {
			newAPIError = service.NormalizeViolationFeeError(newAPIError)
			if relayInfo.ChannelMeta != nil && relayInfo.CodexInterruptedUsage != nil {
				service.PostTextConsumeQuota(c, relayInfo, relayInfo.CodexInterruptedUsage, []string{"OpenAI 中断回合，按上游用量结算"})
			} else if relayInfo.Billing != nil {
				relayInfo.Billing.Refund(c)
			}
			service.ChargeViolationFeeIfNeeded(c, relayInfo, newAPIError)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:        c,
		TokenGroup: relayInfo.TokenGroup,
		ModelName:  relayInfo.OriginModelName,
		Retry:      common.GetPointer(0),
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		relayInfo.RetryIndex = retryParam.GetRetry()
		channel, channelErr := getChannel(c, relayInfo, retryParam)
		if channelErr != nil {
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			// Keep the confirmed quota hint when retrying has exhausted the channel pool.
			if channelErr.GetErrorCode() == types.ErrorCodeGetChannelFailed && relayInfo.LastError != nil && relayInfo.LastError.ResponseMessage != "" {
				newAPIError = relayInfo.LastError
			}
			statsErr := channelErr
			if channelErr.GetErrorCode() == types.ErrorCodeGetChannelFailed && relayInfo.LastError != nil {
				statsErr = relayInfo.LastError
			}
			if !model.SkipRelayHealthStats(c, relayInfo, statsErr) &&
				service.RecordRuleAutoGroupResult(c, false, shouldRecordRuleAutoGroupFailure(channelErr, relayInfo), 0, false) {
				retryParam.SetRetry(0)
				retryParam.ResetRetryNextTry()
				continue
			}
			break
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)
		if relayInfo.IsStream {
			relayInfo.StreamStatus = nil
		}

		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}

		if newAPIError == nil {
			relayInfo.LastError = nil
			service.RecordRelayGroupOutcome(c, relayInfo, nil, false)
			service.RecordGroupCombinationSuccess(c)
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		service.SetUpstreamUsageExhaustedMessage(relayInfo.UsingGroup, newAPIError)
		relayInfo.LastError = newAPIError

		if relayInfo.ChannelMeta != nil && relayInfo.CodexInterruptedUsage != nil {
			service.RecordRelayGroupOutcome(c, relayInfo, newAPIError, false)
			return
		}
		shouldRetryNow := shouldRetry(c, newAPIError, common.RetryTimes-retryParam.GetRetry())
		ruleAutoGroupSwitched := false
		groupCombinationSwitched := false
		if !relayInfo.HasSendResponse() && shouldRetry(c, newAPIError, 1) {
			groupCombinationSwitched = service.PrepareGroupCombinationFailover(c, retryParam)
		}
		if !shouldRetryNow {
			ruleAutoGroupSwitched = service.RecordRelayGroupOutcome(c, relayInfo, newAPIError, shouldRecordRuleAutoGroupFailure(newAPIError, relayInfo))
		}
		processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError, relayInfo)

		if !shouldRetryNow && !ruleAutoGroupSwitched && !groupCombinationSwitched {
			break
		}
		if groupCombinationSwitched {
			// Retry state was reset while advancing to the next member group.
		} else if ruleAutoGroupSwitched {
			retryParam.SetRetry(0)
			retryParam.ResetRetryNextTry()
		} else {
			service.PrepareAutoGroupAffinityFailover(c, retryParam)
		}
		retryParam.ExcludeChannel(channel.Id)
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol TODO add other protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	// Each attempt must describe its own payload, including failures before send.
	common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, nil)
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func beginRoutedRelayLog(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	channel, err := service.ReserveGroupRoute(c, info)
	if err != nil {
		return err
	}
	if channel != nil {
		if err := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName); err != nil {
			return err
		}
	}
	if !info.IsCountTokens {
		if err := service.ClaimRelaySessionRoute(c); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
	}
	return service.BeginRelayLog(c, info)
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if err := service.CheckRequestGroupOpeningHours(c); err != nil {
		return nil, types.NewError(err, types.ErrorCodeGroupNotOpen, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusForbidden))
	}
	if info.ChannelMeta == nil {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		return &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}, nil
	}
	if service.IsRuleAutoGroup(info.TokenGroup) {
		service.ApplyRuleAutoGroup(c, info.OriginModelName)
	}
	channel, selectGroup, err := service.CacheGetRandomSatisfiedChannel(retryParam)

	if err != nil {
		var closed *ratio_setting.GroupNotOpenError
		if errors.As(err, &closed) {
			return nil, types.NewError(err, types.ErrorCodeGroupNotOpen, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusForbidden))
		}
		return nil, types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, info.OriginModelName, err.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if channel == nil {
		return nil, types.NewError(fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, info.OriginModelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if err := helper.RefreshPricingForSelectedGroup(c, info, selectGroup); err != nil {
		return nil, types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry())
	}
	if apiErr := model.RebindRelayRoute(c, info, channel); apiErr != nil {
		return nil, apiErr
	}

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		return nil, newAPIError
	}
	return channel, nil
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if openaiErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func shouldRecordRuleAutoGroupFailure(err *types.NewAPIError, info *relaycommon.RelayInfo) bool {
	if err == nil || (info != nil && info.HasSendResponse()) {
		return false
	}
	if types.IsChannelError(err) {
		return true
	}
	if types.IsSkipRetryError(err) {
		return false
	}
	statusCode := err.StatusCode
	return statusCode == http.StatusUnauthorized ||
		statusCode == http.StatusForbidden ||
		statusCode == http.StatusRequestTimeout ||
		statusCode >= http.StatusInternalServerError
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, relayInfo ...*relaycommon.RelayInfo) {
	var info *relaycommon.RelayInfo
	if len(relayInfo) > 0 {
		info = relayInfo[0]
	}
	interrupted := model.RelayInterruptionStatus(c, info, err) != ""
	if interrupted {
		logger.LogInfo(c, fmt.Sprintf("channel #%d interrupted: %s", channelError.ChannelId, err.Error()))
	} else {
		logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, err.Error()))
		if err.ResponseBody != "" {
			logger.LogError(c, fmt.Sprintf("channel error response body: %s", err.ResponseBody))
		}
	}
	recordLog := constant.ErrorLogEnabled && types.IsRecordErrorLog(err)
	if info != nil {
		info.LastError = err
	}
	if !recordLog {
		model.RecordRelayPerfMetric(c, info, model.PerfMetricSample{
			RelayError: err,
			ModelName:  c.GetString("original_model"),
			Group:      c.GetString("group"),
			Success:    false,
		})
	}
	// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
	// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
	status := err.UpstreamStatusCode
	if status == 0 {
		status = err.StatusCode
	}
	if info != nil && info.ChannelMeta != nil && info.OpenAIAccountID > 0 && (status == 401 || status == 403 || status == 429) {
		service.ExcludeOpenAIAccount(c, info.OpenAIAccountID)
		service.RecordCodexFailure(info, status, string(err.GetErrorCode()), err.ResponseBody)
	} else if !interrupted && service.ShouldDisableChannel(err) && channelError.AutoBan {
		gopool.Go(func() {
			service.DisableChannel(channelError, err.ErrorWithStatusCode())
		})
	}

	if recordLog {
		// 保存错误日志到mysql中
		userId := c.GetInt("id")
		tokenName := c.GetString("token_name")
		modelName := c.GetString("original_model")
		tokenId := c.GetInt("token_id")
		userGroup := c.GetString("group")
		channelId := c.GetInt("channel_id")
		other := make(map[string]interface{})
		if c.Request != nil && c.Request.URL != nil {
			other["request_path"] = c.Request.URL.Path
		}
		other["error_type"] = err.GetErrorType()
		other["error_code"] = err.GetErrorCode()
		other["status_code"] = err.StatusCode
		other["channel_id"] = channelId
		other["channel_name"] = c.GetString("channel_name")
		other["channel_type"] = c.GetInt("channel_type")
		if info != nil {
			service.AppendRelayTransportInfo(info, other)
			service.AppendRelayTimingInfo(c, info, other)
		}
		adminInfo := make(map[string]interface{})
		adminInfo["use_channel"] = c.GetStringSlice("use_channel")
		isMultiKey := common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey)
		if isMultiKey {
			adminInfo["is_multi_key"] = true
			adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
		}
		service.AppendChannelAffinitySessionKeyAdminInfo(c, adminInfo)
		service.AppendChannelAffinityAdminInfo(c, adminInfo)
		service.AppendSessionGroupFailoverAdminInfo(c, adminInfo)
		service.AppendRuleAutoGroupAdminInfo(c, adminInfo)
		if err.ResponseBody != "" {
			adminInfo["upstream_error_body"] = truncateLogField(err.ResponseBody, maxUpstreamErrorBodyBytes)
		}
		other["admin_info"] = adminInfo
		startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
		if startTime.IsZero() {
			startTime = time.Now()
		}
		useTimeSeconds := int(time.Since(startTime).Seconds())
		model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other, relayInfo...)
	}

}

func truncateLogField(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}

	const suffix = "..."
	if maxBytes <= len(suffix) {
		return suffix[:maxBytes]
	}

	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + suffix
}

func RelayMidjourney(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": types.LimitErrorMessageForResponse(fmt.Sprintf("failed to generate relay info: %s", err.Error())),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *dto.MidjourneyResponse
	mjCompleted := false
	statusCode := http.StatusBadRequest
	defer func() {
		var apiErr *types.NewAPIError
		if mjErr != nil {
			apiErr = types.NewErrorWithStatusCode(errors.New(mjErr.Description), types.ErrorCodeBadResponse, statusCode)
		} else if mjCompleted {
			model.DiscardRequestLog(c, relayInfo)
		}
		model.FinishRequestLog(c, relayInfo, apiErr)
	}()
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	default:
		if apiErr := beginRoutedRelayLog(c, relayInfo); apiErr != nil {
			statusCode = apiErr.StatusCode
			mjErr = &dto.MidjourneyResponse{Description: apiErr.Error(), Code: 4}
		} else if relayInfo.RelayMode == relayconstant.RelayModeSwapFace {
			mjErr = relay.RelaySwapFace(c, relayInfo)
		} else {
			mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
		}
	}
	//err = relayMidjourneySubmit(c, relayMode)
	mjCompleted = true
	log.Println(mjErr)
	if mjErr != nil {
		if mjErr.Code == 30 {
			mjErr.Result = "当前分组负载已饱和，请稍后再试，或升级账户以提升服务质量。"
			statusCode = http.StatusTooManyRequests
		}
		c.JSON(statusCode, gin.H{
			"description": types.LimitErrorMessageForResponse(fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", channelId, statusCode, fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)))
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: types.LimitErrorMessageForResponse("API not implemented"),
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := types.OpenAIError{
		Message: types.LimitErrorMessageForResponse(fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path)),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskError(c, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskError(c, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}

	var result *relay.TaskSubmitResult
	var taskErr *dto.TaskError
	defer func() {
		var apiErr *types.NewAPIError
		if taskErr != nil {
			apiErr = taskErrorForLog(taskErr)
			if taskErr.Code == "get_channel_failed" && relayInfo.LastError != nil && model.SkipRelayHealthStats(c, relayInfo, relayInfo.LastError) {
				apiErr = relayInfo.LastError
			}
		}
		model.FinishRequestLog(c, relayInfo, apiErr)
	}()
	defer func() {
		if taskErr != nil && relayInfo.Billing != nil {
			relayInfo.Billing.Refund(c)
		}
	}()

	if apiErr := beginRoutedRelayLog(c, relayInfo); apiErr != nil {
		taskErr = service.TaskErrorWrapperLocal(apiErr, string(types.ErrorCodeRelayConcurrency), apiErr.StatusCode)
		respondTaskError(c, taskErr)
		return
	}
	retryParam := &service.RetryParam{
		Ctx:        c,
		TokenGroup: relayInfo.TokenGroup,
		ModelName:  relayInfo.OriginModelName,
		Retry:      common.GetPointer(0),
	}

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		var channel *model.Channel

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			channel = lockedCh
			if retryParam.GetRetry() > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channelErr != nil {
				if channelErr.GetErrorCode() == types.ErrorCodeRelayConcurrency {
					taskErr = service.TaskErrorWrapperLocal(channelErr, string(types.ErrorCodeRelayConcurrency), channelErr.StatusCode)
					break
				}
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", http.StatusInternalServerError)
				statsErr := channelErr
				if channelErr.GetErrorCode() == types.ErrorCodeGetChannelFailed && relayInfo.LastError != nil {
					statsErr = relayInfo.LastError
				}
				if !model.SkipRelayHealthStats(c, relayInfo, statsErr) && service.RecordRuleAutoGroupResult(c, false, true, 0, false) {
					retryParam.SetRetry(0)
					retryParam.ResetRetryNextTry()
					continue
				}
				break
			}
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		result, taskErr = relay.RelayTaskSubmit(c, relayInfo)
		if taskErr == nil {
			service.RecordRelayGroupOutcome(c, relayInfo, nil, false)
			break
		}

		shouldRetryNow := shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry())
		ruleAutoGroupSwitched := false
		relayInfo.LastError = taskErrorForLog(taskErr)
		if !shouldRetryNow {
			ruleAutoGroupSwitched = service.RecordRelayGroupOutcome(c, relayInfo, relayInfo.LastError, shouldRecordRuleAutoGroupTaskFailure(taskErr))
		}
		if !taskErr.LocalError {
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				relayInfo.LastError, relayInfo)
		}

		if !shouldRetryNow && !ruleAutoGroupSwitched {
			break
		}
		if ruleAutoGroupSwitched {
			retryParam.SetRetry(0)
			retryParam.ResetRetryNextTry()
		} else {
			service.PrepareAutoGroupAffinityFailover(c, retryParam)
		}
		retryParam.ExcludeChannel(channel.Id)
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	// ── 成功：结算 + 日志 + 插入任务 ──
	if taskErr == nil {
		if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
			common.SysError("settle task billing error: " + settleErr.Error())
		}
		service.LogTaskConsumption(c, relayInfo)

		task := model.InitTask(result.Platform, relayInfo)
		task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
		task.PrivateData.DividendCharged = relayInfo.DividendCharged
		task.PrivateData.TemporaryDebits = relayInfo.TemporaryDebits
		task.PrivateData.BillingSource = relayInfo.BillingSource
		task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
		task.PrivateData.TokenId = relayInfo.TokenId
		task.PrivateData.BillingContext = &model.TaskBillingContext{
			TrafficFeeQuota:        relayInfo.TrafficFeeQuota(),
			OriginalGroupRatio:     relayInfo.PriceData.GroupRatioInfo.OriginalGroupRatio,
			SubscriptionModelRatio: relayInfo.PriceData.GroupRatioInfo.SubscriptionModelRatio,
			TimedRatio:             relayInfo.PriceData.GroupRatioInfo.TimedRatio,
			ModelPrice:             relayInfo.PriceData.ModelPrice,
			GroupRatio:             relayInfo.PriceData.GroupRatioInfo.GroupRatio,
			ModelRatio:             relayInfo.PriceData.ModelRatio,
			OtherRatios:            relayInfo.PriceData.OtherRatios,
			OriginModelName:        relayInfo.OriginModelName,
			PerCallBilling:         common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		}
		task.Quota = result.Quota
		task.Data = result.TaskData
		task.Action = relayInfo.Action
		if insertErr := task.Insert(); insertErr != nil {
			common.SysError("insert task error: " + insertErr.Error())
		}
	}

	if taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *dto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests && taskErr.Code != string(types.ErrorCodeRelayConcurrency) {
		taskErr.Message = "当前分组上游负载已饱和，请稍后再试"
	}
	taskErr.Message = types.LimitErrorMessageForResponse(taskErr.Message)
	c.JSON(taskErr.StatusCode, taskErr)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *dto.TaskError, retryTimes int) bool {
	if taskErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.LocalError {
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}

func taskErrorForLog(taskErr *dto.TaskError) *types.NewAPIError {
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	return types.NewOpenAIError(err, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)
}

func shouldRecordRuleAutoGroupTaskFailure(taskErr *dto.TaskError) bool {
	if taskErr == nil || taskErr.LocalError {
		return false
	}
	return taskErr.StatusCode == http.StatusUnauthorized ||
		taskErr.StatusCode == http.StatusForbidden ||
		taskErr.StatusCode == http.StatusRequestTimeout ||
		taskErr.StatusCode >= http.StatusInternalServerError
}
