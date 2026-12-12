package model

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/tidwall/sjson"
)

const (
	relayPrefix = "new-api:{relay}:"
	relayEvents = relayPrefix + "events"
	relayLive   = relayPrefix + "live"
	relayLeases = relayPrefix + "leases"
	relayAll    = relayPrefix + "all"
	relayQueued = relayPrefix + "queued"
)

//go:embed relay_admission.lua
var admissionLua string
var admissionScript = redis.NewScript(admissionLua)
var runningRelays sync.Map // internal id -> immutable relayLease for heartbeat

type relayLease struct {
	id, uid, group string
	channelID      int
	groupChannel   bool
	distributed    bool
	tracked        bool
}

func redisRelays() bool { return common.RedisEnabled && common.RDB != nil }

func newRelayLease(userID int) relayLease {
	uid := strconv.Itoa(userID)
	return relayLease{id: uid + ":" + uuid.NewString(), uid: uid, distributed: redisRelays()}
}

func (l relayLease) keys() []string {
	return []string{relayEvents, relayLive, relayLeases, relayAll, relayPrefix + "own:" + l.uid, relayQueued, relayPrefix + "sequence"}
}

func relayGroupScope(group string) string { return relayPrefix + "group:" + group }

func (l relayLease) channelScope() string {
	if l.groupChannel {
		// Only explicit caps get an independent pool. Unset rows still share the channel.
		return relayPrefix + "group-channel:" + strconv.Itoa(l.channelID) + ":" + l.group
	}
	return relayPrefix + "channel:" + strconv.Itoa(l.channelID)
}

func (l relayLease) scopes() [3]string {
	return [3]string{relayGroupScope(l.group), relayPrefix + "user:" + l.uid, l.channelScope()}
}

func (l relayLease) args(action, body string) []interface{} {
	scopes := l.scopes()
	return []interface{}{action, l.id, l.uid, scopes[0], scopes[1], scopes[2], body}
}

// Only a single process participates when Redis is not configured. A waiter
// counts toward all enabled caps but only holds priority on the blocking scope.
type localScope struct {
	running map[string]bool
	waiting map[string]uint64
}

var localRelays = struct {
	sync.Mutex
	ticket uint64
	scopes map[string]*localScope
}{scopes: make(map[string]*localScope)}

func (l relayLease) releaseLocalLocked() {
	for _, key := range l.scopes() {
		if s := localRelays.scopes[key]; s != nil {
			delete(s.running, l.id)
			delete(s.waiting, l.id)
			if len(s.running)+len(s.waiting) == 0 {
				delete(localRelays.scopes, key)
			}
		}
	}
}

func (l relayLease) tryLocal(limits [3]int, previous *relayLease) int {
	localRelays.Lock()
	defer localRelays.Unlock()
	if previous != nil {
		previous.releaseLocalLocked()
	}
	keys := l.scopes()
	blocked := -1
	for i, key := range keys {
		s := localRelays.scopes[key]
		if limits[i] == 0 || s == nil || s.running[l.id] {
			continue
		}
		ticket, exists := s.waiting[l.id]
		if !exists && len(s.running)+len(s.waiting) >= 2*limits[i] {
			return -1 - i
		}
		ahead := len(s.running)
		for _, t := range s.waiting {
			if t != 0 && (ticket == 0 || t < ticket) {
				ahead++
			}
		}
		if ahead >= limits[i] {
			blocked = i
		}
	}
	for i, key := range keys {
		// Health reports running requests even when only the channel is capped.
		if limits[i] == 0 && (i != 0 || blocked != -1) {
			continue
		}
		s := localRelays.scopes[key]
		if s == nil {
			s = &localScope{running: make(map[string]bool), waiting: make(map[string]uint64)}
			localRelays.scopes[key] = s
		}
		if blocked == -1 {
			delete(s.waiting, l.id)
			s.running[l.id] = true
		} else if blocked != i {
			s.waiting[l.id] = 0
		} else if s.waiting[l.id] == 0 {
			localRelays.ticket++
			s.waiting[l.id] = localRelays.ticket
		}
	}
	if blocked >= 0 {
		return 0
	}
	return 1
}

type relayQueueInterval struct {
	StartAt time.Time `json:"start_at"`
	EndAt   time.Time `json:"end_at,omitzero"`
}

func (p *pendingUsageLog) addQueueTiming(log *Log) {
	intervals, elapsed := p.queueIntervals, p.waited
	if !p.queuedAt.IsZero() {
		// Redis publishes this candidate snapshot only if admission succeeds.
		// A local queued snapshot, by contrast, has no end time yet.
		interval := relayQueueInterval{StartAt: p.queuedAt}
		if log.Status != "queued" {
			interval.EndAt = time.Now()
			elapsed += interval.EndAt.Sub(interval.StartAt)
		}
		intervals = append(intervals, interval)
	}
	if elapsed > 0 {
		log.Other, _ = sjson.Set(log.Other, "concurrency_queue_ms", max(int64(1), elapsed.Milliseconds()))
	}
	if len(intervals) > 0 {
		if data, err := common.Marshal(intervals); err == nil {
			log.Other, _ = sjson.SetRaw(log.Other, "concurrency_queue_intervals", string(data))
		}
	}
}

// Resolve the override only once the actual billing group is known, including auto routes.
func (channel *Channel) SetConcurrencyContext(c *gin.Context) {
	common.SetContextKey(c, constant.ContextKeyChannelConcurrency, channel.ConcurrencyLimit)
	common.SetContextKey(c, constant.ContextKeyChannelGroupOverrides, channel.GroupOverrides)
}

func (l *relayLease) resolveChannelLimit(inherited int, channelLimit *int, overrides GroupChannelOverrides) int {
	override := overrides[l.group].ConcurrencyLimit
	l.groupChannel = override != nil
	if l.channelID <= 0 {
		return 0 // Never pool unrelated requests under channel 0.
	}
	if override != nil {
		return *override
	}
	if channelLimit != nil && *channelLimit >= 0 {
		return *channelLimit
	}
	return inherited
}

func (p *pendingUsageLog) admit(c *gin.Context, channelLimit *int, overrides GroupChannelOverrides, previous *relayLease) (apiErr *types.NewAPIError) {
	ctx := c.Request.Context()
	l := p.lease
	l.group, l.channelID = p.log.Group, p.log.ChannelId
	gl, ul, cl := setting.RelayConcurrencyLimits(l.group, p.log.UserId, l.channelID)
	if userLimit, _ := common.GetContextKeyType[*int](c, constant.ContextKeyUserConcurrency); userLimit != nil && *userLimit >= 0 {
		ul = *userLimit
	}
	cl = l.resolveChannelLimit(cl, channelLimit, overrides)
	if l.distributed && !p.record && !l.tracked && gl == 0 && ul == 0 && cl == 0 {
		// Keep the route for a potential retry on a limited channel, but do
		// not require Redis when both logging and all limits are disabled.
		p.lease = l
		return nil
	}
	l.tracked = true
	defer func() {
		if !p.queuedAt.IsZero() {
			end := time.Now()
			p.waited += end.Sub(p.queuedAt)
			if p.record {
				p.queueIntervals = append(p.queueIntervals, relayQueueInterval{StartAt: p.queuedAt, EndAt: end})
			}
			p.queuedAt = time.Time{}
		}
		if apiErr == nil {
			p.saveLocalSnapshot("in_progress")
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
		}
		p.lease = l
		var result int
		if l.distributed {
			body, oldGroup, oldChannel := "", "", ""
			if p.record {
				snapshot := p.log
				p.addQueueTiming(&snapshot)
				encoded, _ := common.Marshal(snapshot)
				body = string(encoded)
			}
			if previous != nil {
				old := previous.scopes()
				oldGroup, oldChannel = old[0], old[2]
			}
			args := append(l.args("admit", body), gl, ul, cl, oldGroup, oldChannel, time.Now().UnixMilli(), p.log.CreatedAt)
			cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			code, err := admissionScript.Run(cmdCtx, common.RDB, l.keys(), args...).Int()
			cancel()
			if err != nil {
				common.SysError("relay admission: " + err.Error())
				if ctx.Err() != nil {
					return types.NewErrorWithStatusCode(ctx.Err(), types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
				}
				return types.NewErrorWithStatusCode(errors.New("relay admission unavailable"), types.ErrorCodeRelayConcurrency, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
			}
			result = code
		} else {
			result = l.tryLocal([3]int{gl, ul, cl}, previous)
		}
		previous = nil
		switch result {
		case 1:
			if l.distributed {
				runningRelays.Store(l.id, l)
			}
			return nil
		case -1, -2, -3:
			msg := fmt.Sprintf("用户并发限制达到上限%d/%d", ul, ul)
			if result == -1 {
				msg = fmt.Sprintf("“%s”分组并发达到限制上限%d/%d", l.group, gl, gl)
			} else if result == -3 {
				msg = fmt.Sprintf("渠道并发限制达到上限%d/%d", cl, cl)
			}
			return types.NewErrorWithStatusCode(errors.New(msg), types.ErrorCodeRelayConcurrency, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
		}
		if p.queuedAt.IsZero() {
			p.queuedAt = time.Now()
			p.saveLocalSnapshot("queued")
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func resolvedLogGroup(c *gin.Context, info *relaycommon.RelayInfo) string {
	if group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); group != "" {
		return group
	}
	return info.UsingGroup
}

// A retry can change the channel even when the routed group stays the same.
func RebindRelayRoute(c *gin.Context, info *relaycommon.RelayInfo, channel *Channel) *types.NewAPIError {
	p := pendingLog(c)
	if p == nil || p.finished || (p.lease.group == info.UsingGroup && p.lease.channelID == channel.Id) {
		return nil
	}
	old := p.lease
	p.log.Group, p.log.ChannelId = info.UsingGroup, channel.Id
	if p.record {
		p.log.refreshRouteTrace(c)
	}
	return p.admit(c, channel.ConcurrencyLimit, channel.GroupOverrides, &old)
}

func (p *pendingUsageLog) release(log *Log) error {
	l := p.lease
	if !l.tracked && !p.record {
		return nil
	}
	if !l.distributed {
		localRelays.Lock()
		l.releaseLocalLocked()
		localRelays.Unlock()
		return nil
	}
	last, hadLease := runningRelays.LoadAndDelete(l.id)
	body := ""
	if log != nil && p.record {
		encoded, _ := common.Marshal(relayLogEvent{Log: *log, Window: log.UpstreamWindow})
		body = string(encoded)
	}
	// Cleanup must survive client cancellation.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := l.args("finish", body)
	// A cancelled retry may not know whether Redis executed its rebind.
	if hadLease && last.(relayLease) != l {
		old := last.(relayLease).scopes()
		args = append(args, old[0], old[2])
	}
	err := admissionScript.Run(ctx, common.RDB, l.keys(), args...).Err()
	if err != nil && body != "" {
		common.SysError("relay finish event failed; persisting directly: " + err.Error())
		log.LifecycleID = &l.id
		return persistRelayLogs([]*Log{log}, false)
	}
	return err
}
