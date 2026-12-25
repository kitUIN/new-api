package service

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
)

const ruleAutoGroupRuntimeNamespace = "new-api:rule_auto_group_runtime:v1"

type RuleAutoGroupState struct {
	CandidateIndex int      `json:"candidate_index"`
	FailureCount   int      `json:"failure_count"`
	SlowTTFTCount  int      `json:"slow_ttft_count"`
	Candidates     []string `json:"candidates"`
	Mode           string   `json:"mode"`
	UpdatedAt      int64    `json:"updated_at"`
	SwitchReason   string   `json:"switch_reason,omitempty"`
}

type RuleAutoGroupRuntimeContext struct {
	Selector      string
	Mode          string
	Candidates    []string
	CurrentIndex  int
	SelectedGroup string
	FailureCount  int
	SlowTTFTCount int
	StateKey      string
	TTL           time.Duration
	SessionScoped bool
	Switched      bool
	SwitchReason  string
}

type ruleAutoGroupStateCodec struct{}

func (ruleAutoGroupStateCodec) Encode(value RuleAutoGroupState) (string, error) {
	data, err := common.Marshal(value)
	return string(data), err
}

func (ruleAutoGroupStateCodec) Decode(raw string) (RuleAutoGroupState, error) {
	var value RuleAutoGroupState
	if err := common.Unmarshal([]byte(raw), &value); err != nil {
		return value, err
	}
	return value, nil
}

var (
	ruleAutoGroupRuntimeCacheOnce sync.Once
	ruleAutoGroupRuntimeCache     *cachex.HybridCache[RuleAutoGroupState]
	ruleAutoGroupRuntimeLocks     [64]sync.Mutex
)

func getRuleAutoGroupRuntimeCache() *cachex.HybridCache[RuleAutoGroupState] {
	ruleAutoGroupRuntimeCacheOnce.Do(func() {
		setting := operation_setting.GetChannelAffinitySetting()
		capacity := setting.MaxEntries
		if capacity <= 0 {
			capacity = 100_000
		}
		ttlSeconds := setting.AutoGroupResetSeconds
		if ttlSeconds <= 0 {
			ttlSeconds = setting.DefaultTTLSeconds
		}
		if ttlSeconds <= 0 {
			ttlSeconds = 3600
		}
		ruleAutoGroupRuntimeCache = cachex.NewHybridCache[RuleAutoGroupState](cachex.HybridCacheConfig[RuleAutoGroupState]{
			Namespace:    cachex.Namespace(ruleAutoGroupRuntimeNamespace),
			Redis:        common.RDB,
			RedisCodec:   ruleAutoGroupStateCodec{},
			RedisEnabled: func() bool { return common.RedisEnabled && common.RDB != nil },
			Memory: func() *hot.HotCache[string, RuleAutoGroupState] {
				return hot.NewHotCache[string, RuleAutoGroupState](hot.LRU, capacity).
					WithTTL(time.Duration(ttlSeconds) * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return ruleAutoGroupRuntimeCache
}

func getRuleAutoGroupRuntimeLock(key string) *sync.Mutex {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(key))
	return &ruleAutoGroupRuntimeLocks[hasher.Sum32()%uint32(len(ruleAutoGroupRuntimeLocks))]
}

func normalizeRuleAutoGroupState(state RuleAutoGroupState, candidates []string, mode string) RuleAutoGroupState {
	if state.Mode != mode || !sameStringSlice(state.Candidates, candidates) {
		return RuleAutoGroupState{Candidates: append([]string(nil), candidates...), Mode: mode}
	}
	if state.CandidateIndex < 0 || state.CandidateIndex >= len(candidates) {
		state.CandidateIndex = 0
		state.SwitchReason = ""
		state.FailureCount = 0
		state.SlowTTFTCount = 0
	}
	return state
}

func sameStringSlice(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func nextRuleAutoGroupState(state RuleAutoGroupState, mode string, success bool, breakerFailure bool, ttftMs int64, hasTTFT bool) (RuleAutoGroupState, bool, string) {
	switched := false
	reason := ""
	if success {
		state.FailureCount = 0
		if mode == RuleAutoGroupModeBalanced && hasTTFT && ttftMs > 10_000 {
			state.SlowTTFTCount++
		} else {
			state.SlowTTFTCount = 0
		}
		if state.SlowTTFTCount >= 2 && state.CandidateIndex+1 < len(state.Candidates) {
			state.CandidateIndex++
			state.SlowTTFTCount = 0
			switched = true
			reason = "slow_ttft"
			state.SwitchReason = reason
		}
		return state, switched, reason
	}

	state.SlowTTFTCount = 0
	if !breakerFailure {
		state.FailureCount = 0
		return state, false, ""
	}
	state.FailureCount++
	if state.FailureCount >= 2 && state.CandidateIndex+1 < len(state.Candidates) {
		state.CandidateIndex++
		state.FailureCount = 0
		switched = true
		reason = "consecutive_failures"
		state.SwitchReason = reason
	}
	return state, switched, reason
}

func ruleAutoGroupRuntimeScope(c *gin.Context, selector, modelName string) (string, time.Duration, bool) {
	setting := operation_setting.GetChannelAffinitySetting()
	ttlSeconds := setting.AutoGroupResetSeconds
	if ttlSeconds <= 0 {
		ttlSeconds = setting.DefaultTTLSeconds
	}
	if ttlSeconds <= 0 {
		ttlSeconds = 3600
	}
	sessionScoped := false
	scope := ""
	if meta, ok := getChannelAffinityMeta(c); ok && strings.TrimSpace(meta.CacheKeySuffix) != "" {
		scope = common.Sha1([]byte(meta.CacheKeySuffix))
		if meta.TTLSeconds > 0 {
			ttlSeconds = meta.TTLSeconds
		}
		sessionScoped = true
	}
	if scope == "" {
		scope = fmt.Sprintf("token:%d:%s", common.GetContextKeyInt(c, constant.ContextKeyTokenId), modelName)
	}
	key := fmt.Sprintf("%d:%s:%s:%s", common.GetContextKeyInt(c, constant.ContextKeyTokenId), selector, modelName, scope)
	return key, time.Duration(ttlSeconds) * time.Second, sessionScoped
}

func readRuleAutoGroupState(key string) (RuleAutoGroupState, bool, error) {
	value, found, err := getRuleAutoGroupRuntimeCache().Get(key)
	return value, found, err
}

func writeRuleAutoGroupState(key string, state RuleAutoGroupState, ttl time.Duration) error {
	state.UpdatedAt = common.GetTimestamp()
	return getRuleAutoGroupRuntimeCache().SetWithTTL(key, state, ttl)
}

func ApplyRuleAutoGroup(c *gin.Context, modelName string) bool {
	if c == nil || lockedRelaySession(c) != nil {
		return false
	}
	selector := NormalizeRuleAutoGroupName(common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
	if selector == "" {
		return false
	}
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	candidates := GetRuleAutoGroupCandidates(userGroup, selector)
	mode, err := NormalizeRuleAutoGroupMode(common.GetContextKeyString(c, constant.ContextKeyTokenAutoGroupMode))
	if err != nil {
		mode = RuleAutoGroupModeLowRatio
	}
	stateKey, ttl, sessionScoped := ruleAutoGroupRuntimeScope(c, selector, modelName)
	lock := getRuleAutoGroupRuntimeLock(stateKey)
	lock.Lock()
	defer lock.Unlock()
	state, found, err := readRuleAutoGroupState(stateKey)
	if err != nil {
		common.SysLog("failed to read rule auto group state: " + err.Error())
	}
	if !found || err != nil {
		state = RuleAutoGroupState{Candidates: append([]string(nil), candidates...), Mode: mode}
	} else {
		state = normalizeRuleAutoGroupState(state, candidates, mode)
	}
	if state.CandidateIndex > 0 && state.CandidateIndex < len(candidates) {
		if previous, ok := GetRuleAutoGroupRuntime(c); !ok || previous.Switched {
			reason := state.SwitchReason
			if reason != "consecutive_failures" && reason != "slow_ttft" {
				reason = "resume"
			}
			model.TraceGroup(c, reason, candidates[state.CandidateIndex])
		}
	}
	if len(candidates) == 0 {
		return false
	}
	common.SetContextKey(c, constant.ContextKeyRuleAutoGroupRuntime, &RuleAutoGroupRuntimeContext{
		Selector:      selector,
		Mode:          mode,
		Candidates:    candidates,
		CurrentIndex:  state.CandidateIndex,
		SelectedGroup: candidates[state.CandidateIndex],
		FailureCount:  state.FailureCount,
		SlowTTFTCount: state.SlowTTFTCount,
		StateKey:      stateKey,
		TTL:           ttl,
		SessionScoped: sessionScoped,
	})
	return true
}

func GetRuleAutoGroupRuntime(c *gin.Context) (*RuleAutoGroupRuntimeContext, bool) {
	if c == nil {
		return nil, false
	}
	value, ok := common.GetContextKeyType[*RuleAutoGroupRuntimeContext](c, constant.ContextKeyRuleAutoGroupRuntime)
	return value, ok && value != nil
}

func RecordRuleAutoGroupResult(c *gin.Context, success bool, breakerFailure bool, ttftMs int64, hasTTFT bool) bool {
	if lockedRelaySession(c) != nil {
		return false
	}
	info, ok := GetRuleAutoGroupRuntime(c)
	if !ok || info.StateKey == "" || len(info.Candidates) == 0 || info.CurrentIndex >= len(info.Candidates) {
		return false
	}
	// A completed round may have advanced the persisted candidate for the
	// next connection. Further rounds on this socket still use its original
	// upstream and must not report outcomes against the next candidate.
	if r := routing.From(c); r != nil && r.Decision.ActualGroup != "" && r.Decision.ActualGroup != info.SelectedGroup {
		return false
	}
	lock := getRuleAutoGroupRuntimeLock(info.StateKey)
	lock.Lock()
	defer lock.Unlock()
	var result RuleAutoGroupState
	var switched bool
	var reason string
	update := func(state RuleAutoGroupState) (RuleAutoGroupState, error) {
		state = normalizeRuleAutoGroupState(state, info.Candidates, info.Mode)
		// WATCH may retry this closure after a concurrent advance.
		if state.CandidateIndex > info.CurrentIndex {
			result, switched, reason = state, false, ""
			return state, nil
		}
		if state.CandidateIndex < info.CurrentIndex {
			state.CandidateIndex = info.CurrentIndex
			state.FailureCount, state.SlowTTFTCount = 0, 0
		}
		result, switched, reason = nextRuleAutoGroupState(state, info.Mode, success, breakerFailure, ttftMs, hasTTFT)
		return result, nil
	}
	var err error
	if common.RedisEnabled && common.RDB != nil {
		err = updateRuleAutoGroupStateWithWatch(context.Background(), info.StateKey, update, info.TTL)
	} else {
		state, _, readErr := readRuleAutoGroupState(info.StateKey)
		if readErr != nil {
			common.SysLog("failed to read rule auto group state: " + readErr.Error())
			return false
		}
		_, _ = update(state)
		err = writeRuleAutoGroupState(info.StateKey, result, info.TTL)
	}
	if err != nil {
		common.SysLog("failed to update rule auto group state: " + err.Error())
		return false
	}
	// The draw publishes the actual group only when the next selection succeeds.
	info.CurrentIndex = result.CandidateIndex
	info.SelectedGroup = info.Candidates[info.CurrentIndex]
	info.FailureCount, info.SlowTTFTCount = result.FailureCount, result.SlowTTFTCount
	info.Switched, info.SwitchReason = switched, reason
	return switched
}

func AppendRuleAutoGroupAdminInfo(c *gin.Context, adminInfo map[string]interface{}) {
	info, ok := GetRuleAutoGroupRuntime(c)
	if !ok || adminInfo == nil {
		return
	}
	adminInfo["rule_auto_group"] = map[string]interface{}{
		"selector":        info.Selector,
		"mode":            info.Mode,
		"candidates":      info.Candidates,
		"current_index":   info.CurrentIndex,
		"selected_group":  info.SelectedGroup,
		"failure_count":   info.FailureCount,
		"slow_ttft_count": info.SlowTTFTCount,
		"session_scoped":  info.SessionScoped,
		"switched":        info.Switched,
		"switch_reason":   info.SwitchReason,
	}
}

func ruleAutoGroupStateRedisKey(key string) string {
	return getRuleAutoGroupRuntimeCache().FullKey(key)
}

func updateRuleAutoGroupStateWithWatch(ctx context.Context, key string, fn func(RuleAutoGroupState) (RuleAutoGroupState, error), ttl time.Duration) error {
	if !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	redisKey := ruleAutoGroupStateRedisKey(key)
	for attempt := 0; attempt < 5; attempt++ {
		err := common.RDB.Watch(ctx, func(tx *redis.Tx) error {
			var state RuleAutoGroupState
			raw, err := tx.Get(ctx, redisKey).Result()
			if err != nil && err != redis.Nil {
				return err
			}
			if err == nil {
				decoded, decodeErr := (ruleAutoGroupStateCodec{}).Decode(raw)
				if decodeErr != nil {
					return decodeErr
				}
				state = decoded
			}
			next, err := fn(state)
			if err != nil {
				return err
			}
			next.UpdatedAt = common.GetTimestamp()
			encoded, err := (ruleAutoGroupStateCodec{}).Encode(next)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, redisKey, encoded, ttl)
				return nil
			})
			return err
		}, redisKey)
		if err == redis.TxFailedErr {
			continue
		}
		return err
	}
	return redis.TxFailedErr
}
