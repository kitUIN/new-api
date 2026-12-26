package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const apiKeyGroupFailoverNamespace = "new-api:api_key_group_failover:v1"
const apiKeyGroupFailoverIdleTimeout = 2 * time.Hour

type SessionGroupFailoverState struct {
	LevelIndex    int      `json:"level_index"`
	FailureCount  int      `json:"failure_count"`
	Groups        []string `json:"groups"`
	UpdatedAt     int64    `json:"updated_at"`
	LastRequestAt int64    `json:"last_request_at,omitempty"`
	Generation    string   `json:"generation,omitempty"`
}

type SessionGroupFailoverContext struct {
	Enabled       bool     `json:"enabled"`
	Groups        []string `json:"groups"`
	CurrentLevel  int      `json:"current_level"`
	SelectedGroup string   `json:"selected_group"`
	FailureCount  int      `json:"failure_count"`
	Threshold     int      `json:"threshold"`
	Switched      bool     `json:"switched"`
	Scope         string   `json:"scope"`
	RedisKey      string   `json:"-"`
	Generation    string   `json:"-"`
}

type ApiKeyGroupFailoverRuntime struct {
	Enabled       bool     `json:"enabled"`
	Groups        []string `json:"groups"`
	CurrentLevel  int      `json:"current_level"`
	SelectedGroup string   `json:"selected_group"`
	FailureCount  int      `json:"failure_count"`
	Threshold     int      `json:"threshold"`
	Scope         string   `json:"scope"`
	UpdatedAt     int64    `json:"updated_at"`
}

func parseSessionFailoverGroups(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var groups []string
	if err := common.UnmarshalJsonStr(raw, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func encodeSessionFailoverGroups(groups []string) (string, error) {
	data, err := common.Marshal(groups)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func normalizeSessionFailoverGroupNames(groups []string, userGroup string) ([]string, error) {
	normalized := make([]string, 0, len(groups))
	seen := map[string]struct{}{}

	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" {
			group = strings.TrimSpace(userGroup)
		}
		if group == "" {
			return nil, errors.New("故障转移分组不能为空")
		}
		if group == "auto" || IsRuleAutoGroup(group) {
			return nil, errors.New("API Key 故障转移分组链不支持 auto 或规则自动分组")
		}
		if _, ok := seen[group]; ok {
			return nil, fmt.Errorf("故障转移分组重复: %s", group)
		}
		seen[group] = struct{}{}
		normalized = append(normalized, group)
	}
	return normalized, nil
}

func normalizeSessionFailoverGroups(groups []string, userGroup string) ([]string, error) {
	normalized, err := normalizeSessionFailoverGroupNames(groups, userGroup)
	if err != nil {
		return nil, err
	}
	usableGroups := GetUserUsableGroups(userGroup)
	for _, group := range normalized {
		if _, ok := usableGroups[group]; !ok {
			return nil, fmt.Errorf("无权访问 %s 分组", group)
		}
		if !ratio_setting.ContainsGroupRatio(group) {
			return nil, fmt.Errorf("分组 %s 已被弃用", group)
		}
	}
	return normalized, nil
}

// AccessibleFailoverGroup is also used for non-relay endpoints. Never expose
// models from a removed primary while looking for a permitted fallback.
func AccessibleFailoverGroup(token *model.Token, userGroup string) (string, error) {
	groups, err := parseSessionFailoverGroups(token.SessionFailoverGroups)
	if err != nil {
		return "", err
	}
	groups, err = normalizeSessionFailoverGroupNames(groups, userGroup)
	if err != nil || len(groups) < 2 {
		return "", errors.New("API Key 故障转移分组无效")
	}
	allowed := GetUserSelectableGroups(userGroup)
	for _, g := range groups {
		if _, ok := allowed[g]; ok && ratio_setting.ContainsGroupRatio(g) {
			return g, nil
		}
	}
	return "", errors.New("没有可访问的故障转移分组")
}

func NormalizeTokenSessionFailover(token *model.Token, userGroup string) error {
	if token == nil {
		return errors.New("token is nil")
	}
	if token.SessionFailoverThreshold <= 0 {
		token.SessionFailoverThreshold = 3
	}
	if !token.SessionGroupFailoverEnabled {
		return nil
	}
	if token.SessionFailoverThreshold < 1 {
		return errors.New("API Key 故障转移连续失败次数至少为 1")
	}
	groups, err := parseSessionFailoverGroups(token.SessionFailoverGroups)
	if err != nil {
		return fmt.Errorf("API Key 故障转移分组格式错误: %w", err)
	}
	groups, err = normalizeSessionFailoverGroups(groups, userGroup)
	if err != nil {
		return err
	}
	if len(groups) < 2 {
		return errors.New("API Key 故障转移至少需要 2 个分组")
	}
	encoded, err := encodeSessionFailoverGroups(groups)
	if err != nil {
		return err
	}
	token.SessionFailoverGroups = encoded
	token.Group = groups[0]
	token.CrossGroupRetry = false
	return nil
}

func apiKeyGroupFailoverRedisKey(tokenID int) string {
	return fmt.Sprintf("%s:%d", apiKeyGroupFailoverNamespace, tokenID)
}

func ResetApiKeyGroupFailoverState(tokenID int) error {
	if tokenID <= 0 || !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	return common.RedisDel(apiKeyGroupFailoverRedisKey(tokenID))
}

func sameFailoverGroups(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func readSessionGroupFailoverState(redisKey string) (SessionGroupFailoverState, bool) {
	if redisKey == "" || !common.RedisEnabled || common.RDB == nil {
		return SessionGroupFailoverState{}, false
	}
	raw, err := common.RedisGet(redisKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return SessionGroupFailoverState{}, false
	}
	return decodeSessionGroupFailoverState(raw)
}

func decodeSessionGroupFailoverState(raw string) (SessionGroupFailoverState, bool) {
	var state SessionGroupFailoverState
	if err := common.UnmarshalJsonStr(raw, &state); err != nil {
		common.SysLog("failed to unmarshal session group failover state: " + err.Error())
		return SessionGroupFailoverState{}, false
	}
	// Older states had no TTL or request timestamp. Use their last update once
	// so an idle key does not remain on a fallback group after upgrading.
	if state.LastRequestAt == 0 {
		state.LastRequestAt = state.UpdatedAt
	}
	if time.Until(time.Unix(state.LastRequestAt, 0).Add(apiKeyGroupFailoverIdleTimeout)) <= 0 {
		return SessionGroupFailoverState{}, false
	}
	return state, true
}

// updateSessionGroupFailoverState serializes request touches and result updates.
// Only request touches move LastRequestAt; results retain the remaining TTL.
func updateSessionGroupFailoverState(redisKey string, update func(SessionGroupFailoverState, bool) (SessionGroupFailoverState, bool)) (SessionGroupFailoverState, bool, error) {
	if redisKey == "" || !common.RedisEnabled || common.RDB == nil {
		return SessionGroupFailoverState{}, false, nil
	}
	ctx := context.Background()
	var result SessionGroupFailoverState
	var written bool
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = common.RDB.Watch(ctx, func(tx *redis.Tx) error {
			written = false
			raw, err := tx.Get(ctx, redisKey).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
			var state SessionGroupFailoverState
			var found bool
			if err == nil {
				state, found = decodeSessionGroupFailoverState(raw)
			}
			next, shouldWrite := update(state, found)
			if !shouldWrite {
				return nil
			}
			ttl := time.Until(time.Unix(next.LastRequestAt, 0).Add(apiKeyGroupFailoverIdleTimeout))
			if ttl <= 0 {
				return nil
			}
			data, err := common.Marshal(next)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, redisKey, string(data), ttl)
				return nil
			})
			if err == nil {
				result, written = next, true
			}
			return err
		}, redisKey)
		if !errors.Is(err, redis.TxFailedErr) {
			break
		}
	}
	return result, written, err
}

// TouchApiKeyGroupFailoverState counts authenticated API key requests, including
// requests rejected later by routing. Dashboard reads never call this function.
func TouchApiKeyGroupFailoverState(token *model.Token) error {
	if token == nil || token.Id <= 0 || !token.SessionGroupFailoverEnabled || !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	groups, err := parseSessionFailoverGroups(token.SessionFailoverGroups)
	if err != nil {
		return err
	}
	if len(groups) < 2 {
		return nil
	}
	_, _, err = updateSessionGroupFailoverState(apiKeyGroupFailoverRedisKey(token.Id), func(state SessionGroupFailoverState, found bool) (SessionGroupFailoverState, bool) {
		if !found || !sameFailoverGroups(state.Groups, groups) {
			state = SessionGroupFailoverState{Groups: groups, UpdatedAt: common.GetTimestamp()}
		}
		if state.Generation == "" {
			state.Generation = common.GetUUID()
		}
		state.LastRequestAt = common.GetTimestamp()
		return state, true
	})
	return err
}

func GetApiKeyGroupFailoverRuntime(token *model.Token) *ApiKeyGroupFailoverRuntime {
	if token == nil || !token.SessionGroupFailoverEnabled {
		return nil
	}
	groups, err := parseSessionFailoverGroups(token.SessionFailoverGroups)
	if err != nil || len(groups) < 2 {
		return nil
	}
	threshold := token.SessionFailoverThreshold
	if threshold < 1 {
		threshold = 3
	}
	level := 0
	failureCount := 0
	updatedAt := int64(0)
	if state, found := readSessionGroupFailoverState(apiKeyGroupFailoverRedisKey(token.Id)); found && sameFailoverGroups(state.Groups, groups) {
		level = state.LevelIndex
		failureCount = state.FailureCount
		updatedAt = state.UpdatedAt
	}
	if level < 0 || level >= len(groups) {
		level = 0
		failureCount = 0
	}
	return &ApiKeyGroupFailoverRuntime{
		Enabled:       true,
		Groups:        groups,
		CurrentLevel:  level,
		SelectedGroup: groups[level],
		FailureCount:  failureCount,
		Threshold:     threshold,
		Scope:         "api_key",
		UpdatedAt:     updatedAt,
	}
}

func getSessionGroupFailoverContext(c *gin.Context) (*SessionGroupFailoverContext, bool) {
	if c == nil {
		return nil, false
	}
	info, ok := common.GetContextKeyType[*SessionGroupFailoverContext](c, constant.ContextKeySessionGroupFailover)
	if !ok || info == nil || !info.Enabled {
		return nil, false
	}
	return info, true
}

func failoverPlan(c *gin.Context) (*SessionGroupFailoverContext, error) {
	groups, err := parseSessionFailoverGroups(common.GetContextKeyString(c, constant.ContextKeyTokenSessionFailoverGroups))
	if err != nil {
		return nil, err
	}
	groups, err = normalizeSessionFailoverGroupNames(groups, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	if err != nil || len(groups) < 2 {
		return nil, errors.New("API Key 故障转移分组无效")
	}
	tokenID := common.GetContextKeyInt(c, constant.ContextKeyTokenId)
	threshold := common.GetContextKeyInt(c, constant.ContextKeyTokenSessionFailoverThreshold)
	if threshold < 1 {
		threshold = 3
	}
	plan := &SessionGroupFailoverContext{Enabled: true, Groups: groups, Threshold: threshold, Scope: "api_key"}
	if tokenID > 0 && common.RedisEnabled && common.RDB != nil {
		plan.RedisKey = apiKeyGroupFailoverRedisKey(tokenID)
		if state, ok := readSessionGroupFailoverState(plan.RedisKey); ok && sameFailoverGroups(state.Groups, groups) && state.LevelIndex >= 0 && state.LevelIndex < len(groups) {
			plan.CurrentLevel, plan.FailureCount, plan.Generation = state.LevelIndex, state.FailureCount, state.Generation
		}
	}
	return plan, nil
}

// Model discovery includes eligible downstream levels without mutating the
// key. A model only offered by a fallback is routable on a fresh request.
func FailoverModels(c *gin.Context) ([]string, error) {
	plan, err := failoverPlan(c)
	if err != nil {
		return nil, err
	}
	allowed := GetUserSelectableGroups(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	seen := map[string]bool{}
	var models []string
	for _, group := range plan.Groups[plan.CurrentLevel:] {
		if _, ok := allowed[group]; !ok || !ratio_setting.ContainsGroupRatio(group) {
			continue
		}
		for _, name := range model.GetGroupEnabledModels(group) {
			if !seen[name] {
				seen[name] = true
				models = append(models, name)
			}
		}
	}
	return models, nil
}

// A channel can be shared by several members. Verify the locked member,
// instead of inferring it from the first group exposing that channel.
func combinationContainsLock(root, modelName string, lock *model.RelaySession) bool {
	if members, ok := ratio_setting.GetGroupCombinationMembers(root); ok {
		for _, m := range ratio_setting.GroupCombinationMembersForModel(root, modelName, members) {
			if m.Group == lock.LastGroup {
				return model.IsChannelEnabledForConcreteGroupModel(m.Group, modelName, lock.LastChannelID)
			}
		}
		return false
	}
	return lock.LastGroup == root && model.IsGroupCombinationChannelAvailable(root, modelName, lock.LastChannelID)
}

var errNoFailoverChannel = errors.New("故障转移分组没有可用渠道")

// Skipping a group for this request (model, schedule, access, circuit) must
// never move the entire key. Only outcomes for its active level can do that.
func selectFailoverRoute(c *gin.Context, modelName string) (*model.Channel, string, error) {
	plan, err := failoverPlan(c)
	if err != nil {
		return nil, "", err
	}
	allowed := GetUserSelectableGroups(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	locked := lockedRelaySession(c)
	start := plan.CurrentLevel
	if locked != nil {
		start = 0
	}
	var closed error
	ch, chosen, err := routing.First(plan.Groups, start, "", func(candidate routing.Candidate) (*model.Channel, error) {
		group := candidate.Group
		if _, ok := allowed[group]; !ok || !ratio_setting.ContainsGroupRatio(group) {
			model.TraceGroup(c, "unavailable", group)
			return nil, nil
		}
		if locked != nil {
			// Older locks only stored P0. A verified member can repair those rows.
			if locked.RequestedGroup != plan.Groups[0] && locked.RequestedGroup != group {
				return nil, nil
			}
			if ratio_setting.IsGroupCombination(group) {
				if !combinationContainsLock(group, modelName, locked) {
					return nil, nil
				}
			} else if locked.LastGroup != group {
				return nil, nil
			}
		}
		if err := ratio_setting.CheckGroupOpenAt(group, routing.Now(c)); err != nil {
			if locked != nil {
				return nil, err
			}
			closed = err
			model.TraceGroup(c, "closed", group)
			return nil, nil
		}
		common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
		common.SetContextKey(c, constant.ContextKeyTokenGroup, group)
		EnsureChannelAffinitySessionKey(c, modelName, group)
		// Use the actual channel draw, including member and client restrictions.
		channel, _, err := CacheGetRandomSatisfiedChannel(&RetryParam{Ctx: c, TokenGroup: group, ModelName: modelName})
		if locked != nil {
			return channel, err
		}
		var unavailable *ratio_setting.GroupNotOpenError
		if errors.As(err, &unavailable) {
			closed = err
		} else if err != nil && !errors.Is(err, errNoEligibleMember) {
			return nil, err
		}
		if channel == nil || IsChannelBlockedForRequest(c, channel) {
			model.TraceGroup(c, "unavailable", group)
			c.Set(ginKeyGroupCombinationRuntime, nil)
			c.Set(ginKeyFixedGroupRoute, nil)
			common.SetContextKey(c, constant.ContextKeyGroupCombination, "")
			return nil, nil
		}
		return channel, nil
	})
	if err != nil {
		return nil, chosen.Group, err
	}
	if ch == nil {
		if locked != nil {
			return nil, "", errSessionChannelUnavailable
		}
		if closed != nil {
			return nil, "", closed
		}
		return nil, "", fmt.Errorf("%w: %s", errNoFailoverChannel, modelName)
	}
	if locked != nil {
		if locked.RequestedGroup != chosen.Group && !routing.IsPreview(c) {
			if err := locked.RememberFailoverGroup(chosen.Group); err != nil {
				common.SysError("relay session failover group update failed: " + err.Error())
			}
		}
		model.TraceGroup(c, "resume", chosen.Group)
	} else if session := currentRelaySession(c); session != nil {
		session.RequestedGroup = chosen.Group
	}
	plan.SelectedGroup = chosen.Group
	if chosen.Index != plan.CurrentLevel {
		plan.RedisKey = ""
	}
	plan.CurrentLevel = chosen.Index
	common.SetContextKey(c, constant.ContextKeySessionGroupFailover, plan)
	model.GroupRouteStep{Reason: "key_failover", Group: chosen.Group, Rank: chosen.Index + 1}.Record(c)
	return ch, chosen.Group, nil
}

// RecordRelayGroupOutcome handles a completed HTTP request, task or WS round.
// A failed retry attempt is handled separately by RetryParam.Failed.
func RecordRelayGroupOutcome(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) bool {
	breakerFailure := routing.BreakerFailure(apiErr)
	if model.SkipRelayHealthStats(c, info, apiErr) {
		return false
	}
	success := apiErr == nil
	RecordSessionGroupFailoverResult(c, success)
	if success {
		RecordGroupCombinationSuccess(c)
	} else if breakerFailure {
		recordCombinationFailure(c)
	}
	if !success && info != nil && info.HasSendResponse() {
		return false
	}
	hasTTFT := success && info != nil && info.TaskRelayInfo == nil && info.FirstResponseTime.After(info.StartTime)
	var ttftMs int64
	if hasTTFT {
		ttftMs = info.FirstResponseTime.Sub(info.StartTime).Milliseconds()
	}
	return RecordRuleAutoGroupResult(c, success, breakerFailure, ttftMs, hasTTFT)
}

func RecordSessionGroupFailoverResult(c *gin.Context, success bool) {
	info, ok := getSessionGroupFailoverContext(c)
	if !ok || info.RedisKey == "" {
		return
	}
	var switched bool
	state, written, err := updateSessionGroupFailoverState(info.RedisKey, func(state SessionGroupFailoverState, found bool) (SessionGroupFailoverState, bool) {
		// A response from before an idle/manual reset must not restore old state.
		if !found || state.Generation != info.Generation || !sameFailoverGroups(state.Groups, info.Groups) {
			return state, false
		}
		if state.LevelIndex != info.CurrentLevel {
			return state, false
		}
		state, switched = nextSessionGroupFailoverState(state, *info, success)
		state.UpdatedAt = common.GetTimestamp()
		return state, true
	})
	if err != nil {
		common.SysLog("failed to write api key group failover state: " + err.Error())
		return
	}
	if !written {
		return
	}
	// The connection keeps its original level across WS rounds, including
	// after this result advances the key for future connections.
	info.Switched = switched
	info.FailureCount = state.FailureCount
}

func nextSessionGroupFailoverState(state SessionGroupFailoverState, info SessionGroupFailoverContext, success bool) (SessionGroupFailoverState, bool) {
	if state.LevelIndex != info.CurrentLevel {
		return state, false
	}
	if success {
		state.FailureCount = 0
		return state, false
	}
	state.FailureCount++
	if state.FailureCount >= info.Threshold && state.LevelIndex+1 < len(info.Groups) {
		state.LevelIndex++
		state.FailureCount = 0
		return state, true
	}
	return state, false
}

func AppendSessionGroupFailoverAdminInfo(c *gin.Context, adminInfo map[string]interface{}) {
	if c == nil || adminInfo == nil {
		return
	}
	info, ok := getSessionGroupFailoverContext(c)
	if !ok {
		return
	}
	adminInfo["api_key_group_failover"] = map[string]interface{}{
		"enabled":        info.Enabled,
		"groups":         info.Groups,
		"current_level":  info.CurrentLevel,
		"selected_group": info.SelectedGroup,
		"failure_count":  info.FailureCount,
		"threshold":      info.Threshold,
		"switched":       info.Switched,
		"scope":          info.Scope,
	}
}
