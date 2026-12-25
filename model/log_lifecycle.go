package model

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/internal/admission"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gorm.io/gorm"
)

const pendingLogContextKey = "pending_usage_log"

const (
	logUserInterrupted    = "user_interrupted"
	logRateLimited        = "rate_limited"
	logStreamInterrupted  = "stream_interrupted"
	relayShutdownReason   = "Request interrupted by server shutdown"
	leaseExpiredReason    = "Request worker stopped reporting progress"
	upstreamHTTP2Failure  = "Upstream HTTP/2 stream failed"
	upstreamStreamFailure = "Upstream response stream was interrupted"
)

func isUpstreamStreamInterruption(content string) bool {
	msg, ok := strings.CutPrefix(content, "status_code=502,")
	return ok && isUpstreamInterruptedMessage(msg)
}

func isUpstreamInterruptedMessage(msg string) bool {
	msg, _, _ = strings.Cut(msg, " (request id: ")
	msg = strings.TrimSpace(msg)
	return strings.EqualFold(msg, upstreamHTTP2Failure) || strings.EqualFold(msg, upstreamStreamFailure)
}

func RelayInterruptionStatus(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) string {
	if apiErr != nil && errors.Is(apiErr, errRelayShutdown) {
		return "interrupted"
	}
	if apiErr != nil && (apiErr.StatusCode == http.StatusBadGateway || apiErr.UpstreamStatusCode == http.StatusBadGateway) &&
		(isUpstreamInterruptedMessage(apiErr.Error()) || isUpstreamInterruptedMessage(apiErr.ToOpenAIError().Message)) {
		return logStreamInterrupted
	}
	if info != nil && info.StreamStatus != nil {
		ss := info.StreamStatus
		switch ss.EndReason {
		case relaycommon.StreamEndReasonClientGone:
			if !errors.Is(ss.EndError, context.DeadlineExceeded) {
				return logUserInterrupted
			}
			return logStreamInterrupted
		case relaycommon.StreamEndReasonUpstreamDisconnect, relaycommon.StreamEndReasonScannerErr,
			relaycommon.StreamEndReasonTimeout, relaycommon.StreamEndReasonPingFail:
			return logStreamInterrupted
		}
		if apiErr == nil && (!ss.IsNormalEnd() || ss.HasErrors()) {
			return logStreamInterrupted
		}
	}
	if (info == nil || info.ClientWs == nil) && c != nil && c.Request != nil && c.Request.Context().Err() == context.Canceled &&
		(apiErr == nil || errors.Is(apiErr, context.Canceled) || apiErr.GetErrorCode() == types.ErrorCodeDoRequestFailed) {
		return logUserInterrupted
	}
	return ""
}

// Both dashboards and routing failure counters sample the same eligible attempts.
func SkipRelayHealthStats(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) bool {
	return apiErr.IsRateLimited() || RelayInterruptionStatus(c, info, apiErr) != ""
}

func (log *Log) classifyInterruption() {
	switch log.Type {
	case LogTypeInterrupted, LogTypeError:
		if isUpstreamStreamInterruption(log.Content) {
			log.Status = logStreamInterrupted
		}
		switch log.Status {
		case "interrupted", logUserInterrupted, logStreamInterrupted:
			log.Type = LogTypeInterrupted
		default:
			if log.Content == "status_code=429" || strings.HasPrefix(log.Content, "status_code=429,") {
				log.Type, log.Status = LogTypeRateLimited, logRateLimited
			}
		}
	case LogTypeConsume:
		stream := gjson.Get(log.Other, "stream_status")
		if stream.Get("end_reason").String() == string(relaycommon.StreamEndReasonClientGone) &&
			stream.Get("end_error").String() != context.DeadlineExceeded.Error() {
			log.Status = logUserInterrupted
		} else if stream.Get("status").String() == "error" {
			log.Status = logStreamInterrupted
		}
	}
}

// Classify historical rows and retry attempts from their recorded evidence.
// Retry failures describe individual channels, even when the request succeeded.
func (log *Log) AfterFind(_ *gorm.DB) error {
	if log.Type == LogTypeError || log.Status == "" || log.Status == "interrupted" {
		log.classifyInterruption()
	}
	if !strings.Contains(log.Other, `"retry_errors"`) {
		return nil
	}
	for i, attempt := range gjson.Get(log.Other, "admin_info.retry_errors").Array() {
		if attempt.Get("status").Exists() {
			continue
		}
		legacy := Log{Type: LogTypeError, Content: attempt.Get("message").String()}
		legacy.classifyInterruption()
		if legacy.Status == "" {
			continue
		}
		path := "admin_info.retry_errors." + strconv.Itoa(i) + ".status"
		other, err := sjson.Set(log.Other, path, legacy.Status)
		if err != nil {
			return err
		}
		log.Other = other
	}
	return nil
}

// Each request (or WebSocket round) owns one lease, even with logging disabled.
type pendingUsageLog struct {
	admission.Session[relayLease]
	record    bool
	log       Log
	accounted bool

	attempts  []map[string]interface{}
	lastError *Log
}

var activeUsageLogs sync.Map // log ID -> user ID; only IDs are retained for leases

func pendingLog(c *gin.Context) *pendingUsageLog {
	if c == nil {
		return nil
	}
	value, _ := c.Get(pendingLogContextKey)
	pending, _ := value.(*pendingUsageLog)
	return pending
}

func requestLog(c *gin.Context, info *relaycommon.RelayInfo, group string, other map[string]interface{}) Log {
	now := time.Now().Unix()
	log := Log{
		UserId: info.UserId, Username: c.GetString("username"),
		TokenId: info.TokenId, TokenName: c.GetString("token_name"),
		ModelName: info.OriginModelName, Group: group,
		CreatedAt: now, HeartbeatAt: now, Type: LogTypePending, Status: "in_progress",
		RequestId: info.RequestId, IsStream: info.IsStream, Ip: relayClientIP(c),
		Other: common.MapToJsonStr(appendRequestLogInfo(c, other)),
	}
	if !info.StartTime.IsZero() {
		log.CreatedAt = info.StartTime.Unix()
	}
	if info.ChannelMeta != nil && info.ChannelId > 0 {
		log.ChannelId = info.ChannelId
	} else {
		log.ChannelId = c.GetInt("channel_id")
	}
	return log
}

func BeginRequestLog(c *gin.Context, info *relaycommon.RelayInfo, other map[string]interface{}) *types.NewAPIError {
	if c == nil || c.Request == nil || info == nil || info.IsCountTokens || info.ResponsesWebSocketWarmup {
		return nil
	}
	group := resolvedLogGroup(c, info)
	record := common.LogConsumeEnabled && LOG_DB != nil
	channelLimit, _ := common.GetContextKeyType[*int](c, constant.ContextKeyChannelConcurrency)
	log := requestLog(c, info, group, other)
	accountID := common.GetContextKeyInt(c, constant.ContextKeyChannelOpenAIAccountID)
	// The first WebSocket round adopts the placeholder created before dialing
	// the upstream. Later rounds create their own rows after the previous one ends.
	if pending := pendingLog(c); pending != nil && !pending.Finished() {
		reserved := pending.Reserved
		if reserved {
			pending.Reserved = false
			pending.record = record
		} else {
			log.Id, log.CreatedAt = pending.log.Id, pending.log.CreatedAt
		}
		pending.log = log
		if pending.Lease.group != group || pending.Lease.channelID != log.ChannelId || pending.Lease.accountID != accountID {
			old := pending.Lease
			return pending.admit(c, channelLimit, &old, accountID)
		}
		if reserved || pending.Lease.distributed {
			return pending.admit(c, channelLimit, nil, accountID)
		}
		pending.saveLocalSnapshot("in_progress")
		return nil
	}
	p := &pendingUsageLog{log: log, record: record, Session: admission.Session[relayLease]{Lease: newRelayLease(info.UserId)}}
	c.Set(pendingLogContextKey, p)
	return p.admit(c, channelLimit, nil, accountID)
}

func (p *pendingUsageLog) saveLocalSnapshot(status string) {
	if !p.record || p.Lease.distributed {
		return
	}
	relayAdmission.RLock()
	defer relayAdmission.RUnlock()
	if relayAdmission.stopping {
		return
	}
	log := p.log
	log.Status = status
	p.addQueueTiming(&log)
	if log.Id == 0 {
		if err := LOG_DB.Create(&log).Error; err != nil {
			common.SysError("failed to start usage log: " + err.Error())
			return
		}
		p.log.Id = log.Id
		activeUsageLogs.Store(log.Id, log.UserId)
	} else if err := LOG_DB.Model(&Log{}).Where("id = ? AND user_id = ?", log.Id, log.UserId).
		Select("request_id", "model_name", "group", "channel_id", "is_stream", "other", "status").Updates(&log).Error; err != nil {
		common.SysError("failed to update usage log: " + err.Error())
	}
	NotifyUsageLogChanged(log.UserId)
}

// Keep retries as details of the running request instead of completing it on
// the first failed channel. Bound retained errors for long failover chains.
func recordPendingLogAttempt(c *gin.Context, log *Log) bool {
	pending := pendingLog(c)
	if pending == nil || !pending.record || pending.Finished() || pending.log.UserId != log.UserId {
		return false
	}
	pending.lastError = log
	if len(pending.attempts) < 20 {
		attempt := map[string]interface{}{
			"channel": log.ChannelId, "message": log.Content, "created_at": log.CreatedAt,
		}
		if log.Status != "" {
			attempt["status"] = log.Status
		}
		pending.attempts = append(pending.attempts, attempt)
	}
	return true
}

func appendPendingAttempts(pending *pendingUsageLog, log *Log) {
	if len(pending.attempts) == 0 {
		return
	}
	other := make(map[string]interface{})
	_ = common.UnmarshalJsonStr(log.Other, &other)
	if other == nil {
		other = make(map[string]interface{})
	}
	admin, _ := other["admin_info"].(map[string]interface{})
	if admin == nil {
		admin = make(map[string]interface{})
	}
	admin["retry_errors"] = pending.attempts
	other["admin_info"] = admin
	log.Other = common.MapToJsonStr(other)
}

func completePendingLog(c *gin.Context, log *Log) (bool, error) {
	pending := pendingLog(c)
	if pending == nil || pending.log.UserId != log.UserId || pending.log.RequestId != log.RequestId {
		return false, nil
	}
	if !pending.Finish() {
		return true, nil
	}
	log.Id = pending.log.Id
	log.CreatedAt = pending.log.CreatedAt
	log.FinishedAt = time.Now().Unix()
	log.HeartbeatAt = 0
	if log.Status == "" {
		log.Status = "completed"
	}
	appendPendingAttempts(pending, log)
	pending.addQueueTiming(log)
	if err := pending.release(log); err != nil {
		return true, err
	}
	if pending.Lease.distributed || !pending.record {
		return true, nil
	}
	if log.Id == 0 {
		return true, LOG_DB.Create(log).Error
	}
	// Select all writable fields so explicit zero usage/false values replace
	// the placeholder. A late completion may repair an expired lease.
	err := LOG_DB.Model(&Log{}).Where("id = ? AND user_id = ?", log.Id, log.UserId).
		Select("*").Omit("id", "channel_name", "qq_id").Updates(log).Error
	activeUsageLogs.Delete(log.Id)
	return true, err
}

// FinishRequestLog is the deferred fallback for early failures, disconnects and
// panics. Normal consumption already replaced the placeholder during settlement.
func FinishRequestLog(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	pending := pendingLog(c)
	if pending == nil || pending.Finished() || info == nil || pending.log.RequestId != info.RequestId {
		return
	}
	// A failed initial reservation has no live snapshot. Preserve the terminal
	// rejection just like a normal admission failure, without logging each probe.
	if pending.Reserved && apiErr != nil && common.LogConsumeEnabled && LOG_DB != nil {
		pending.record = true
		pending.log = requestLog(c, info, pending.Lease.group, nil)
	}
	log := pending.log
	if pending.lastError != nil {
		log = *pending.lastError
	}
	log.RequestId = info.RequestId
	if apiErr != nil && apiErr.GetErrorCode() == types.ErrorCodeGetChannelFailed && info.LastError != nil &&
		SkipRelayHealthStats(c, info, info.LastError) {
		apiErr = info.LastError
	}
	log.Type = LogTypeError
	log.Status = "interrupted"
	log.Content = "Request interrupted before completion"
	if apiErr != nil {
		log.Status = "failed"
		log.Content = apiErr.MaskSensitiveErrorWithStatusCode()
	}
	if apiErr.IsRateLimited() {
		log.Type, log.Status = LogTypeRateLimited, logRateLimited
	} else if status := RelayInterruptionStatus(c, info, apiErr); status != "" {
		log.Status = status
		if errors.Is(apiErr, errRelayShutdown) {
			log.Content = relayShutdownReason
		}
	}
	log.classifyInterruption()
	if apiErr == nil {
		switch log.Status {
		case logUserInterrupted:
			log.Content = "Client disconnected before completion"
		case logStreamInterrupted:
			log.Content = "Upstream stream disconnected before completion"
		}
	}
	if pending.Lease.channelID > 0 {
		// On a rejected retry ChannelMeta still points at the preceding attempt.
		log.ChannelId = pending.Lease.channelID
	} else if info.ChannelMeta != nil {
		log.ChannelId = info.ChannelId
	}
	log.setUpstreamAccount(info)
	log.Group = pending.Lease.group
	log.refreshRouteTrace(c)
	log.UseTime = int(time.Since(info.StartTime).Seconds())
	if _, err := completePendingLog(c, &log); err != nil {
		common.SysError("failed to finish usage log: " + err.Error())
	} else if !pending.Lease.distributed && pending.record {
		NotifyUsageLogChanged(log.UserId)
	}
}

// Non-billable task submissions can finish successfully without ever calling
// RecordConsumeLog. Remove their temporary row instead of reporting a failure.
func DiscardRequestLog(c *gin.Context, info *relaycommon.RelayInfo) {
	pending := pendingLog(c)
	if pending == nil || pending.Finished() || info == nil || pending.log.RequestId != info.RequestId {
		return
	}
	if !pending.Finish() {
		return
	}
	if err := pending.release(nil); err != nil {
		common.SysError("failed to release relay: " + err.Error())
	}
	if pending.Lease.distributed || !pending.record {
		return
	}
	if err := LOG_DB.Where("id = ? AND user_id = ? AND type = ?", pending.log.Id, pending.log.UserId, LogTypePending).
		Delete(&Log{}).Error; err != nil {
		common.SysError("failed to remove non-billable usage placeholder: " + err.Error())
		return
	}
	activeUsageLogs.Delete(pending.log.Id)
	NotifyUsageLogChanged(pending.log.UserId)
}

func activeUsageLogIDs() []int {
	ids := make([]int, 0)
	activeUsageLogs.Range(func(key, _ interface{}) bool {
		ids = append(ids, key.(int))
		return true
	})
	return ids
}

func interruptUsageLogs(tx *gorm.DB, now int64, reason string) error {
	return tx.Model(&Log{}).Where("type = ?", LogTypePending).
		Updates(map[string]interface{}{
			"type": LogTypeInterrupted, "status": "interrupted", "finished_at": now,
			"content": reason, "heartbeat_at": 0,
		}).Error
}

func maintainUsageLogLeases(now int64) error {
	ids := activeUsageLogIDs()
	// Keep each statement below SQLite's parameter limit.
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		if err := LOG_DB.Model(&Log{}).Where("id IN ? AND type = ?", ids[start:end], LogTypePending).
			Update("heartbeat_at", now).Error; err != nil {
			return err
		}
	}
	// Shared leases also cover requests on other nodes. Never clear every
	// pending row on startup, which would interrupt healthy nodes' requests.
	return interruptUsageLogs(LOG_DB.Where("heartbeat_at < ?", now-120), now, leaseExpiredReason)
}

// ShutdownRelayRequests runs only when this process is exiting. Other nodes
// can share both stores, so only touch IDs registered by this process.
func ShutdownRelayRequests(ctx context.Context) error {
	relayAdmission.Lock()
	relayAdmission.stopping = true
	relayAdmission.Unlock()

	if redisRelays() {
		if err := updateOwnedRelayLeases(ctx, "interrupt"); err != nil {
			return err
		}
		runningRelays.Clear()
		return nil
	}

	localRelays.Lock()
	clear(localRelays.scopes)
	localRelays.Unlock()
	now := time.Now().Unix()
	ids := activeUsageLogIDs()
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		if err := interruptUsageLogs(LOG_DB.WithContext(ctx).Where("id IN ?", ids[start:end]), now, relayShutdownReason); err != nil {
			return err
		}
	}
	activeUsageLogs.Clear()
	return nil
}

func StartUsageLogMaintenance(jobs *common.Scheduler) {
	ctx := jobs.Context
	if redisRelays() {
		startRelayWorkers(jobs)
	}
	jobs.Go(func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := maintainUsageLogLeases(time.Now().Unix()); err != nil {
					common.SysError("usage log lease maintenance failed: " + err.Error())
				}
			}
		}
	})
	startUsageLogNotifications(jobs)
}

// Background image transports have no inbound network peer.
func relayClientIP(c *gin.Context) string {
	if c.Request == nil || c.Request.RemoteAddr == "" {
		return ""
	}
	return c.ClientIP()
}
