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
	distributed    bool
}

func redisRelays() bool { return common.RedisEnabled && common.RDB != nil }

func newRelayLease(userID int) relayLease {
	uid := strconv.Itoa(userID)
	return relayLease{id: uid + ":" + uuid.NewString(), uid: uid, distributed: redisRelays()}
}

func (l relayLease) keys() []string {
	return []string{relayEvents, relayLive, relayLeases, relayAll, relayPrefix + "own:" + l.uid, relayQueued, relayPrefix + "sequence"}
}

func (l relayLease) scopes() [2]string {
	return [2]string{relayPrefix + "group:" + l.group, relayPrefix + "user:" + l.uid}
}

func (l relayLease) args(action, body string) []interface{} {
	scopes := l.scopes()
	return []interface{}{action, l.id, l.uid, scopes[0], scopes[1], body}
}

// Only a single process participates when Redis is not configured. A waiter
// counts toward both caps but only holds priority on the blocking scope.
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

func (l relayLease) tryLocal(limits [2]int, previous *relayLease) int {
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
		if limits[i] == 0 {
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

func (p *pendingUsageLog) addQueueTiming(log *Log, extra time.Duration) {
	if elapsed := p.waited + extra; elapsed > 0 {
		log.Other, _ = sjson.Set(log.Other, "concurrency_queue_ms", max(int64(1), elapsed.Milliseconds()))
	}
}

func (p *pendingUsageLog) admit(c *gin.Context, group string, previous *relayLease) (apiErr *types.NewAPIError) {
	ctx := c.Request.Context()
	if err := ctx.Err(); err != nil && previous != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
	}
	l := p.lease
	l.group = group
	p.lease = l
	p.log.Group = group
	gl, ul := setting.RelayConcurrencyLimits(group, p.log.UserId)
	var queued time.Time
	defer func() {
		if !queued.IsZero() {
			p.waited += time.Since(queued)
		}
		if apiErr == nil {
			p.saveLocalSnapshot("in_progress")
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeRelayConcurrency, 499, types.ErrOptionWithSkipRetry())
		}
		var result int
		if l.distributed {
			body, old := "", ""
			if p.record {
				snapshot := p.log
				var extra time.Duration
				if !queued.IsZero() {
					extra = time.Since(queued)
				}
				p.addQueueTiming(&snapshot, extra)
				encoded, _ := common.Marshal(snapshot)
				body = string(encoded)
			}
			if previous != nil {
				old = previous.scopes()[0]
			}
			args := append(l.args("admit", body), gl, ul, old, time.Now().UnixMilli(), p.log.CreatedAt)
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
			result = l.tryLocal([2]int{gl, ul}, previous)
		}
		previous = nil
		switch result {
		case 1:
			if l.distributed {
				runningRelays.Store(l.id, l)
			}
			return nil
		case -1, -2:
			msg := fmt.Sprintf("用户并发限制达到上限%d/%d", ul, ul)
			if result == -1 {
				msg = fmt.Sprintf("“%s”分组并发达到限制上限%d/%d", group, gl, gl)
			}
			return types.NewErrorWithStatusCode(errors.New(msg), types.ErrorCodeRelayConcurrency, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
		}
		if queued.IsZero() {
			queued = time.Now()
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

// Same-group retries reuse the lease. Cross-group retries atomically surrender
// the old slots and compete in the destination group before another send.
func RebindRelayGroup(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	p := pendingLog(c)
	if p == nil || p.finished || p.lease.group == info.UsingGroup {
		return nil
	}
	old := p.lease
	return p.admit(c, info.UsingGroup, &old)
}

func (p *pendingUsageLog) release(log *Log) error {
	l := p.lease
	if !l.distributed {
		localRelays.Lock()
		l.releaseLocalLocked()
		localRelays.Unlock()
		return nil
	}
	runningRelays.Delete(l.id)
	body := ""
	if log != nil && p.record {
		encoded, _ := common.Marshal(log)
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
