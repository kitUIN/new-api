package model

import (
	"context"
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Log struct {
	UpstreamWindow  *UpstreamWindow     `json:"-" gorm:"embedded;embeddedPrefix:upstream_"`
	UpstreamAccount *LogUpstreamAccount `json:"upstream_account,omitempty" gorm:"-"`

	LiveID              string    `json:"live_id,omitempty" gorm:"-"`
	LifecycleID         *string   `json:"-" gorm:"size:64;uniqueIndex:uidx_log_lifecycle"`
	Id                  int       `json:"id" gorm:"index:idx_created_at_id,priority:1;index:idx_user_id_id,priority:2"`
	UserId              int       `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1;index:idx_logs_user_created,priority:1"`
	CreatedAt           int64     `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:2;index:idx_logs_user_created,priority:2;index:idx_created_at_type;index:idx_logs_window_activity,priority:2;index:idx_logs_window_totals,priority:3"`
	Type                int       `json:"type" gorm:"index:idx_created_at_type;index:idx_logs_pending,priority:1;index:idx_logs_window_activity,priority:1;index:idx_logs_window_totals,priority:2"`
	Content             string    `json:"content"`
	Username            string    `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName           string    `json:"token_name" gorm:"index;default:''"`
	ModelName           string    `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota               money.USD `json:"quota" gorm:"default:0;index:idx_logs_window_totals,priority:4"`
	PromptTokens        int       `json:"prompt_tokens" gorm:"default:0;index:idx_logs_window_totals,priority:5"`
	CompletionTokens    int       `json:"completion_tokens" gorm:"default:0;index:idx_logs_window_totals,priority:6"`
	CacheTokens         int       `json:"cache_read_tokens" gorm:"default:0"`
	CacheCreationTokens int       `json:"cache_write_tokens" gorm:"default:0"`
	UseTime             int       `json:"use_time" gorm:"default:0"`
	IsStream            bool      `json:"is_stream"`
	ChannelId           int       `json:"channel" gorm:"index"`
	ChannelName         string    `json:"channel_name" gorm:"->"`
	DisplayName         string    `json:"display_name,omitempty" gorm:"-"`
	QQId                string    `json:"qq_id,omitempty" gorm:"-"`
	TokenId             int       `json:"token_id" gorm:"default:0;index"`
	Group               string    `json:"group" gorm:"index"`
	Ip                  string    `json:"ip" gorm:"index;default:''"`
	RequestId           string    `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	Other               string    `json:"other"`
	Status              string    `json:"status,omitempty" gorm:"size:32;default:''"`
	FinishedAt          int64     `json:"finished_at,omitempty" gorm:"default:0"`
	HeartbeatAt         int64     `json:"-" gorm:"default:0;index:idx_logs_pending,priority:2"`
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown        = 0
	LogTypeTopup          = 1
	LogTypeConsume        = 2
	LogTypeManage         = 3
	LogTypeSystem         = 4
	LogTypeError          = 5
	LogTypeRefund         = 6
	LogTypePending        = 7
	LogTypeInterrupted    = 8
	LogTypeRateLimited    = 9
	LogTypeTemporaryQuota = 10
)

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order("id desc").Limit(common.MaxRecentItems).Find(&logs).Error
	hideAdminChannelDetails(logs)
	return logs, err
}

func RecordLog(userId int, logType int, content string) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	err := LOG_DB.Create(log).Error
	if err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLogWithAdminInfo 记录操作日志，并将管理员相关信息存入 Other.admin_info，
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo map[string]interface{}) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if len(adminInfo) > 0 {
		other := map[string]interface{}{
			"admin_info": adminInfo,
		}
		log.Other = common.MapToJsonStr(other)
	}
	if err := LOG_DB.Create(log).Error; err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

func RecordTopupLog(userId int, content string, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	adminInfo := map[string]interface{}{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	}
	other := map[string]interface{}{
		"admin_info": adminInfo,
	}
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Ip:        callerIp,
		Other:     common.MapToJsonStr(other),
	}
	err := LOG_DB.Create(log).Error
	if err != nil {
		common.SysLog("failed to record topup log: " + err.Error())
	}
}

func appendRequestLogInfo(c *gin.Context, other map[string]interface{}) map[string]interface{} {
	if c == nil {
		return other
	}
	for _, entry := range []struct {
		contextKey constant.ContextKey
		logKey     string
	}{
		{constant.ContextKeyClientRequestBodyInfo, "client_request_body"},
		{constant.ContextKeyUpstreamRequestBodyInfo, "upstream_request_body"},
	} {
		if info := common.GetRequestBodyInfo(c, entry.contextKey); info != nil {
			if other == nil {
				other = make(map[string]interface{})
			}
			other[entry.logKey] = info
		} else {
			delete(other, entry.logKey)
		}
	}
	if c.Request != nil {
		if userAgent := c.Request.UserAgent(); userAgent != "" {
			if other == nil {
				other = make(map[string]interface{})
			}
			other["user_agent"] = userAgent
		} else {
			delete(other, "user_agent")
		}
		if client := common.DetectRequestClient(c.Request.Header); client != "" {
			if other == nil {
				other = make(map[string]interface{})
			}
			other["request_client"] = client
		} else {
			delete(other, "request_client")
		}
		// The public reverse proxy must overwrite X-Forwarded-Host with the
		// original request host; intermediate proxies must preserve it.
		host := strings.TrimSpace(strings.SplitN(c.GetHeader("X-Forwarded-Host"), ",", 2)[0])
		if host == "" {
			host = c.Request.Host
		}
		if host != "" {
			if other == nil {
				other = make(map[string]interface{})
			}
			other["request_host"] = host
		}
	}
	if group := common.GetContextKeyString(c, constant.ContextKeyGroupCombination); group != "" {
		if other == nil {
			other = make(map[string]interface{})
		}
		other["group_combination"] = group
	}
	return appendRouteTrace(c, other)
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other map[string]interface{}, relayInfo ...*relaycommon.RelayInfo) {
	logger.LogInfo(c, fmt.Sprintf("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, content))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	otherStr := common.MapToJsonStr(appendRequestLogInfo(c, other))
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip:               relayClientIP(c),
		RequestId:        requestId,
		Other:            otherStr,
	}
	log.classifyInterruption()
	if len(relayInfo) > 0 && relayInfo[0] != nil {
		info := relayInfo[0]
		log.setUpstreamAccount(info)
		if info.LastError.IsRateLimited() {
			log.Type, log.Status = LogTypeRateLimited, logRateLimited
		} else if status := RelayInterruptionStatus(c, info, info.LastError); status != "" {
			log.Type, log.Status = LogTypeInterrupted, status
		}
		if log.Type == LogTypeError {
			RecordRelayPerfMetric(c, info, PerfMetricSample{ModelName: modelName, Group: group, RelayError: info.LastError})
		}
	}
	if recordPendingLogAttempt(c, log) {
		return
	}
	err := LOG_DB.Create(log).Error
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	} else {
		NotifyUsageLogChanged(userId)
	}
}

type RecordConsumeLogParams struct {
	UsageRecorded       bool                   // task transactions already append to UsageJournal
	DividendQuota       money.USD              `json:"dividend_quota,omitempty"`
	ChannelId           int                    `json:"channel_id"`
	PromptTokens        int                    `json:"prompt_tokens"`
	CompletionTokens    int                    `json:"completion_tokens"`
	CacheTokens         int                    `json:"cache_tokens"`
	CacheCreationTokens int                    `json:"cache_creation_tokens"`
	TokenUsed           int                    `json:"token_used"`
	ModelName           string                 `json:"model_name"`
	TokenName           string                 `json:"token_name"`
	Quota               money.USD              `json:"quota"`
	Content             string                 `json:"content"`
	TokenId             int                    `json:"token_id"`
	UseTimeSeconds      int                    `json:"use_time_seconds"`
	IsStream            bool                   `json:"is_stream"`
	Group               string                 `json:"group"`
	Other               map[string]interface{} `json:"other"`
	RelayInfo           *relaycommon.RelayInfo `json:"-"`
}

func billingLogOther(other map[string]any, temporaryQuotaUsed money.USD) string {
	if temporaryQuotaUsed > 0 {
		if other == nil {
			other = make(map[string]any)
		}
		other["temporary_quota_used"] = temporaryQuotaUsed
	} else {
		delete(other, "temporary_quota_used")
	}
	return common.MapToJsonStr(other)
}

// RelayUsage uses the same timestamp as the terminal log without claiming it.
func RelayUsage(c *gin.Context, userId int, params RecordConsumeLogParams) *QuotaData {
	if userId <= 0 || (params.RelayInfo != nil && params.RelayInfo.IsChannelTest) {
		return nil
	}
	at := common.GetTimestamp()
	if p := pendingLog(c); p != nil && p.log.UserId == userId && p.log.RequestId == c.GetString(common.RequestIdKey) && p.log.CreatedAt > 0 {
		at = p.log.CreatedAt
	}
	sample := consumeSample(userId, c.GetString("username"), at, params)
	sample.counterChannel = params.ChannelId
	return &sample
}

func consumeSample(userId int, username string, createdAt int64, params RecordConsumeLogParams) QuotaData {
	temporaryQuotaUsed := min(params.DividendQuota, max(0, params.Quota))
	// Audit and dividends must survive both dashboard and log settings.
	sample := QuotaData{UserID: userId, Username: username, ModelName: params.ModelName, Group: params.Group, Quota: params.Quota, DividendQuota: temporaryQuotaUsed, CreatedAt: createdAt}
	if common.DataExportEnabled {
		sample.TokenUsed = params.TokenUsed
		if sample.TokenUsed <= 0 {
			sample.TokenUsed = params.PromptTokens + params.CompletionTokens + params.CacheCreationTokens
		}
		sample.PromptTokens, sample.CompletionTokens = params.PromptTokens, params.CompletionTokens
		sample.CacheReadTokens, sample.CacheWriteTokens = params.CacheTokens, params.CacheCreationTokens
	}
	sample.Count = 1
	return sample
}

func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	temporaryQuotaUsed := min(params.DividendQuota, max(0, params.Quota))
	createdAt := common.GetTimestamp()
	if p := pendingLog(c); p != nil && p.log.UserId == userId && p.log.RequestId == requestId {
		if p.accounted {
			return
		}
		p.accounted = true
		if p.log.CreatedAt > 0 {
			createdAt = p.log.CreatedAt
		}
	}
	if params.RelayInfo != nil {
		RecordRelayPerfMetric(c, params.RelayInfo, PerfMetricSample{
			ModelName:        params.ModelName,
			Group:            params.Group,
			Success:          true,
			CompletionTokens: int64(params.CompletionTokens),
		})
	}

	if !params.UsageRecorded && userId > 0 && (params.RelayInfo == nil || !params.RelayInfo.IsChannelTest) {
		recordQuotaData(consumeSample(userId, username, createdAt, params))
	}
	if !common.LogConsumeEnabled {
		return
	}
	if common.DebugEnabled {
		logger.LogInfo(c, fmt.Sprintf("record consume log: userId=%d, quota=$%s", userId, params.Quota))
	}
	otherStr := billingLogOther(appendRequestLogInfo(c, params.Other), temporaryQuotaUsed)
	log := &Log{
		UserId:              userId,
		Username:            username,
		CreatedAt:           createdAt,
		Type:                LogTypeConsume,
		Content:             params.Content,
		PromptTokens:        params.PromptTokens,
		CompletionTokens:    params.CompletionTokens,
		CacheTokens:         params.CacheTokens,
		CacheCreationTokens: params.CacheCreationTokens,
		TokenName:           params.TokenName,
		ModelName:           params.ModelName,
		Quota:               params.Quota,
		ChannelId:           params.ChannelId,
		TokenId:             params.TokenId,
		UseTime:             params.UseTimeSeconds,
		IsStream:            params.IsStream,
		Group:               params.Group,
		Ip:                  relayClientIP(c),
		RequestId:           requestId,
		Other:               otherStr,
	}
	log.setUpstreamAccount(params.RelayInfo)
	log.classifyInterruption()
	handled, err := completePendingLog(c, log)
	if !handled {
		err = LOG_DB.Create(log).Error
	}
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	} else if !handled || !redisRelays() {
		NotifyUsageLogChanged(userId)
	}
}

func RecordRelayPerfMetric(c *gin.Context, relayInfo *relaycommon.RelayInfo, sample PerfMetricSample) {
	if relayInfo == nil || relayInfo.IsPlayground || relayInfo.IsChannelTest || relayInfo.TaskRelayInfo != nil {
		return
	}
	recordRelayPerfMetric(c, relayInfo, sample)
}

func RecordChannelTestPerfMetric(c *gin.Context, relayInfo *relaycommon.RelayInfo, sample PerfMetricSample) {
	if relayInfo == nil || relayInfo.IsPlayground || relayInfo.TaskRelayInfo != nil {
		return
	}
	sample.IsTestRequest = true
	sample.SkipLatencyMetrics = true
	recordRelayPerfMetric(c, relayInfo, sample)
}

func recordRelayPerfMetric(c *gin.Context, relayInfo *relaycommon.RelayInfo, sample PerfMetricSample) {
	if SkipRelayHealthStats(c, relayInfo, sample.RelayError) {
		return
	}
	if strings.TrimSpace(sample.ModelName) == "" {
		sample.ModelName = relayInfo.OriginModelName
	}
	if strings.TrimSpace(sample.Group) == "" {
		sample.Group = relayInfo.UsingGroup
	}
	if strings.TrimSpace(sample.EntryGroup) == "" {
		sample.EntryGroup = relayInfo.TokenGroup
	}
	if relayInfo.StartTime.IsZero() {
		return
	}
	now := time.Now()
	sample.Timestamp = now.Unix()
	sample.LatencyMs = now.Sub(relayInfo.StartTime).Milliseconds()
	if sample.LatencyMs < 0 {
		sample.LatencyMs = 0
	}
	if relayInfo.FirstResponseTime.After(relayInfo.StartTime) {
		sample.TTFTMs = relayInfo.FirstResponseTime.Sub(relayInfo.StartTime).Milliseconds()
	}
	sample.TPSLatencyMs = sample.LatencyMs
	RecordPerfMetricSample(sample)
}

type RecordTaskBillingLogParams struct {
	LifecycleID   *string
	UserId        int
	LogType       int
	Content       string
	ChannelId     int
	ModelName     string
	Quota         money.USD
	TokenId       int
	Group         string
	Other         map[string]interface{}
	DividendQuota money.USD
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) error {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return nil
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	log := &Log{
		LifecycleID: params.LifecycleID,
		UserId:      params.UserId,
		Username:    username,
		CreatedAt:   common.GetTimestamp(),
		Type:        params.LogType,
		Content:     params.Content,
		TokenName:   tokenName,
		ModelName:   params.ModelName,
		Quota:       params.Quota,
		ChannelId:   params.ChannelId,
		TokenId:     params.TokenId,
		Group:       params.Group,
		Other:       billingLogOther(params.Other, params.DividendQuota),
	}
	db := LOG_DB
	if params.LifecycleID != nil {
		db = db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "lifecycle_id"}}, DoNothing: true})
	}
	err := db.Create(log).Error
	if err != nil {
		common.SysLog("failed to record task billing log: " + err.Error())
	}
	return err
}

func channelAffinityLogLikePattern(input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", nil
	}
	if len(input) < 2 {
		return "", errors.New("会话键搜索关键词长度至少为 2 个字符")
	}
	input = strings.ReplaceAll(input, "!", "!!")
	input = strings.ReplaceAll(input, "%", "!%")
	input = strings.ReplaceAll(input, `_`, `!_`)
	return "%" + input + "%", nil
}

type UsageLogFilter struct {
	BeforeID           int
	SkipTotal          bool
	UserID             int
	Username           string
	CompactionOnly     bool
	RequestClient      string
	ChannelAffinityKey string
	RequestID          string // Only narrows live statistics, not the existing consumption aggregates.
}

const responsesCompactPath = "/v1/responses/compact"

// Compaction is a request attribute, not a billing type. Match only top-level
// metadata, including older logs from the dedicated Responses endpoint.
func filterCompactionLogs(tx *gorm.DB) *gorm.DB {
	var predicate string
	switch tx.Dialector.Name() {
	case "postgres":
		predicate = `(NULLIF(logs.other, '')::json -> 'native_compaction_v2')::text = 'true'
			OR NULLIF(logs.other, '')::json ->> 'request_path' = ?`
	case "mysql":
		predicate = `CASE WHEN JSON_VALID(logs.other) THEN
			JSON_CONTAINS(logs.other, 'true', '$.native_compaction_v2')
			OR BINARY JSON_UNQUOTE(JSON_EXTRACT(logs.other, '$.request_path')) = ? END`
	default: // SQLite
		predicate = `CASE WHEN json_valid(logs.other) THEN
			json_type(logs.other, '$.native_compaction_v2') = 'true'
			OR json_extract(logs.other, '$.request_path') = ? END`
	}
	return tx.Where("("+predicate+")", responsesCompactPath)
}

func (filter UsageLogFilter) apply(tx *gorm.DB) (*gorm.DB, error) {
	if filter.UserID > 0 {
		tx = tx.Where("logs.user_id = ?", filter.UserID)
	} else if filter.Username != "" {
		tx = tx.Where("logs.username = ?", filter.Username)
	}
	if filter.CompactionOnly {
		tx = filterCompactionLogs(tx)
	}
	if filter.RequestClient != "" {
		// Extract only the top-level ID. The log DB may use a different dialect from the main DB.
		var clientExpr string
		switch tx.Dialector.Name() {
		case "postgres":
			clientExpr = "NULLIF(logs.other, '')::json ->> 'request_client'"
		case "mysql":
			clientExpr = "CASE WHEN JSON_VALID(logs.other) THEN JSON_UNQUOTE(JSON_EXTRACT(logs.other, '$.request_client')) END"
		default: // SQLite
			clientExpr = "CASE WHEN json_valid(logs.other) THEN json_extract(logs.other, '$.request_client') END"
		}
		tx = tx.Where(clientExpr+" = ?", filter.RequestClient)
	}
	if filter.ChannelAffinityKey != "" {
		pattern, err := channelAffinityLogLikePattern(filter.ChannelAffinityKey)
		if err != nil {
			return nil, err
		}
		tx = tx.Where("logs.other LIKE ? ESCAPE '!'", pattern)
	}
	return tx, nil
}

// Older releases stored all non-billable failures and interruptions as type 5.
// Resolve those rows before counting and paging, including on a rolling upgrade.
func filterUsageLogType(tx *gorm.DB, logType int) *gorm.DB {
	switch logType {
	case LogTypeUnknown:
		return tx
	case LogTypeError, LogTypeInterrupted, LogTypeRateLimited:
	default:
		return tx.Where("logs.type = ?", logType)
	}
	interrupted := []string{"interrupted", logUserInterrupted, logStreamInterrupted}
	// Only inspect old error rows. Settled consumption keeps its original billing type.
	const msg = "LOWER(TRIM(SUBSTR(logs.content, 17)))"
	const historicalType = `CASE
		WHEN logs.status IN ? OR (SUBSTR(logs.content, 1, 16) = 'status_code=502,' AND
			(` + msg + ` IN ? OR ` + msg + ` LIKE ? OR ` + msg + ` LIKE ?)) THEN ?
		WHEN logs.content = 'status_code=429' OR SUBSTR(logs.content, 1, 16) = 'status_code=429,' THEN ?
		ELSE logs.type END`
	messages := []string{strings.ToLower(upstreamHTTP2Failure), strings.ToLower(upstreamStreamFailure)}
	match := tx.Session(&gorm.Session{NewDB: true}).Where("logs.type = ? AND "+historicalType+" = ?",
		LogTypeError, interrupted, messages, messages[0]+" (request id: %", messages[1]+" (request id: %",
		LogTypeInterrupted, LogTypeRateLimited, logType)
	if logType != LogTypeError {
		match = match.Or("logs.type = ?", logType)
	}
	if logType == LogTypeInterrupted {
		match = match.Or("logs.type = ? AND logs.status IN ?", LogTypeConsume, interrupted)
	}
	return tx.Where(match)
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, channel int, group string, requestId string, filter UsageLogFilter) (logs []*Log, total int64, err error) {
	tx := filterUsageLogType(LOG_DB, logType)

	if modelName != "" {
		tx = tx.Where("logs.model_name like ?", modelName)
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if channel != 0 {
		tx = tx.Where("logs.channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	tx, err = filter.apply(tx)
	if err != nil {
		return nil, 0, err
	}
	logs, total, err = (liveLogQuery{UsageLogFilter: filter, channel: channel, start: startTimestamp, end: endTimestamp, model: modelName, token: tokenName, group: group, request: requestId}).list(tx, logType, startIdx, num)
	if err != nil {
		return nil, 0, err
	}

	if err = fillAdminLogDetails(logs); err != nil {
		return logs, total, err
	}
	if err = fillLogUserProfiles(logs); err != nil {
		return logs, total, err
	}

	return logs, total, err
}

func fillAdminLogDetails(logs []*Log) error {
	if err := fillLogChannelNames(logs); err != nil {
		return err
	}
	return fillLogUpstreamAccounts(logs)
}

func fillLogChannelNames(logs []*Log) error {
	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}

	if channelIds.Len() > 0 {
		var channels []struct {
			Id   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if common.MemoryCacheEnabled {
			// Cache get channel
			for _, channelId := range channelIds.Items() {
				if cacheChannel, err := CacheGetChannel(channelId); err == nil {
					channels = append(channels, struct {
						Id   int    `gorm:"column:id"`
						Name string `gorm:"column:name"`
					}{
						Id:   channelId,
						Name: cacheChannel.Name,
					})
				}
			}
		} else {
			// Bulk query channels from DB
			if err := DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
				return err
			}
		}
		channelMap := make(map[int]string, len(channels))
		for _, channel := range channels {
			channelMap[channel.Id] = channel.Name
		}
		for i := range logs {
			logs[i].ChannelName = channelMap[logs[i].ChannelId]
		}
	}
	return nil
}

// Cursor requests continue after the last physical SQL row of a previous
// page. Live rows are already above that boundary. Offset jumps retain the
// original merged pagination and callers opt in to skipping the exact count.
func (q liveLogQuery) list(tx *gorm.DB, kind, offset, size int) ([]*Log, int64, error) {
	var total int64 = -1
	if !q.SkipTotal {
		if err := tx.Session(&gorm.Session{}).Model(&Log{}).Count(&total).Error; err != nil {
			return nil, 0, err
		}
	}
	var live []*Log
	if q.BeforeID > 0 {
		tx = tx.Where("logs.id < ?", q.BeforeID)
		offset = 0
		if !q.SkipTotal {
			_, n := q.page(kind, 0, 1)
			total += int64(n)
		}
	} else {
		var n int
		live, n = q.page(kind, offset, size)
		if !q.SkipTotal {
			total += int64(n)
		}
		offset = max(0, offset-n)
	}
	var rows []*Log
	if len(live) < size {
		if err := tx.Order("logs.id desc").Limit(size - len(live)).Offset(offset).Find(&rows).Error; err != nil {
			return nil, 0, err
		}
	}
	if len(live) == 0 {
		return rows, total, nil
	}
	return append(live, rows...), total, nil
}

func GetUserLogs(userId int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, filter UsageLogFilter) (logs []*Log, total int64, err error) {
	if userId <= 0 {
		return nil, 0, errors.New("invalid usage log user")
	}
	tx := filterUsageLogType(LOG_DB.Where("logs.user_id = ?", userId), logType)

	if modelName != "" {
		modelNamePattern, err := sanitizeLikePattern(modelName)
		if err != nil {
			return nil, 0, err
		}
		tx = tx.Where("logs.model_name LIKE ? ESCAPE '!'", modelNamePattern)
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	tx, err = filter.apply(tx)
	if err != nil {
		return nil, 0, err
	}
	logs, total, err = (liveLogQuery{UsageLogFilter: filter, owner: userId, start: startTimestamp, end: endTimestamp, model: modelName, token: tokenName, group: group, request: requestId}).list(tx, logType, startIdx, num)
	if err != nil {
		common.SysError("failed to search user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	if err = fillLogUserProfiles(logs); err != nil {
		return nil, 0, err
	}
	hideAdminChannelDetails(logs)
	return logs, total, err
}

type LogUserProfile struct {
	ID          int
	Username    string
	DisplayName string
	QQId        string `gorm:"column:qq_id"`
}

// Read current profiles from the main DB even when logs are stored separately.
func GetLogUserProfiles(ids []int) (map[int]LogUserProfile, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var profiles []LogUserProfile
	if err := DB.Model(&User{}).Select("id, username, display_name, qq_id").Where("id IN ?", ids).Find(&profiles).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]LogUserProfile, len(profiles))
	for _, profile := range profiles {
		byID[profile.ID] = profile
	}
	return byID, nil
}

func fillLogUserProfiles(logs []*Log) error {
	userIds := types.NewSet[int]()
	for _, log := range logs {
		if log.UserId > 0 {
			userIds.Add(log.UserId)
		}
	}
	profiles, err := GetLogUserProfiles(userIds.Items())
	if err != nil {
		return err
	}
	for _, log := range logs {
		profile := profiles[log.UserId]
		log.DisplayName = profile.DisplayName
		log.QQId = profile.QQId
	}
	return nil
}

type Stat struct {
	Quota               money.USD `json:"quota"`
	Rpm                 int       `json:"rpm"`
	Tpm                 int       `json:"tpm"`
	Concurrency         int       `json:"concurrency"`
	PromptTokens        int       `json:"prompt_tokens"`
	CompletionTokens    int       `json:"completion_tokens"`
	CacheTokens         int       `json:"cache_tokens"`
	CacheCreationTokens int       `json:"cache_creation_tokens"`
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, channel int, group string, filter UsageLogFilter) (stat Stat, err error) {
	base := LOG_DB.Table("logs")
	if tokenName != "" {
		base = base.Where("token_name = ?", tokenName)
	}
	if modelName != "" {
		modelNamePattern, err := sanitizeLikePattern(modelName)
		if err != nil {
			return stat, err
		}
		base = base.Where("model_name LIKE ? ESCAPE '!'", modelNamePattern)
	}
	if channel != 0 {
		base = base.Where("channel_id = ?", channel)
	}
	if group != "" {
		base = base.Where(logGroupCol+" = ?", group)
	}
	base, err = filter.apply(base)
	if err != nil {
		return stat, err
	}

	// Branch before applying the independent time windows and log types.
	base = base.Session(&gorm.Session{})
	tx := base.Where("type = ?", LogTypeConsume).
		Select("sum(quota) quota, sum(prompt_tokens) prompt_tokens, sum(completion_tokens) completion_tokens, sum(cache_tokens) cache_tokens, sum(cache_creation_tokens) cache_creation_tokens")
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	rpmTpmQuery := base.Where("type = ?", LogTypeConsume).
		Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix()).
		Select("count(*) rpm, sum(prompt_tokens) + sum(completion_tokens) tpm")

	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	if err := rpmTpmQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}

	// Like RPM/TPM, concurrency ignores the history type and date range.
	// Unlike those rates, it includes requests running for more than a minute.
	q := liveLogQuery{
		UsageLogFilter: filter, owner: filter.UserID, channel: channel,
		model: modelName, token: tokenName, group: group, request: filter.RequestID,
	}
	stat.Concurrency, err = q.pendingCount(base)
	if err != nil {
		common.SysError("failed to query log concurrency: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	return stat, nil
}

func (q liveLogQuery) pendingCount(base *gorm.DB) (int, error) {
	pending := base.Where("type = ?", LogTypePending)
	if q.request != "" {
		pending = pending.Where("request_id = ?", q.request)
	}
	var local int64
	if err := pending.Model(&Log{}).Count(&local).Error; err != nil {
		return 0, err
	}
	// Use the filtered total, not the returned slice. A zero-sized Redis range
	// can omit LIMIT, so bound the snapshot read to a single row.
	_, live := q.page(LogTypePending, 0, 1)
	return int(local) + live, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("ifnull(sum(prompt_tokens),0) + ifnull(sum(completion_tokens),0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func DeleteOldLog(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	return deleteHistory(ctx, targetTimestamp, limit, false)
}
