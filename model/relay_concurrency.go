package model

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math/rand/v2"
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

const relayWakeTopic = relayPrefix + "wake"

var relayWaiters sync.Map // lease ID -> buffered notification; Lua still decides admission

func wakeRelay(id string) {
	if ch, ok := relayWaiters.Load(id); ok {
		select {
		case ch.(chan struct{}) <- struct{}{}:
		default:
		}
	}
}

func listenRelayWakes(ctx context.Context) {
	sub := common.RDB.Subscribe(ctx, relayWakeTopic)
	defer sub.Close()
	messages := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-messages:
			if !ok {
				return
			}
			wakeRelay(msg.Payload)
		}
	}
}

var runningRelays sync.Map // internal id -> this process's running or queued Redis lease

// Stop new admissions before taking the shutdown snapshot. Only hold a read
// lock for one transition, never while waiting in a queue or calling upstream.
var relayAdmission struct {
	sync.RWMutex
	stopping bool
}

var errRelayShutdown = errors.New("relay server is shutting down")

type relayLease struct {
	id, uid, group       string
	channelID, accountID int
	distributed          bool
	tracked              bool
	uncertainOld         *relayLease // Only set if Redis didn't acknowledge a rebind.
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

func relayChannelScope(id int) string { return relayPrefix + "channel:" + strconv.Itoa(id) }

func (l relayLease) accountScope() string {
	if l.accountID <= 0 {
		return ""
	}
	return relayPrefix + "openai:" + strconv.Itoa(l.accountID)
}

func (l relayLease) scopes() []string {
	keys := []string{relayGroupScope(l.group), relayPrefix + "user:" + l.uid, relayChannelScope(l.channelID)}
	if l.accountID > 0 {
		keys = append(keys, l.accountScope())
	}
	return keys
}

func (l relayLease) args(action, body string) []interface{} {
	scopes := l.scopes()
	args := []interface{}{action, l.id, l.uid, scopes[0], scopes[1], scopes[2], body, l.accountScope()}
	if l.uncertainOld != nil && (action == "finish" || action == "interrupt") {
		old := l.uncertainOld.scopes()
		args = append(args, old[0], old[2], l.uncertainOld.accountScope())
	}
	return args
}

type relayLimits struct {
	caps  [4]int // group, user, channel, local OAuth account
	queue int
}

// A waiter has the same ticket in every scope. This counts requests waiting
// elsewhere without letting two queues order the same requests differently.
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
			if len(s.waiting) > 0 {
				var head string
				var first uint64
				for id, ticket := range s.waiting {
					if head == "" || ticket < first {
						head, first = id, ticket
					}
				}
				wakeRelay(head)
			}
			if len(s.running)+len(s.waiting) == 0 {
				delete(localRelays.scopes, key)
			}
		}
	}
}

func (l relayLease) tryLocal(limits relayLimits, previous *relayLease, skipQueue bool) int {
	localRelays.Lock()
	defer localRelays.Unlock()
	if previous != nil {
		previous.releaseLocalLocked()
	}
	keys := l.scopes()
	waiting := false
	var ticket uint64
	for i, key := range keys {
		s := localRelays.scopes[key]
		limit := limits.caps[i]
		if limit == 0 || s == nil || s.running[l.id] {
			continue
		}
		used := len(s.running) + len(s.waiting)
		ahead := used
		if current, exists := s.waiting[l.id]; exists {
			ticket = current
			ahead = len(s.running)
			for _, t := range s.waiting {
				if t < current {
					ahead++
				}
			}
		} else if used >= limit+limits.queue {
			return -1 - i
		}
		if i >= 2 && skipQueue && used >= limit {
			// No partial reservation. Encode queue depth to break second-pass ties.
			return -5 - (used - limit)
		}
		if ahead >= limit {
			waiting = true
		}
	}
	if waiting && ticket == 0 {
		localRelays.ticket++
		ticket = localRelays.ticket
	}
	for i, key := range keys {
		// Health counts channel occupancy even on unlimited channels.
		if limits.caps[i] == 0 && (i != 2 || l.channelID <= 0) {
			continue
		}
		s := localRelays.scopes[key]
		if s == nil {
			s = &localScope{running: make(map[string]bool), waiting: make(map[string]uint64)}
			localRelays.scopes[key] = s
		}
		if waiting {
			s.waiting[l.id] = ticket
		} else {
			delete(s.waiting, l.id)
			s.running[l.id] = true
		}
	}
	if waiting {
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

func (channel *Channel) SetConcurrencyContext(c *gin.Context) {
	common.SetContextKey(c, constant.ContextKeyChannelConcurrency, channel.ConcurrencyLimit)
}

func resolveConcurrencyLimit(inherited int, override *int) int {
	if override != nil && *override >= 0 {
		return *override
	}
	return inherited
}

func (user *User) EffectiveConcurrencyLimit() int {
	_, inherited, _ := setting.RelayConcurrencyLimits("", user.Id, 0)
	return resolveConcurrencyLimit(inherited, user.ConcurrencyLimit)
}

func resolveChannelLimit(id, inherited int, channelLimit *int) int {
	if id <= 0 {
		return 0 // Never pool unrelated requests under channel 0.
	}
	return resolveConcurrencyLimit(inherited, channelLimit)
}

// Separate from the negative overflow depth codes.
const accountQueueFull = -4

// All routes for an account use the same ceiling, including group overrides.
// Inherit the smallest positive channel limit unless an account override exists.
func openAIAccountLimit(id int) (int, error) {
	if id <= 0 {
		return 0, nil
	}
	var a OpenAIAccount
	if err := DB.Select("concurrency_limit").First(&a, "id = ?", id).Error; err != nil {
		return 0, err
	}
	if a.ConcurrencyLimit != nil && *a.ConcurrencyLimit >= 0 {
		return *a.ConcurrencyLimit, nil
	}
	var channels []Channel
	if err := DB.Select("id", "concurrency_limit").Where("openai_account_id = ? AND status = ?", id, common.ChannelStatusEnabled).Find(&channels).Error; err != nil {
		return 0, err
	}
	limit := 0
	for _, ch := range channels {
		_, _, inherited := setting.RelayConcurrencyLimits("", 0, ch.Id)
		n := resolveChannelLimit(ch.Id, inherited, ch.ConcurrencyLimit)
		if n > 0 && (limit == 0 || n < limit) {
			limit = n
		}
	}
	return limit, nil
}

func (p *pendingUsageLog) limits(c *gin.Context, channelLimit *int) (relayLimits, *types.NewAPIError) {
	l := p.lease
	gl, ul, cl, queue := setting.RelayAdmissionLimits(l.group, p.log.UserId, l.channelID)
	userLimit, _ := common.GetContextKeyType[*int](c, constant.ContextKeyUserConcurrency)
	ul = resolveConcurrencyLimit(ul, userLimit)
	cl = resolveChannelLimit(l.channelID, cl, channelLimit)
	al, err := openAIAccountLimit(l.accountID)
	if err != nil {
		return relayLimits{}, types.NewErrorWithStatusCode(errors.New("OpenAI 账号并发配置不可用"), types.ErrorCodeRelayConcurrency, 503, types.ErrOptionWithSkipRetry())
	}
	return relayLimits{caps: [4]int{gl, ul, cl, al}, queue: queue}, nil
}

func concurrencyError(result int, group string, limits relayLimits) *types.NewAPIError {
	gl, ul, cl := limits.caps[0], limits.caps[1], limits.caps[2]
	msg := fmt.Sprintf("用户并发限制达到上限%d/%d", ul, ul)
	if result == -1 {
		msg = fmt.Sprintf("“%s”分组并发达到限制上限%d/%d", group, gl, gl)
	} else if result == accountQueueFull {
		msg = fmt.Sprintf("OpenAI 账号并发达到上限%d/%d", limits.caps[3], limits.caps[3])
	} else if result == -3 {
		msg = fmt.Sprintf("渠道并发限制达到上限%d/%d", cl, cl)
	}
	return types.NewErrorWithStatusCode(errors.New(msg), types.ErrorCodeRelayConcurrency, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
}

func (p *pendingUsageLog) tryAdmission(ctx context.Context, limits relayLimits, previous *relayLease, skipQueue bool) (int, *types.NewAPIError) {
	relayAdmission.RLock()
	defer relayAdmission.RUnlock()
	l := p.lease
	if ctx.Err() != nil || relayAdmission.stopping {
		if previous != nil {
			p.lease = *previous // The rebind never ran; release the old lease on exit.
		}
		if relayAdmission.stopping {
			return 0, types.NewErrorWithStatusCode(errRelayShutdown, types.ErrorCodeRelayConcurrency, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
		return 0, types.NewErrorWithStatusCode(ctx.Err(), types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
	}
	var result int
	if l.distributed {
		body, oldGroup, oldChannel, oldAccount := "", "", "", ""
		if p.record {
			snapshot := p.log
			p.addQueueTiming(&snapshot)
			encoded, _ := common.Marshal(snapshot)
			body = string(encoded)
		}
		if previous != nil {
			old := previous.scopes()
			oldGroup, oldChannel, oldAccount = old[0], old[2], previous.accountScope()
		}
		args := append(l.args("admit", body), limits.caps[0], limits.caps[1], limits.caps[2],
			oldGroup, oldChannel, time.Now().UnixMilli(), p.log.CreatedAt, skipQueue, limits.queue, limits.caps[3], oldAccount)
		cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		code, err := admissionScript.Run(cmdCtx, common.RDB, l.keys(), args...).Int()
		cancel()
		if err != nil {
			// Either route may own the slot if the response was lost.
			// Both normal completion and shutdown must release both routes.
			l.uncertainOld = previous
			p.lease = l
			runningRelays.Store(l.id, l)
			common.SysError("relay admission: " + err.Error())
			if ctx.Err() != nil {
				return 0, types.NewErrorWithStatusCode(ctx.Err(), types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
			}
			return 0, types.NewErrorWithStatusCode(errors.New("relay admission unavailable"), types.ErrorCodeRelayConcurrency, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
		if code >= 0 && p.queuedAt.IsZero() {
			// Include reservations and waiters, including a retry on a new route.
			runningRelays.Store(l.id, l)
		}
		result = code
	} else {
		result = l.tryLocal(limits, previous, skipQueue)
	}
	return result, nil
}

// Routing probes by actually taking the slot. The selected lease is
// adopted by BeginRequestLog, which publishes only the final route and waits
// on that same ticket. No slot or log is created for a skipped channel.
type RelayReservation struct {
	Accepted   bool
	QueueDepth int // -1 when even the queue is full
}

func ReserveRelayRoute(c *gin.Context, info *relaycommon.RelayInfo, group string, channelID int, limit *int, skipQueue bool, accountID ...int) (RelayReservation, *types.NewAPIError) {
	p := pendingLog(c)
	if p == nil || p.finished {
		p = &pendingUsageLog{lease: newRelayLease(info.UserId), reserved: true, log: Log{UserId: info.UserId, RequestId: info.RequestId}}
		c.Set(pendingLogContextKey, p)
	} else if !p.reserved || p.lease.tracked {
		return RelayReservation{}, types.NewError(errors.New("relay route already reserved"), types.ErrorCodeRelayConcurrency, types.ErrOptionWithSkipRetry())
	}
	// Register before the command: a lost Redis response must still be cleaned up.
	p.lease.group, p.lease.channelID, p.lease.tracked = group, channelID, true
	p.lease.accountID = 0
	if len(accountID) > 0 {
		p.lease.accountID = accountID[0]
	}
	limits, apiErr := p.limits(c, limit)
	if apiErr != nil {
		p.lease.tracked = false
		return RelayReservation{}, apiErr
	}
	result, err := p.tryAdmission(c.Request.Context(), limits, nil, skipQueue)
	if err != nil {
		return RelayReservation{}, err
	}
	if result < 0 {
		p.lease.tracked = false
		if result <= -5 {
			return RelayReservation{QueueDepth: -5 - result}, nil
		}
		if result == -3 || result == accountQueueFull {
			return RelayReservation{QueueDepth: -1}, concurrencyError(result, group, limits)
		}
		return RelayReservation{}, concurrencyError(result, group, limits)
	}
	return RelayReservation{Accepted: true}, nil
}

func (p *pendingUsageLog) admit(c *gin.Context, channelLimit *int, previous *relayLease, accountID int) (apiErr *types.NewAPIError) {
	ctx := c.Request.Context()
	l := p.lease
	l.group, l.channelID, l.accountID = p.log.Group, p.log.ChannelId, accountID
	p.lease = l
	limits, apiErr := p.limits(c, channelLimit)
	if apiErr != nil {
		if previous != nil {
			p.lease = *previous
		}
		return apiErr
	}
	if l.distributed && !p.record && !l.tracked && limits.caps == [4]int{} && l.channelID <= 0 {
		return nil
	}
	l.tracked = true
	p.lease = l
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
	var wake chan struct{}
	delay := 80 * time.Millisecond
	for {
		result, err := p.tryAdmission(ctx, limits, previous, false)
		if err != nil {
			return err
		}
		previous = nil
		switch result {
		case 1:
			return nil
		case -1, -2, -3, accountQueueFull:
			return concurrencyError(result, l.group, limits)
		}
		if p.queuedAt.IsZero() {
			p.queuedAt = time.Now()
			p.saveLocalSnapshot("queued")
		}
		if wake == nil {
			wake = make(chan struct{}, 1)
			relayWaiters.Store(l.id, wake)
			defer relayWaiters.Delete(l.id)
		}
		// Notifications are hints only. Jittered checks also renew wait
		// leases and recover from dropped notifications or crashed peers.
		timer := time.NewTimer(delay + rand.N(delay/4))
		select {
		case <-ctx.Done():
		case <-wake:
			delay = 80 * time.Millisecond
		case <-timer.C:
			delay = min(800*time.Millisecond, 2*delay)
		}
		timer.Stop()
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
	return p.admit(c, channel.ConcurrencyLimit, &old, channel.OpenAIAccountID)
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
	// Keep the lease visible to shutdown until Redis has processed the finish.
	defer runningRelays.Delete(l.id)
	body := ""
	if log != nil && p.record {
		encoded, _ := common.Marshal(relayLogEvent{Log: *log, Window: log.UpstreamWindow})
		body = string(encoded)
	}
	// Cleanup must survive client cancellation.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := admissionScript.Run(ctx, common.RDB, l.keys(), l.args("finish", body)...).Err()
	if err != nil && body != "" {
		common.SysError("relay finish event failed; persisting directly: " + err.Error())
		log.LifecycleID = &l.id
		return persistRelayLogs([]*Log{log}, false)
	}
	return err
}
