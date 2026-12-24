package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

type ModelRequest struct {
	PreviousResponseID string `json:"previous_response_id"`
	Model              string `json:"model"`
	Group              string `json:"group,omitempty"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		var selectionGroup string
		channelId, ok := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		if modelRequest.PreviousResponseID != "" && strings.HasPrefix(c.Request.URL.Path, "/v1/responses") {
			c.Set("codex_previous_response", modelRequest.PreviousResponseID)
		}
		if err := service.CheckRequestGroupOpeningHours(c); err != nil {
			abortWithOpenAiMessage(c, http.StatusForbidden, err.Error(), types.ErrorCodeGroupNotOpen)
			return
		}
		if shouldSelectChannel {
			group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			switch {
			case common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled):
				// token.Group is only the first configured member, not a decision.
				model.TraceGroup(c, "model_combination", "")
			case strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") && modelRequest.Group != "":
				model.TraceGroup(c, "playground", modelRequest.Group)
			case common.GetContextKeyString(c, constant.ContextKeyTokenGroup) == "":
				model.TraceGroup(c, "user", group)
			default:
				model.TraceGroup(c, "token", group)
			}
		}
		if ok {
			if shouldSelectChannel {
				if _, err := service.PrepareRelaySession(c, modelRequest.Model); err != nil {
					abortWithOpenAiMessage(c, http.StatusServiceUnavailable, err.Error())
					return
				}
			}
			id, err := strconv.Atoi(channelId.(string))
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			channel, err = model.GetChannelById(id, true)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				return
			}
			usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			if ratio_setting.IsGroupCombination(usingGroup) && modelRequest.Model != "" {
				selectedGroup, found := service.ResolveGroupCombinationChannelGroup(usingGroup, modelRequest.Model, channel.Id)
				if !found {
					abortWithOpenAiMessage(c, http.StatusForbidden, fmt.Sprintf("组合分组 %s 的成员分组不包含渠道 #%d", usingGroup, channel.Id))
					return
				}
				model.TraceGroup(c, "combination", usingGroup)
				model.TraceGroup(c, "direct_member", selectedGroup)
				common.SetContextKey(c, constant.ContextKeyGroupCombination, usingGroup)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, selectedGroup)
			} else if common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled) && modelRequest.Model != "" {
				_, enabled, resolveErr := service.ResolveModelGroupCombinationChannelGroup(c, modelRequest.Model, channel.Id)
				if enabled && resolveErr != nil {
					abortWithOpenAiMessage(c, http.StatusForbidden, resolveErr.Error())
					return
				}
				model.TraceGroup(c, "direct_member", common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
			}
			model.ChannelRouteStep{Reason: "specified", Group: common.GetContextKeyString(c, constant.ContextKeyUsingGroup), Channel: id}.Record(c)
		} else {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				matchName := ratio_setting.FormatMatchingModelName(modelRequest.Model) // match gpts & thinking-*
				if _, ok := tokenModelLimit[matchName]; !ok {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
					return
				}
			}

			if shouldSelectChannel {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				manualSessionGroup, sessionErr := service.PrepareRelaySession(c, modelRequest.Model)
				modelCombinationEnabled := false
				if sessionErr != nil {
					abortWithOpenAiMessage(c, http.StatusServiceUnavailable, sessionErr.Error())
					return
				}
				usingGroup = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				if manualSessionGroup {
					model.TraceGroup(c, "manual", usingGroup)
					service.EnsureChannelAffinitySessionKey(c, modelRequest.Model, usingGroup)
				} else {
					// check path is /pg/chat/completions
					if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") {
						playgroundRequest := &dto.PlayGroundRequest{}
						err = common.UnmarshalBodyReusable(c, playgroundRequest)
						if err != nil {
							abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidPlayground, map[string]any{"Error": err.Error()}))
							return
						}
						if playgroundRequest.Group != "" {
							if !service.GroupInUserUsableGroups(usingGroup, playgroundRequest.Group) && playgroundRequest.Group != usingGroup {
								abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
								return
							}
							usingGroup = playgroundRequest.Group
							common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
						}
					}

					if common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled) {
						service.EnsureChannelAffinitySessionKey(c, modelRequest.Model, usingGroup)
						modelCombinationEnabled, err = service.PrepareModelGroupCombination(c, modelRequest.Model)
						if err != nil {
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, err.Error(), types.ErrorCodeModelNotFound)
							return
						}
					}

					if !modelCombinationEnabled {
						if service.IsRuleAutoGroup(usingGroup) {
							service.EnsureChannelAffinitySessionKey(c, modelRequest.Model, usingGroup)
							service.ApplyRuleAutoGroup(c, modelRequest.Model)
						} else {
							service.ApplySessionGroupFailover(c, modelRequest.Model)
							usingGroup = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
							service.EnsureChannelAffinitySessionKey(c, modelRequest.Model, usingGroup)
						}
					}
				}

				selectionGroup = usingGroup
				if channel == nil && ratio_setting.IsLegacyGroupCombination(usingGroup) {
					var enabled bool
					channel, selectGroup, enabled, err = service.ResolveGroupCombinationChannel(usingGroup, modelRequest.Model)
					if enabled && err != nil {
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, err.Error(), types.ErrorCodeModelNotFound)
						return
					}
					if enabled && channel != nil {
						common.SetContextKey(c, constant.ContextKeyGroupCombination, usingGroup)
						model.TraceGroup(c, "legacy", usingGroup)
						model.ChannelRouteStep{Reason: "legacy", Group: usingGroup, Channel: channel.Id}.Record(c)
						// Legacy combinations are exact model-to-channel routes and must not retry elsewhere.
						common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(channel.Id))
					}
				}

				// Fixed groups and combinations resolve affinity together with session binding.
				if channel == nil && !modelCombinationEnabled && (usingGroup == "auto" || service.IsRuleAutoGroup(usingGroup)) {
					if preferredChannelID, found := service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup); found {
						preferred, err := model.CacheGetChannel(preferredChannelID)
						if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled && !service.IsChannelBlockedForRequest(c, preferred) {
							if service.IsRuleAutoGroup(usingGroup) {
								runtime, runtimeOk := service.GetRuleAutoGroupRuntime(c)
								if runtimeOk && runtime.SelectedGroup != "" && model.IsChannelEnabledForGroupModel(runtime.SelectedGroup, modelRequest.Model, preferred.Id) {
									selectGroup = runtime.SelectedGroup
									service.SetAutoGroupAffinityIndex(c, runtime.SelectedGroup, runtime.CurrentIndex)
									channel = preferred
									service.MarkChannelAffinityUsed(c, runtime.SelectedGroup, preferred.Id)
								}
							} else {
								userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
								autoGroups := service.GetUserAutoGroup(userGroup)
								for idx, g := range autoGroups {
									if model.IsChannelEnabledForGroupModel(g, modelRequest.Model, preferred.Id) {
										selectGroup = g
										service.SetAutoGroupAffinityIndex(c, g, idx)
										model.TraceGroup(c, "auto_session", g)
										channel = preferred
										service.MarkChannelAffinityUsed(c, g, preferred.Id)
										break
									}
								}
							}
						}
					}
				}

				if channel == nil {
					channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
						Ctx:        c,
						ModelName:  modelRequest.Model,
						TokenGroup: usingGroup,
						Retry:      common.GetPointer(0),
					})
					if err != nil {
						var closed *ratio_setting.GroupNotOpenError
						if errors.As(err, &closed) {
							abortWithOpenAiMessage(c, http.StatusForbidden, err.Error(), types.ErrorCodeGroupNotOpen)
							return
						}
						showGroup := usingGroup
						if usingGroup == "auto" || service.IsRuleAutoGroup(usingGroup) {
							showGroup = fmt.Sprintf("auto(%s)", selectGroup)
						}
						message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
						// 如果错误，但是渠道不为空，说明是数据库一致性问题
						//if channel != nil {
						//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
						//	message = "数据库一致性已被破坏，请联系管理员"
						//}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
						return
					}
					if channel == nil {
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
						return
					}
				}
			}
		}
		if common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime).IsZero() {
			common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		}
		if err := service.CheckRequestGroupOpeningHours(c); err != nil {
			abortWithOpenAiMessage(c, http.StatusForbidden, err.Error(), types.ErrorCodeGroupNotOpen)
			return
		}
		setupErr := SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		// A credential can expire between selection and admission. Fail over before
		// claiming a session or charging, preserving explicit and locked routes.
		retry := &service.RetryParam{Ctx: c, TokenGroup: selectionGroup, ModelName: modelRequest.Model}
		for setupErr != nil && setupErr.GetErrorCode() == types.ErrorCodeChannelNoAvailableKey && channel != nil && channel.OpenAIAccountID > 0 && selectionGroup != "" && common.GetContextKeyString(c, constant.ContextKeyTokenSpecificChannelId) == "" && !service.ShouldSkipRetryAfterChannelAffinityFailure(c) && c.Request.Context().Err() == nil {
			service.ExcludeOpenAIAccount(c, channel.OpenAIAccountID)
			retry.ExcludeChannel(channel.Id)
			next, _, selectErr := service.CacheGetRandomSatisfiedChannel(retry)
			if selectErr != nil || next == nil || service.OpenAIAccountExcluded(c, next.OpenAIAccountID) {
				break
			}
			channel = next
			setupErr = SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		}
		if setupErr != nil {
			if channel != nil && channel.OpenAIAccountID > 0 && setupErr.GetErrorCode() == types.ErrorCodeChannelNoAvailableKey {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, setupErr.Error(), setupErr.GetErrorCode())
				return
			}
			switch setupErr.GetErrorCode() {
			case types.ErrorCodeGroupNotOpen, types.ErrorCodeClaudeCodeNotAllowed, types.ErrorCodeClientNotAllowed, types.ErrorCodeUserNotAllowed:
				abortWithOpenAiMessage(c, http.StatusForbidden, setupErr.Error(), setupErr.GetErrorCode())
				return
			}
		}
		if !service.PendingGroupRoute(c) {
			if err := service.ClaimRelaySessionRoute(c); err != nil {
				abortWithOpenAiMessage(c, http.StatusServiceUnavailable, err.Error())
				return
			}
			recordRelayGroupUserRequest(c, channel)
		}
		c.Next()
		if channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest && !c.GetBool(skipDistributorPostAffinityContextKey) {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
}

func recordRelayGroupUserRequest(c *gin.Context, channel *model.Channel) {
	if channel == nil {
		return
	}
	group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	if group == "" {
		group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	}
	service.RecordGroupUserRequest(group, time.Now())
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := dto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/suno/") {
		relayMode := relayconstant.Path2RelaySuno(c.Request.Method, c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeSunoFetch ||
			relayMode == relayconstant.RelayModeSunoFetchByID {
			shouldSelectChannel = false
		} else {
			modelName := service.CoverTaskActionToModelName(constant.TaskPlatformSuno, c.Param("action"))
			modelRequest.Model = modelName
		}
		c.Set("platform", string(constant.TaskPlatformSuno))
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.PreviousResponseID = req.PreviousResponseID
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/audio") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") {
		// playground chat completions
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.Group = req.Group
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	if strings.HasPrefix(c.Request.URL.Path, "/v1/responses/compact") && modelRequest.Model != "" {
		modelRequest.Model = ratio_setting.WithCompactModelSuffix(modelRequest.Model)
	}
	return &modelRequest, shouldSelectChannel, nil
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	if err := service.CheckRequestGroupOpeningHours(c); err != nil {
		return types.NewError(err, types.ErrorCodeGroupNotOpen, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusForbidden))
	}
	c.Set("original_model", modelName) // for retry
	if channel == nil {
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	settings := channel.GetOtherSettings()
	if errorCode := service.ChannelAccessDenial(c, settings); errorCode != "" {
		message := "this client is not allowed on this channel"
		if errorCode == types.ErrorCodeUserNotAllowed {
			message = "this user is not allowed on this channel"
		}
		return types.NewError(errors.New(message), errorCode, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusForbidden))
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, channel.OpenAIAccountID)
	channel.SetConcurrencyContext(c)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	channelSettings := channel.GetSetting()
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, settings)
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	// Do not carry provider-specific settings through a channel change.
	organization := ""
	if channel.OpenAIOrganization != nil {
		organization = *channel.OpenAIOrganization
	}
	common.SetContextKey(c, constant.ContextKeyChannelOrganization, organization)
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	key, index, newAPIError := channel.GetNextEnabledKey()
	if newAPIError != nil {
		return newAPIError
	}
	if channel.OpenAIAccountID > 0 {
		var err error
		key, channelSettings.Proxy, err = service.OpenAIChannelKey(c.Request.Context(), channel)
		if err != nil {
			return types.NewError(errors.New("OpenAI account unavailable"), types.ErrorCodeChannelNoAvailableKey)
		}
	}
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channelSettings)
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	c.Set("api_version", "")
	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
