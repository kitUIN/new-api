package model

import (
	"errors"
	"github.com/QuantumNous/new-api/pkg/money"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Option struct {
	Key   string `json:"key" gorm:"primaryKey"`
	Value string `json:"value"`
}

var optionUpdateMutex sync.Mutex

func AllOption() ([]*Option, error) {
	var options []*Option
	var err error
	// The session signing key is internal and must not enter the settings map.
	err = DB.Not(&Option{Key: sessionSecretOptionKey}).Find(&options).Error
	return options, err
}

func InitOptionMap() {
	ratio_setting.InitRatioSettings()
	common.OptionMapRWMutex.Lock()
	common.OptionMap = make(map[string]string)
	common.OptionMap["RequestClientRules"] = common.DefaultRequestClientRules
	common.OptionMap[ccProfilesKey] = emptyCCProfiles
	common.OptionMap[ccBindingsKey] = "{}"
	defaultHelper, _ := common.Marshal(HelperSettings{Settings: codexhelper.Defaults("")})
	common.OptionMap[codexhelper.OptionKey] = string(defaultHelper)

	// 添加原有的系统配置
	common.OptionMap["FileUploadPermission"] = strconv.Itoa(common.FileUploadPermission)
	common.OptionMap["FileDownloadPermission"] = strconv.Itoa(common.FileDownloadPermission)
	common.OptionMap["ImageUploadPermission"] = strconv.Itoa(common.ImageUploadPermission)
	common.OptionMap["ImageDownloadPermission"] = strconv.Itoa(common.ImageDownloadPermission)
	common.OptionMap["PasswordLoginEnabled"] = strconv.FormatBool(common.PasswordLoginEnabled)
	common.OptionMap["PasswordRegisterEnabled"] = strconv.FormatBool(common.PasswordRegisterEnabled)
	common.OptionMap["EmailVerificationEnabled"] = strconv.FormatBool(common.EmailVerificationEnabled)
	common.OptionMap["GitHubOAuthEnabled"] = strconv.FormatBool(common.GitHubOAuthEnabled)
	common.OptionMap["LinuxDOOAuthEnabled"] = strconv.FormatBool(common.LinuxDOOAuthEnabled)
	common.OptionMap["TelegramOAuthEnabled"] = strconv.FormatBool(common.TelegramOAuthEnabled)
	common.OptionMap["WeChatAuthEnabled"] = strconv.FormatBool(common.WeChatAuthEnabled)
	common.OptionMap["QQAuthEnabled"] = strconv.FormatBool(common.QQAuthEnabled)
	common.OptionMap["TurnstileCheckEnabled"] = strconv.FormatBool(common.TurnstileCheckEnabled)
	common.OptionMap["RegisterEnabled"] = strconv.FormatBool(common.RegisterEnabled)
	common.OptionMap["AutomaticDisableChannelEnabled"] = strconv.FormatBool(common.AutomaticDisableChannelEnabled)
	common.OptionMap["AutomaticEnableChannelEnabled"] = strconv.FormatBool(common.AutomaticEnableChannelEnabled)
	common.OptionMap["LogConsumeEnabled"] = strconv.FormatBool(common.LogConsumeEnabled)
	common.OptionMap["LogRequestDetailMode"] = strconv.Itoa(int(common.LogRequestDetailMode.Load()))
	common.OptionMap["DisplayInCurrencyEnabled"] = strconv.FormatBool(common.DisplayInCurrencyEnabled)
	common.OptionMap["DisplayTokenStatEnabled"] = strconv.FormatBool(common.DisplayTokenStatEnabled)
	common.OptionMap["DrawingEnabled"] = strconv.FormatBool(common.DrawingEnabled)
	common.OptionMap["TaskEnabled"] = strconv.FormatBool(common.TaskEnabled)
	common.OptionMap["DataExportEnabled"] = strconv.FormatBool(common.DataExportEnabled)
	common.OptionMap["ChannelDisableThreshold"] = strconv.FormatFloat(common.ChannelDisableThreshold, 'f', -1, 64)
	common.OptionMap["EmailDomainRestrictionEnabled"] = strconv.FormatBool(common.EmailDomainRestrictionEnabled)
	common.OptionMap["EmailAliasRestrictionEnabled"] = strconv.FormatBool(common.EmailAliasRestrictionEnabled)
	common.OptionMap["EmailDomainWhitelist"] = strings.Join(common.EmailDomainWhitelist, ",")
	common.OptionMap["SMTPServer"] = ""
	common.OptionMap["SMTPFrom"] = ""
	common.OptionMap["SMTPPort"] = strconv.Itoa(common.SMTPPort)
	common.OptionMap["SMTPAccount"] = ""
	common.OptionMap["SMTPToken"] = ""
	common.OptionMap["SMTPSSLEnabled"] = strconv.FormatBool(common.SMTPSSLEnabled)
	common.OptionMap["SMTPForceAuthLogin"] = strconv.FormatBool(common.SMTPForceAuthLogin)
	common.OptionMap["Notice"] = ""
	common.OptionMap["About"] = ""
	common.OptionMap["HomePageContent"] = ""
	common.OptionMap["Footer"] = common.Footer
	common.OptionMap["SystemName"] = common.SystemName
	common.OptionMap["Logo"] = common.Logo
	common.OptionMap["ServerAddress"] = ""
	common.OptionMap["WorkerUrl"] = system_setting.WorkerUrl
	common.OptionMap["WorkerValidKey"] = system_setting.WorkerValidKey
	common.OptionMap["WorkerAllowHttpImageRequestEnabled"] = strconv.FormatBool(system_setting.WorkerAllowHttpImageRequestEnabled)
	common.OptionMap["PayAddress"] = ""
	common.OptionMap["CustomCallbackAddress"] = ""
	common.OptionMap["EpayId"] = ""
	common.OptionMap["EpayKey"] = ""
	common.OptionMap["XznPayEnabled"] = strconv.FormatBool(setting.XznPayEnabled)
	common.OptionMap["XznPayGatewayURL"] = setting.XznPayGatewayURL
	common.OptionMap["XznPayCallbackAddress"] = setting.XznPayCallbackAddress
	common.OptionMap["XznPayPID"] = setting.XznPayPID
	common.OptionMap["XznPaySignType"] = setting.XznPaySignType
	common.OptionMap["XznPayMD5Key"] = setting.XznPayMD5Key
	common.OptionMap["XznPayPrivateKey"] = setting.XznPayPrivateKey
	common.OptionMap["XznPayPublicKey"] = setting.XznPayPublicKey
	common.OptionMap["XznPayMinTopUp"] = strconv.Itoa(setting.XznPayMinTopUp)
	common.OptionMap["XznPayMethods"] = setting.XznPayMethods2JsonString()
	common.OptionMap["Price"] = strconv.FormatFloat(operation_setting.Price, 'f', -1, 64)
	common.OptionMap["USDExchangeRate"] = strconv.FormatFloat(operation_setting.USDExchangeRate, 'f', -1, 64)
	common.OptionMap["MinTopUp"] = strconv.Itoa(operation_setting.MinTopUp)
	common.OptionMap["StripeMinTopUp"] = strconv.Itoa(setting.StripeMinTopUp)
	common.OptionMap["StripeApiSecret"] = setting.StripeApiSecret
	common.OptionMap["StripeWebhookSecret"] = setting.StripeWebhookSecret
	common.OptionMap["StripePriceId"] = setting.StripePriceId
	common.OptionMap["StripeUnitPrice"] = strconv.FormatFloat(setting.StripeUnitPrice, 'f', -1, 64)
	common.OptionMap["StripePromotionCodesEnabled"] = strconv.FormatBool(setting.StripePromotionCodesEnabled)
	common.OptionMap["CreemApiKey"] = setting.CreemApiKey
	common.OptionMap["CreemProducts"] = setting.CreemProducts
	common.OptionMap["CreemTestMode"] = strconv.FormatBool(setting.CreemTestMode)
	common.OptionMap["CreemWebhookSecret"] = setting.CreemWebhookSecret
	common.OptionMap["WaffoEnabled"] = strconv.FormatBool(setting.WaffoEnabled)
	common.OptionMap["WaffoApiKey"] = setting.WaffoApiKey
	common.OptionMap["WaffoPrivateKey"] = setting.WaffoPrivateKey
	common.OptionMap["WaffoPublicCert"] = setting.WaffoPublicCert
	common.OptionMap["WaffoSandboxPublicCert"] = setting.WaffoSandboxPublicCert
	common.OptionMap["WaffoSandboxApiKey"] = setting.WaffoSandboxApiKey
	common.OptionMap["WaffoSandboxPrivateKey"] = setting.WaffoSandboxPrivateKey
	common.OptionMap["WaffoSandbox"] = strconv.FormatBool(setting.WaffoSandbox)
	common.OptionMap["WaffoMerchantId"] = setting.WaffoMerchantId
	common.OptionMap["WaffoNotifyUrl"] = setting.WaffoNotifyUrl
	common.OptionMap["WaffoReturnUrl"] = setting.WaffoReturnUrl
	common.OptionMap["WaffoSubscriptionReturnUrl"] = setting.WaffoSubscriptionReturnUrl
	common.OptionMap["WaffoCurrency"] = setting.WaffoCurrency
	common.OptionMap["WaffoUnitPrice"] = strconv.FormatFloat(setting.WaffoUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoMinTopUp"] = strconv.Itoa(setting.WaffoMinTopUp)
	common.OptionMap["WaffoPayMethods"] = setting.WaffoPayMethods2JsonString()
	common.OptionMap["WaffoPancakeEnabled"] = strconv.FormatBool(setting.WaffoPancakeEnabled)
	common.OptionMap["WaffoPancakeSandbox"] = strconv.FormatBool(setting.WaffoPancakeSandbox)
	common.OptionMap["WaffoPancakeMerchantID"] = setting.WaffoPancakeMerchantID
	common.OptionMap["WaffoPancakePrivateKey"] = setting.WaffoPancakePrivateKey
	common.OptionMap["WaffoPancakeWebhookPublicKey"] = setting.WaffoPancakeWebhookPublicKey
	common.OptionMap["WaffoPancakeWebhookTestKey"] = setting.WaffoPancakeWebhookTestKey
	common.OptionMap["WaffoPancakeStoreID"] = setting.WaffoPancakeStoreID
	common.OptionMap["WaffoPancakeProductID"] = setting.WaffoPancakeProductID
	common.OptionMap["WaffoPancakeReturnURL"] = setting.WaffoPancakeReturnURL
	common.OptionMap["WaffoPancakeCurrency"] = setting.WaffoPancakeCurrency
	common.OptionMap["WaffoPancakeUnitPrice"] = strconv.FormatFloat(setting.WaffoPancakeUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoPancakeMinTopUp"] = strconv.Itoa(setting.WaffoPancakeMinTopUp)
	common.OptionMap["TopupGroupRatio"] = common.TopupGroupRatio2JSONString()
	common.OptionMap["Chats"] = setting.Chats2JsonString()
	common.OptionMap["AutoGroups"] = setting.AutoGroups2JsonString()
	common.OptionMap["AutoGroupOrderType"] = setting.GetAutoGroupOrderType()
	common.OptionMap["DefaultUseAutoGroup"] = strconv.FormatBool(setting.DefaultUseAutoGroup)
	common.OptionMap["GroupOverflowAtCapacityEnabled"] = strconv.FormatBool(setting.GroupOverflowAtCapacityEnabled.Load())
	common.OptionMap["SessionRerouteOnTokenGroupChangeEnabled"] = strconv.FormatBool(setting.SessionRerouteOnTokenGroupChangeEnabled.Load())
	common.OptionMap["RuleAutoGroupsEnabled"] = strconv.FormatBool(setting.RuleAutoGroupsEnabled())
	common.OptionMap["PayMethods"] = operation_setting.PayMethods2JsonString()
	common.OptionMap["GitHubClientId"] = ""
	common.OptionMap["GitHubClientSecret"] = ""
	common.OptionMap["GitHubUpdateRepository"] = "Calcium-Ion/new-api"
	common.OptionMap["TelegramBotToken"] = ""
	common.OptionMap["TelegramBotName"] = ""
	common.OptionMap["WeChatServerAddress"] = ""
	common.OptionMap["WeChatServerToken"] = ""
	common.OptionMap["WeChatAccountQRCodeImageURL"] = ""
	common.OptionMap["QQCallbackAddress"] = ""
	common.OptionMap["QQCallbackAccessToken"] = ""
	common.OptionMap["QQNumber"] = ""
	common.OptionMap["QQAdminNumber"] = ""
	common.OptionMap["QQNotificationGroup"] = common.QQNotificationGroup
	common.OptionMap["QQFriendLink"] = common.QQFriendLink
	common.OptionMap["TurnstileSiteKey"] = ""
	common.OptionMap["TurnstileSecretKey"] = ""
	common.OptionMap["QuotaForNewUser"] = common.QuotaForNewUser.String()
	common.OptionMap["QuotaForInviter"] = common.QuotaForInviter.String()
	common.OptionMap["QuotaForInvitee"] = common.QuotaForInvitee.String()
	common.OptionMap["QuotaRemindThreshold"] = common.QuotaRemindThreshold.String()
	common.OptionMap["PreConsumedQuota"] = strconv.Itoa(common.PreConsumedQuota)
	common.OptionMap["ModelRequestRateLimitCount"] = strconv.Itoa(setting.ModelRequestRateLimitCount)
	common.OptionMap["ModelRequestRateLimitDurationMinutes"] = strconv.Itoa(setting.ModelRequestRateLimitDurationMinutes)
	common.OptionMap["ModelRequestRateLimitSuccessCount"] = strconv.Itoa(setting.ModelRequestRateLimitSuccessCount)
	common.OptionMap["ModelRequestRateLimitGroup"] = setting.ModelRequestRateLimitGroup2JSONString()
	common.OptionMap["RelayConcurrency"] = setting.RelayConcurrencyJSON()
	common.OptionMap[ratio_setting.TokenPricesKey] = ratio_setting.DefaultTokenPricesJSON
	common.OptionMap["ModelPrice"] = ratio_setting.ModelPrice2JSONString()
	common.OptionMap["GroupRatio"] = ratio_setting.GroupRatio2JSONString()
	common.OptionMap["GroupGroupRatio"] = ratio_setting.GroupGroupRatio2JSONString()
	common.OptionMap["UserUsableGroups"] = setting.UserUsableGroups2JSONString()
	common.OptionMap["GroupTypes"] = ratio_setting.GroupTypes2JSONString()
	common.OptionMap["TopUpLink"] = common.TopUpLink
	//common.OptionMap["ChatLink"] = common.ChatLink
	//common.OptionMap["ChatLink2"] = common.ChatLink2
	common.OptionMap["RetryTimes"] = strconv.Itoa(common.RetryTimes)
	common.OptionMap["DataExportInterval"] = strconv.Itoa(common.DataExportInterval)
	common.OptionMap["DataExportDefaultTime"] = common.DataExportDefaultTime
	common.OptionMap["DefaultCollapseSidebar"] = strconv.FormatBool(common.DefaultCollapseSidebar)
	common.OptionMap["MjNotifyEnabled"] = strconv.FormatBool(setting.MjNotifyEnabled)
	common.OptionMap["MjAccountFilterEnabled"] = strconv.FormatBool(setting.MjAccountFilterEnabled)
	common.OptionMap["MjModeClearEnabled"] = strconv.FormatBool(setting.MjModeClearEnabled)
	common.OptionMap["MjForwardUrlEnabled"] = strconv.FormatBool(setting.MjForwardUrlEnabled)
	common.OptionMap["MjActionCheckSuccessEnabled"] = strconv.FormatBool(setting.MjActionCheckSuccessEnabled)
	common.OptionMap["CheckSensitiveEnabled"] = strconv.FormatBool(setting.CheckSensitiveEnabled)
	common.OptionMap["DemoSiteEnabled"] = strconv.FormatBool(operation_setting.DemoSiteEnabled)
	common.OptionMap["SelfUseModeEnabled"] = strconv.FormatBool(operation_setting.SelfUseModeEnabled)
	common.OptionMap["ModelRequestRateLimitEnabled"] = strconv.FormatBool(setting.ModelRequestRateLimitEnabled)
	common.OptionMap["CheckSensitiveOnPromptEnabled"] = strconv.FormatBool(setting.CheckSensitiveOnPromptEnabled)
	common.OptionMap["StopOnSensitiveEnabled"] = strconv.FormatBool(setting.StopOnSensitiveEnabled)
	common.OptionMap["SensitiveWords"] = setting.SensitiveWordsToString()
	common.OptionMap["StreamCacheQueueLength"] = strconv.Itoa(setting.StreamCacheQueueLength)
	common.OptionMap["AutomaticDisableKeywords"] = operation_setting.AutomaticDisableKeywordsToString()
	common.OptionMap["AutomaticDisableStatusCodes"] = operation_setting.AutomaticDisableStatusCodesToString()
	common.OptionMap["AutomaticRetryStatusCodes"] = operation_setting.AutomaticRetryStatusCodesToString()
	common.OptionMap["ExposeRatioEnabled"] = strconv.FormatBool(ratio_setting.IsExposeRatioEnabled())

	// 自动添加所有注册的模型配置
	modelConfigs := config.GlobalConfig.ExportAllConfigs()
	for k, v := range modelConfigs {
		common.OptionMap[k] = v
	}

	common.OptionMapRWMutex.Unlock()
	if err := loadOptionsFromDatabase(); err != nil {
		panic(err)
	}
}

func loadOptionsFromDatabase() error {
	// A reload that read the old schedule must finish before a newer save is applied.
	optionUpdateMutex.Lock()
	defer optionUpdateMutex.Unlock()
	options, err := AllOption()
	if err != nil {
		return err
	}
	var requestDetailMode, legacyRequestDetailEnabled *Option
	var prices []Option
	var ccOptions []Option
	for _, option := range options {
		if ratio_setting.IsLegacyPriceOption(option.Key) {
			continue
		}
		switch option.Key {
		case ccProfilesKey, ccBindingsKey:
			ccOptions = append(ccOptions, *option)
			continue
		case ratio_setting.TokenPricesKey, "ModelPrice":
			prices = append(prices, *option)
			continue
		case "LogRequestDetailMode":
			requestDetailMode = option
			continue
		case "LogRequestDetailEnabled":
			legacyRequestDetailEnabled = option
			continue
		}
		err := updateOptionMap(option.Key, option.Value)
		if err != nil {
			common.SysLog("failed to update option map: " + err.Error())
		}
	}
	// A saved mode always wins, regardless of database row order. Existing
	// installations with only the boolean retain their previous behavior.
	if requestDetailMode == nil {
		requestDetailMode = legacyRequestDetailEnabled
	}
	if requestDetailMode != nil {
		if err := updateOptionMap(requestDetailMode.Key, requestDetailMode.Value); err != nil {
			common.SysLog("failed to update request detail log mode: " + err.Error())
		}
	}
	return errors.Join(applyCCSwitchOptions(ccOptions, false), applyPriceOptions(prices, false))
}

func SyncOptions() {
	if err := loadOptionsFromDatabase(); err != nil {
		common.SysError("reload options: " + err.Error())
	}
}

func UpdateOption(key string, value string) error {
	if strings.EqualFold(strings.TrimSpace(key), codexhelper.OptionKey) {
		return saveHelper(value)
	}
	optionUpdateMutex.Lock()
	defer optionUpdateMutex.Unlock()
	if strings.EqualFold(strings.TrimSpace(key), "RequestClientRules") {
		key = "RequestClientRules"
	}
	for _, optionKey := range []string{ccProfilesKey, ccBindingsKey} {
		if strings.EqualFold(strings.TrimSpace(key), optionKey) {
			return applyCCSwitchOptions([]Option{{Key: optionKey, Value: value}}, true)
		}
	}
	if key == "RequestClientRules" {
		if err := common.CheckRequestClientRules(value); err != nil {
			return err
		}
		option := Option{Key: key, Value: value}
		if err := DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&option).Error; err != nil {
			return err
		}
		return updateOptionMap(key, value)
	}
	if key == "LogRequestDetailMode" || key == "LogRequestDetailEnabled" {
		mode, err := parseRequestDetailLogOption(key, value)
		if err != nil {
			return err
		}
		key, value = "LogRequestDetailMode", strconv.Itoa(int(mode))
	}
	if strings.EqualFold(strings.TrimSpace(key), ServiceProbeConfigOption) {
		return errors.New("service probe configuration must be changed through service probe settings")
	}
	// MySQL option keys may use a case-insensitive, space-padding collation.
	if strings.EqualFold(strings.TrimSpace(key), sessionSecretOptionKey) {
		return errors.New("session secret cannot be changed through options; configure SESSION_SECRET and restart instead")
	}
	if ratio_setting.IsLegacyPriceOption(key) {
		return errors.New("use ModelTokenPrices in USD per million tokens")
	}
	switch key {
	case "QuotaForNewUser", "QuotaForInvitee", "QuotaForInviter", "QuotaRemindThreshold", "checkin_setting.min_quota", "checkin_setting.max_quota":
		if n, err := money.Parse(value); err != nil || n < 0 {
			return errors.New("invalid USD amount")
		}
	case "general_setting.quota_display_type":
		if value != "USD" && value != "CNY" && value != "CUSTOM" {
			return errors.New("invalid display currency")
		}
	case "ModelPricing", ratio_setting.TokenPricesKey, "ModelPrice":
		if key == "ModelPricing" {
			var pair struct {
				Tokens string `json:"ModelTokenPrices"`
				Fixed  string `json:"ModelPrice"`
			}
			if err := common.UnmarshalJsonStr(value, &pair); err != nil {
				return err
			}
			return applyPriceOptions([]Option{{Key: ratio_setting.TokenPricesKey, Value: pair.Tokens}, {Key: "ModelPrice", Value: pair.Fixed}}, true)
		}
		return applyPriceOptions([]Option{{Key: key, Value: value}}, true)
	case "GroupRatio":
		return commitGroupRatio(value, GroupRatioHistorySourceManual)
	case "UserUsableGroups":
		return updateUserUsableGroupsOption(value)
	case "GroupTypes":
		return updateGroupTypesOption(value)
	case "group_ratio_setting.group_drawing_resolutions":
		if err := ratio_setting.CheckGroupDrawingResolutions(value); err != nil {
			return err
		}
	case "group_ratio_setting.group_opening_hours":
		if err := ratio_setting.CheckGroupOpeningHours(value); err != nil {
			return err
		}
	case "group_ratio_setting.subscription_model_ratios":
		if err := ratio_setting.CheckSubscriptionModelRatios(value); err != nil {
			return err
		}
	case groupTimedRatiosOptionKey:
		if err := ratio_setting.CheckGroupTimedRatios(value); err != nil {
			return err
		}
		option := Option{Key: key, Value: value}
		if err := DB.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&option).Error; err != nil {
			return err
		}
		return updateOptionMap(key, value)
	case "group_ratio_setting.group_combinations":
		return updateGroupCombinationsOption(value)
	case "group_ratio_setting.upstream_group_ratio_bindings":
		return updateUpstreamGroupRatioBindingsOption(value)
	case "group_ratio_setting.group_special_usable_group":
		return updateGroupSpecialUsableGroupOption(value)
	}

	return commitOption(key, value)
}

// Validate with isolated values. In particular RWMap.UnmarshalJSON clears
// its receiver before parsing and must not run on live settings here.
func validateOptionCandidate(key, value string) error {
	switch key {
	case "RetryTimes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return errors.New("invalid retry count")
		}
	case "UserUsableGroups":
		return common.UnmarshalJsonStr(value, new(map[string]string))
	case "GroupGroupRatio":
		return common.UnmarshalJsonStr(value, new(map[string]map[string]float64))
	case "Chats", "PayMethods":
		return common.UnmarshalJsonStr(value, new([]map[string]string))
	case "AutoGroups":
		return common.UnmarshalJsonStr(value, new([]string))
	case "TopupGroupRatio":
		return common.UnmarshalJsonStr(value, new(map[string]float64))
	case "XznPayMethods":
		return setting.ValidateXznPayMethodsJson(value)
	case "RelayConcurrency":
		_, err := setting.ParseRelayConcurrency(value)
		return err
	case "AutomaticDisableStatusCodes", "AutomaticRetryStatusCodes":
		_, err := operation_setting.ParseHTTPStatusCodeRanges(value)
		return err
	case "ModelRequestRateLimitGroup":
		return setting.CheckModelRequestRateLimitGroup(value)
	case "group_ratio_setting.upstream_group_ratio_bindings":
		return ratio_setting.CheckUpstreamGroupRatioBindings(value)
	case operation_setting.ToolPriceOptionKey:
		return operation_setting.ValidateToolPricesJSON(value)
	}
	if section, field, ok := strings.Cut(key, "."); ok {
		if cfg := config.GlobalConfig.Get(section); cfg != nil {
			typ := reflect.TypeOf(cfg)
			if typ.Kind() != reflect.Pointer || typ.Elem().Kind() != reflect.Struct {
				return errors.New("invalid registered config type")
			}
			candidate := reflect.New(typ.Elem()).Interface()
			return config.UpdateConfigFromMap(candidate, map[string]string{field: value})
		}
	}
	return nil
}

func commitOption(key, value string) error {
	if err := validateOptionCandidate(key, value); err != nil {
		return err
	}
	if err := saveOption(DB, key, value); err != nil {
		return err
	}
	return updateOptionMap(key, value)
}

func saveOption(tx *gorm.DB, key, value string) error {
	row := Option{Key: key, Value: value}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&row).Error
}

func UpdateGroupRatioOptionWithSource(value string, source string) error {
	optionUpdateMutex.Lock()
	defer optionUpdateMutex.Unlock()

	return commitGroupRatio(value, source)
}

func commitGroupRatio(value, source string) error {
	previousRatios := ratio_setting.GetGroupRatioCopy()

	if err := ratio_setting.CheckGroupRatio(value); err != nil {
		return err
	}
	var currentRatios map[string]float64
	if err := common.UnmarshalJsonStr(value, &currentRatios); err != nil {
		return err
	}
	if currentRatios == nil {
		return errors.New("group ratios must be an object")
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := saveOption(tx, "GroupRatio", value); err != nil {
			return err
		}
		return recordGroupRatioChanges(tx, previousRatios, currentRatios, source)
	}); err != nil {
		return err
	}
	if err := updateOptionMap("GroupRatio", value); err != nil {
		return err
	}
	changes := ratio_setting.CompareGroupRatioChanges(previousRatios, currentRatios)
	changes = ratio_setting.AppendGroupCombinationRatioChanges(changes, ratio_setting.GetGroupCombinationsCopy())
	changes = ratio_setting.FilterGroupRatioChangesByEnabledGroups(changes, setting.GetUserUsableGroupsCopy())
	message := ratio_setting.FormatGroupRatioChangeMessage(changes)
	setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventGroupRatio, message, "group ratio change notify")
	return nil
}

func updateUserUsableGroupsOption(value string) error {
	previousGroups := make(map[string]string)
	if err := common.UnmarshalJsonStr(setting.UserUsableGroups2JSONString(), &previousGroups); err != nil {
		common.SysLog("failed to parse previous user usable groups: " + err.Error())
	}

	if err := commitOption("UserUsableGroups", value); err != nil {
		return err
	}

	currentGroups := make(map[string]string)
	if err := common.UnmarshalJsonStr(setting.UserUsableGroups2JSONString(), &currentGroups); err != nil {
		common.SysLog("failed to parse current user usable groups: " + err.Error())
		return nil
	}

	changes := setting.CompareUserUsableGroupChanges(previousGroups, currentGroups)
	message := setting.FormatUserUsableGroupChangeMessage(changes, ratio_setting.GetGroupRatioCopy())
	setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventUserUsableGroup, message, "user usable group change notify")
	return nil
}

func updateGroupTypesOption(value string) error {
	if err := ratio_setting.CheckGroupTypes(value); err != nil {
		return err
	}

	if err := commitOption("GroupTypes", value); err != nil {
		return err
	}

	return nil
}

func updateGroupCombinationsOption(value string) error {
	if err := ratio_setting.CheckGroupCombinations(value); err != nil {
		return err
	}

	if err := commitOption("group_ratio_setting.group_combinations", value); err != nil {
		return err
	}
	return nil
}

func updateUpstreamGroupRatioBindingsOption(value string) error {
	previousBindings := ratio_setting.GetUpstreamGroupRatioBindingsCopy()

	if err := commitOption("group_ratio_setting.upstream_group_ratio_bindings", value); err != nil {
		return err
	}

	changes := ratio_setting.CompareUpstreamGroupRatioBindingChanges(previousBindings, ratio_setting.GetUpstreamGroupRatioBindingsCopy())
	message := ratio_setting.FormatUpstreamGroupRatioBindingChangeMessage(changes)
	setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventBinding, message, "upstream group ratio binding change notify")
	return nil
}

func updateGroupSpecialUsableGroupOption(value string) error {
	if err := commitOption("group_ratio_setting.group_special_usable_group", value); err != nil {
		return err
	}

	return nil
}

func updateOptionMap(key string, value string) (err error) {
	if key == codexhelper.OptionKey {
		value, err = helperView(value)
		if err != nil {
			return err
		}
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if key == "RequestClientRules" {
		if err := common.UpdateRequestClientRules(value); err != nil {
			return err
		}
		common.OptionMap[key] = value
		return nil
	}
	if key == "LogRequestDetailMode" || key == "LogRequestDetailEnabled" {
		mode, err := parseRequestDetailLogOption(key, value)
		if err != nil {
			return err
		}
		common.LogRequestDetailMode.Store(mode)
		common.OptionMap["LogRequestDetailMode"] = strconv.Itoa(int(mode))
		return nil
	}

	// 检查是否是模型配置 - 使用更规范的方式处理
	if handled, configErr := handleConfigUpdate(key, value); handled {
		if configErr != nil {
			return configErr
		}
		if key == groupTimedRatiosOptionKey && common.OptionMap[key] != value {
			notifyGroupTimedRatioChangesLocked()
		}
		common.OptionMap[key] = value
		return nil // 已由配置系统处理
	}
	common.OptionMap[key] = value

	// 处理传统配置项...
	if strings.HasSuffix(key, "Permission") {
		intValue, _ := strconv.Atoi(value)
		switch key {
		case "FileUploadPermission":
			common.FileUploadPermission = intValue
		case "FileDownloadPermission":
			common.FileDownloadPermission = intValue
		case "ImageUploadPermission":
			common.ImageUploadPermission = intValue
		case "ImageDownloadPermission":
			common.ImageDownloadPermission = intValue
		}
	}
	if strings.HasSuffix(key, "Enabled") || key == "DefaultCollapseSidebar" || key == "DefaultUseAutoGroup" || key == "SMTPForceAuthLogin" {
		boolValue := value == "true"
		switch key {
		case "PasswordRegisterEnabled":
			common.PasswordRegisterEnabled = boolValue
		case "PasswordLoginEnabled":
			common.PasswordLoginEnabled = boolValue
		case "EmailVerificationEnabled":
			common.EmailVerificationEnabled = boolValue
		case "GitHubOAuthEnabled":
			common.GitHubOAuthEnabled = boolValue
		case "LinuxDOOAuthEnabled":
			common.LinuxDOOAuthEnabled = boolValue
		case "WeChatAuthEnabled":
			common.WeChatAuthEnabled = boolValue
		case "QQAuthEnabled":
			common.QQAuthEnabled = boolValue
		case "TelegramOAuthEnabled":
			common.TelegramOAuthEnabled = boolValue
		case "TurnstileCheckEnabled":
			common.TurnstileCheckEnabled = boolValue
		case "RegisterEnabled":
			common.RegisterEnabled = boolValue
		case "EmailDomainRestrictionEnabled":
			common.EmailDomainRestrictionEnabled = boolValue
		case "EmailAliasRestrictionEnabled":
			common.EmailAliasRestrictionEnabled = boolValue
		case "AutomaticDisableChannelEnabled":
			common.AutomaticDisableChannelEnabled = boolValue
		case "AutomaticEnableChannelEnabled":
			common.AutomaticEnableChannelEnabled = boolValue
		case "LogConsumeEnabled":
			common.LogConsumeEnabled = boolValue
		case "DisplayTokenStatEnabled":
			common.DisplayTokenStatEnabled = boolValue
		case "DrawingEnabled":
			common.DrawingEnabled = boolValue
		case "TaskEnabled":
			common.TaskEnabled = boolValue
		case "DataExportEnabled":
			common.DataExportEnabled = boolValue
		case "DefaultCollapseSidebar":
			common.DefaultCollapseSidebar = boolValue
		case "MjNotifyEnabled":
			setting.MjNotifyEnabled = boolValue
		case "MjAccountFilterEnabled":
			setting.MjAccountFilterEnabled = boolValue
		case "MjModeClearEnabled":
			setting.MjModeClearEnabled = boolValue
		case "MjForwardUrlEnabled":
			setting.MjForwardUrlEnabled = boolValue
		case "MjActionCheckSuccessEnabled":
			setting.MjActionCheckSuccessEnabled = boolValue
		case "CheckSensitiveEnabled":
			setting.CheckSensitiveEnabled = boolValue
		case "DemoSiteEnabled":
			operation_setting.DemoSiteEnabled = boolValue
		case "SelfUseModeEnabled":
			operation_setting.SelfUseModeEnabled = boolValue
		case "CheckSensitiveOnPromptEnabled":
			setting.CheckSensitiveOnPromptEnabled = boolValue
		case "ModelRequestRateLimitEnabled":
			setting.ModelRequestRateLimitEnabled = boolValue
		case "StopOnSensitiveEnabled":
			setting.StopOnSensitiveEnabled = boolValue
		case "SMTPSSLEnabled":
			common.SMTPSSLEnabled = boolValue
		case "SMTPForceAuthLogin":
			common.SMTPForceAuthLogin = boolValue
		case "WorkerAllowHttpImageRequestEnabled":
			system_setting.WorkerAllowHttpImageRequestEnabled = boolValue
		case "DefaultUseAutoGroup":
			setting.DefaultUseAutoGroup = boolValue
		case "GroupOverflowAtCapacityEnabled":
			setting.GroupOverflowAtCapacityEnabled.Store(boolValue)
		case "SessionRerouteOnTokenGroupChangeEnabled":
			setting.SessionRerouteOnTokenGroupChangeEnabled.Store(boolValue)
		case "RuleAutoGroupsEnabled":
			setting.SetRuleAutoGroupsEnabled(boolValue)
		case "ExposeRatioEnabled":
			ratio_setting.SetExposeRatioEnabled(boolValue)
		}
	}
	switch key {
	case "EmailDomainWhitelist":
		common.EmailDomainWhitelist = strings.Split(value, ",")
	case "SMTPServer":
		common.SMTPServer = value
	case "SMTPPort":
		intValue, _ := strconv.Atoi(value)
		common.SMTPPort = intValue
	case "SMTPAccount":
		common.SMTPAccount = value
	case "SMTPFrom":
		common.SMTPFrom = value
	case "SMTPToken":
		common.SMTPToken = value
	case "ServerAddress":
		system_setting.ServerAddress = value
	case "WorkerUrl":
		system_setting.WorkerUrl = value
	case "WorkerValidKey":
		system_setting.WorkerValidKey = value
	case "PayAddress":
		operation_setting.PayAddress = value
	case "Chats":
		err = setting.UpdateChatsByJsonString(value)
	case "AutoGroups":
		err = setting.UpdateAutoGroupsByJsonString(value)
	case "AutoGroupOrderType":
		setting.UpdateAutoGroupOrderType(value)
	case "CustomCallbackAddress":
		operation_setting.CustomCallbackAddress = value
	case "EpayId":
		operation_setting.EpayId = value
	case "EpayKey":
		operation_setting.EpayKey = value
	case "XznPayEnabled":
		setting.XznPayEnabled = value == "true"
	case "XznPayGatewayURL":
		setting.XznPayGatewayURL = value
	case "XznPayCallbackAddress":
		setting.XznPayCallbackAddress = value
	case "XznPayPID":
		setting.XznPayPID = value
	case "XznPaySignType":
		setting.XznPaySignType = strings.ToUpper(value)
	case "XznPayMD5Key":
		setting.XznPayMD5Key = value
	case "XznPayPrivateKey":
		setting.XznPayPrivateKey = value
	case "XznPayPublicKey":
		setting.XznPayPublicKey = value
	case "XznPayMinTopUp":
		setting.XznPayMinTopUp, _ = strconv.Atoi(value)
	case "XznPayMethods":
		err = setting.ValidateXznPayMethodsJson(value)
	case "Price":
		operation_setting.Price, _ = strconv.ParseFloat(value, 64)
	case "USDExchangeRate":
		operation_setting.USDExchangeRate, _ = strconv.ParseFloat(value, 64)
	case "MinTopUp":
		operation_setting.MinTopUp, _ = strconv.Atoi(value)
	case "StripeApiSecret":
		setting.StripeApiSecret = value
	case "StripeWebhookSecret":
		setting.StripeWebhookSecret = value
	case "StripePriceId":
		setting.StripePriceId = value
	case "StripeUnitPrice":
		setting.StripeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "StripeMinTopUp":
		setting.StripeMinTopUp, _ = strconv.Atoi(value)
	case "StripePromotionCodesEnabled":
		setting.StripePromotionCodesEnabled = value == "true"
	case "CreemApiKey":
		setting.CreemApiKey = value
	case "CreemProducts":
		setting.CreemProducts = value
	case "CreemTestMode":
		setting.CreemTestMode = value == "true"
	case "CreemWebhookSecret":
		setting.CreemWebhookSecret = value
	case "WaffoEnabled":
		setting.WaffoEnabled = value == "true"
	case "WaffoApiKey":
		setting.WaffoApiKey = value
	case "WaffoPrivateKey":
		setting.WaffoPrivateKey = value
	case "WaffoPublicCert":
		setting.WaffoPublicCert = value
	case "WaffoSandboxPublicCert":
		setting.WaffoSandboxPublicCert = value
	case "WaffoSandboxApiKey":
		setting.WaffoSandboxApiKey = value
	case "WaffoSandboxPrivateKey":
		setting.WaffoSandboxPrivateKey = value
	case "WaffoSandbox":
		setting.WaffoSandbox = value == "true"
	case "WaffoMerchantId":
		setting.WaffoMerchantId = value
	case "WaffoNotifyUrl":
		setting.WaffoNotifyUrl = value
	case "WaffoReturnUrl":
		setting.WaffoReturnUrl = value
	case "WaffoSubscriptionReturnUrl":
		setting.WaffoSubscriptionReturnUrl = value
	case "WaffoCurrency":
		setting.WaffoCurrency = value
	case "WaffoUnitPrice":
		setting.WaffoUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoMinTopUp":
		setting.WaffoMinTopUp, _ = strconv.Atoi(value)
	case "WaffoPancakeEnabled":
		setting.WaffoPancakeEnabled = value == "true"
	case "WaffoPancakeSandbox":
		setting.WaffoPancakeSandbox = value == "true"
	case "WaffoPancakeMerchantID":
		setting.WaffoPancakeMerchantID = value
	case "WaffoPancakePrivateKey":
		setting.WaffoPancakePrivateKey = value
	case "WaffoPancakeWebhookPublicKey":
		setting.WaffoPancakeWebhookPublicKey = value
	case "WaffoPancakeWebhookTestKey":
		setting.WaffoPancakeWebhookTestKey = value
	case "WaffoPancakeStoreID":
		setting.WaffoPancakeStoreID = value
	case "WaffoPancakeProductID":
		setting.WaffoPancakeProductID = value
	case "WaffoPancakeReturnURL":
		setting.WaffoPancakeReturnURL = value
	case "WaffoPancakeCurrency":
		setting.WaffoPancakeCurrency = value
	case "WaffoPancakeUnitPrice":
		setting.WaffoPancakeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoPancakeMinTopUp":
		setting.WaffoPancakeMinTopUp, _ = strconv.Atoi(value)
	case "TopupGroupRatio":
		err = common.UpdateTopupGroupRatioByJSONString(value)
	case "GitHubClientId":
		common.GitHubClientId = value
	case "GitHubClientSecret":
		common.GitHubClientSecret = value
	case "LinuxDOClientId":
		common.LinuxDOClientId = value
	case "LinuxDOClientSecret":
		common.LinuxDOClientSecret = value
	case "LinuxDOMinimumTrustLevel":
		common.LinuxDOMinimumTrustLevel, _ = strconv.Atoi(value)
	case "Footer":
		common.Footer = value
	case "SystemName":
		common.SystemName = value
	case "Logo":
		common.Logo = value
	case "WeChatServerAddress":
		common.WeChatServerAddress = value
	case "WeChatServerToken":
		common.WeChatServerToken = value
	case "WeChatAccountQRCodeImageURL":
		common.WeChatAccountQRCodeImageURL = value
	case "QQCallbackAddress":
		common.QQCallbackAddress = value
	case "QQCallbackAccessToken":
		common.QQCallbackAccessToken = value
	case "QQNumber":
		common.QQNumber = value
	case "QQAdminNumber":
		common.QQAdminNumber = value
	case "QQNotificationGroup":
		common.QQNotificationGroup = value
	case "QQFriendLink":
		common.QQFriendLink = value
	case "TelegramBotToken":
		common.TelegramBotToken = value
	case "TelegramBotName":
		common.TelegramBotName = value
	case "TurnstileSiteKey":
		common.TurnstileSiteKey = value
	case "TurnstileSecretKey":
		common.TurnstileSecretKey = value
	case "QuotaForNewUser":
		common.QuotaForNewUser, err = money.Parse(value)
	case "QuotaForInviter":
		common.QuotaForInviter, err = money.Parse(value)
	case "QuotaForInvitee":
		common.QuotaForInvitee, err = money.Parse(value)
	case "QuotaRemindThreshold":
		common.QuotaRemindThreshold, err = money.Parse(value)
	case "PreConsumedQuota":
		common.PreConsumedQuota, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitCount":
		setting.ModelRequestRateLimitCount, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitDurationMinutes":
		setting.ModelRequestRateLimitDurationMinutes, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitSuccessCount":
		setting.ModelRequestRateLimitSuccessCount, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitGroup":
		err = setting.UpdateModelRequestRateLimitGroupByJSONString(value)
	case "RelayConcurrency":
		err = setting.UpdateRelayConcurrency(value)
	case "RetryTimes":
		common.RetryTimes, _ = strconv.Atoi(value)
	case "DataExportInterval":
		common.DataExportInterval, _ = strconv.Atoi(value)
	case "DataExportDefaultTime":
		common.DataExportDefaultTime = value
	case "GroupRatio":
		err = ratio_setting.UpdateGroupRatioByJSONString(value)
	case "GroupGroupRatio":
		err = ratio_setting.UpdateGroupGroupRatioByJSONString(value)
	case "GroupTypes":
		err = ratio_setting.UpdateGroupTypesByJSONString(value)
	case "UserUsableGroups":
		err = setting.UpdateUserUsableGroupsByJSONString(value)
	case "TopUpLink":
		common.TopUpLink = value
	//case "ChatLink":
	//	common.ChatLink = value
	//case "ChatLink2":
	//	common.ChatLink2 = value
	case "ChannelDisableThreshold":
		common.ChannelDisableThreshold, _ = strconv.ParseFloat(value, 64)

	case "SensitiveWords":
		setting.SensitiveWordsFromString(value)
	case "AutomaticDisableKeywords":
		operation_setting.AutomaticDisableKeywordsFromString(value)
	case "AutomaticDisableStatusCodes":
		err = operation_setting.AutomaticDisableStatusCodesFromString(value)
	case "AutomaticRetryStatusCodes":
		err = operation_setting.AutomaticRetryStatusCodesFromString(value)
	case "StreamCacheQueueLength":
		setting.StreamCacheQueueLength, _ = strconv.Atoi(value)
	case "PayMethods":
		err = operation_setting.UpdatePayMethodsByJsonString(value)
	case "WaffoPayMethods":
		// WaffoPayMethods is read directly from OptionMap via setting.GetWaffoPayMethods().
		// The value is already stored in OptionMap at the top of this function (line: common.OptionMap[key] = value).
		// No additional in-memory variable to update.
	}
	return err
}

// handleConfigUpdate 处理分层配置更新，返回是否已处理
func handleConfigUpdate(key, value string) (bool, error) {
	if key == operation_setting.ToolPriceOptionKey {
		operation_setting.LoadToolPricesFromJSONString(value)
		return true, nil
	}

	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
		return false, nil // 不是分层配置
	}

	configName := parts[0]
	configKey := parts[1]

	// 获取配置对象
	cfg := config.GlobalConfig.Get(configName)
	if cfg == nil {
		return false, nil // 未注册的配置
	}

	// 更新配置
	configMap := map[string]string{
		configKey: value,
	}
	if err := config.UpdateConfigFromMap(cfg, configMap); err != nil {
		return true, err
	}

	// 特定配置的后处理
	if configName == "performance_setting" {
		// 同步磁盘缓存配置到 common 包
		performance_setting.UpdateAndSync()
	}
	if configName == "perf_metrics_setting" {
		perf_metrics_setting.UpdateAndSync()
	}
	if configName == "billing_setting" {
		billingexpr.InvalidateCache()
		RefreshPricing()
	}
	if configName == "group_ratio_setting" && configKey == "group_combinations" {
		InvalidatePricingCache()
	}

	return true, nil // 已处理
}

// The caller serializes saves and reloads with optionUpdateMutex.
// Validate both maps before writing. One multi-row upsert commits a mode
// switch atomically, then requests see both maps via the same snapshot.
func applyPriceOptions(rows []Option, persist bool) error {
	if len(rows) == 0 {
		return nil
	}
	if !persist {
		common.OptionMapRWMutex.RLock()
		changed := false
		for _, row := range rows {
			if old, ok := common.OptionMap[row.Key]; !ok || old != row.Value {
				changed = true
				break
			}
		}
		common.OptionMapRWMutex.RUnlock()
		if !changed {
			return nil
		}
	}
	book := ratio_setting.CurrentPrices()
	for _, row := range rows {
		var err error
		switch row.Key {
		case ratio_setting.TokenPricesKey:
			book.Tokens, err = ratio_setting.ParseTokenPrices(row.Value)
		case "ModelPrice":
			book.Fixed, err = ratio_setting.ParseFixedPrices(row.Value)
		}
		if err != nil {
			return err
		}
	}
	if persist {
		if err := DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&rows).Error; err != nil {
			return err
		}
	}
	common.OptionMapRWMutex.Lock()
	for _, row := range rows {
		common.OptionMap[row.Key] = row.Value
	}
	ratio_setting.PublishPrices(book)
	common.OptionMapRWMutex.Unlock()
	InvalidatePricingCache()
	return nil
}
