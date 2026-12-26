package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/samber/hot"
)

const (
	ginKeyGroupCombinationRuntime         = "group_combination_runtime"
	groupCombinationSessionCacheNamespace = "new-api:group_combination_session:v1"
	groupCombinationSourceSetting         = "setting"
	groupCombinationSourceToken           = "token"
)

var (
	groupCombinationSessionCacheOnce sync.Once
	groupCombinationSessionCache     *cachex.HybridCache[string]
)

var errNoEligibleMember = errors.New("no eligible group member")

type groupCombinationRuntime struct {
	RootGroup         string
	ModelName         string
	Members           []ratio_setting.GroupCombinationMember
	CurrentIndex      int
	SelectedIndex     int
	CacheKey          string
	TTLSeconds        int
	Source            string
	BreakerScope      string
	ConfigSignature   string
	OwnFallback       bool
	Resumed           bool
	SelectedChannel   *model.Channel
	AdmittedChannelID int
}

func getGroupCombinationSessionCache() *cachex.HybridCache[string] {
	groupCombinationSessionCacheOnce.Do(func() {
		setting := operation_setting.GetChannelAffinitySetting()
		capacity := 100_000
		defaultTTLSeconds := 3600
		if setting != nil {
			if setting.MaxEntries > 0 {
				capacity = setting.MaxEntries
			}
			if setting.DefaultTTLSeconds > 0 {
				defaultTTLSeconds = setting.DefaultTTLSeconds
			}
		}
		groupCombinationSessionCache = cachex.NewHybridCache[string](cachex.HybridCacheConfig[string]{
			Namespace: groupCombinationSessionCacheNamespace,
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.StringCodec{},
			Memory: func() *hot.HotCache[string, string] {
				return hot.NewHotCache[string, string](hot.LRU, capacity).
					WithTTL(time.Duration(defaultTTLSeconds) * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return groupCombinationSessionCache
}

func groupCombinationSessionCacheKey(c *gin.Context, group, modelName string, members []ratio_setting.GroupCombinationMember) (string, int, bool) {
	if c == nil {
		return "", 0, false
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok || strings.TrimSpace(meta.CacheKeySuffix) == "" {
		return "", 0, false
	}
	memberGroups := make([]string, 0, len(members))
	for _, member := range members {
		memberGroups = append(memberGroups, member.Group)
	}
	keyMaterial := strings.Join([]string{
		group,
		modelName,
		strings.Join(memberGroups, "\x00"),
		meta.CacheKeySuffix,
	}, "\x00")
	return common.Sha1([]byte(keyMaterial)), meta.TTLSeconds, true
}

func groupCombinationSessionState(c *gin.Context, rootGroup, modelName string, candidates []ratio_setting.GroupCombinationMember) (string, int, int, bool) {
	cacheKey, ttlSeconds, ok := groupCombinationSessionCacheKey(c, rootGroup, modelName, candidates)
	if !ok {
		return "", 0, 0, false
	}
	currentIndex := 0
	selectedGroup, found, err := getGroupCombinationSessionCache().Get(cacheKey)
	if err != nil {
		common.SysError(fmt.Sprintf("group combination session cache get failed: err=%v", err))
	} else if found {
		for i, member := range candidates {
			if member.Group == selectedGroup {
				currentIndex = i
				break
			}
		}
	}
	return cacheKey, ttlSeconds, currentIndex, found || err != nil
}

func getGroupCombinationRuntimeForCandidates(c *gin.Context, rootGroup, modelName string, members, candidates []ratio_setting.GroupCombinationMember, source, breakerScope, configSignature string) *groupCombinationRuntime {
	if c != nil {
		if existing, ok := c.Get(ginKeyGroupCombinationRuntime); ok {
			if runtime, ok := existing.(*groupCombinationRuntime); ok && runtime != nil && runtime.RootGroup == rootGroup && runtime.ModelName == modelName && runtime.Source == source {
				return runtime
			}
		}
	}

	if source == groupCombinationSourceSetting {
		model.TraceGroup(c, "combination", rootGroup)
	}
	// Model filtering preserves member order. Log the difference from the
	// configured list without rerunning matching or exposing the token scope.
	ownFallback := false
	matched := 0
	for _, member := range members {
		if matched == len(candidates) || candidates[matched].Group != member.Group {
			model.TraceGroup(c, "model_mismatch", member.Group)
			continue
		}
		matched++
		if source == groupCombinationSourceSetting && member.Group == rootGroup && len(candidates) == 1 {
			ownFallback = !ratio_setting.GroupCombinationMemberSupportsModel(member, modelName)
		}
	}
	skipped := skippedCombinationMembers(c, candidates, breakerScope, configSignature)
	availableCandidates := make([]ratio_setting.GroupCombinationMember, 0, len(candidates))
	for _, member := range candidates {
		if !drawingMemberSupportsResolution(c, member.Group) {
			model.TraceGroup(c, "resolution", member.Group)
			continue
		}
		if skipped[member.Group] {
			model.TraceGroup(c, "breaker", member.Group)
			continue
		}
		availableCandidates = append(availableCandidates, member)
	}
	candidates = availableCandidates
	runtime := &groupCombinationRuntime{
		OwnFallback:     ownFallback,
		RootGroup:       rootGroup,
		ModelName:       modelName,
		Members:         candidates,
		CurrentIndex:    0,
		SelectedIndex:   -1,
		Source:          source,
		BreakerScope:    breakerScope,
		ConfigSignature: configSignature,
	}
	if session := lockedRelaySession(c); session == nil {
		if cacheKey, ttlSeconds, currentIndex, resumed := groupCombinationSessionState(c, rootGroup, modelName, candidates); cacheKey != "" {
			runtime.Resumed = resumed
			runtime.CacheKey = cacheKey
			runtime.TTLSeconds = ttlSeconds
			runtime.CurrentIndex = currentIndex
			if currentIndex > 0 {
				model.TraceGroup(c, "resume", candidates[currentIndex].Group)
			}
		}
	} else {
		runtime.Resumed = true
		// Ignore stale cache entries. A removed, filtered or unavailable
		// member must fail closed instead of selecting a different member.
		runtime.CurrentIndex = slices.IndexFunc(candidates, func(m ratio_setting.GroupCombinationMember) bool {
			return m.Group == session.LastGroup
		})
		if runtime.CurrentIndex >= 0 {
			model.TraceGroup(c, "resume", session.LastGroup)
		}
	}
	if c != nil {
		c.Set(ginKeyGroupCombinationRuntime, runtime)
	}
	return runtime
}

func getGroupCombinationRuntime(c *gin.Context, group, modelName string, members []ratio_setting.GroupCombinationMember) *groupCombinationRuntime {
	candidates := ratio_setting.GroupCombinationMembersForModel(group, modelName, members)
	return getGroupCombinationRuntimeForCandidates(c, group, modelName, members, candidates, groupCombinationSourceSetting, "", "")
}

func persistGroupCombinationRuntime(runtime *groupCombinationRuntime) {
	if runtime == nil || runtime.CacheKey == "" || runtime.CurrentIndex < 0 || runtime.CurrentIndex >= len(runtime.Members) {
		return
	}
	ttlSeconds := runtime.TTLSeconds
	if ttlSeconds <= 0 {
		ttlSeconds = 3600
	}
	if err := getGroupCombinationSessionCache().SetWithTTL(runtime.CacheKey, runtime.Members[runtime.CurrentIndex].Group, time.Duration(ttlSeconds)*time.Second); err != nil {
		common.SysError(fmt.Sprintf("group combination session cache set failed: err=%v", err))
	}
}

func resolveGroupCombinationRuntimeChannel(c *gin.Context, runtime *groupCombinationRuntime, combinationName, modelName string, excludedChannelIDs []int) (*model.Channel, string, error) {
	if runtime == nil {
		return nil, "", fmt.Errorf("%s 运行状态未初始化", combinationName)
	}
	preferredID, hit := cachedAffinityChannelID(c)
	runtime.Resumed = runtime.Resumed || hit
	if runtime.CurrentIndex < 0 {
		return nil, combinationName, errSessionChannelUnavailable
	}
	groups := make([]string, len(runtime.Members))
	for i, m := range runtime.Members {
		groups[i] = m.Group
	}
	channel, item, err := chooseMember(c, groups, runtime.CurrentIndex, modelName, preferredID, excludedChannelIDs)
	if err != nil {
		return nil, item.Group, err
	}
	if channel == nil {
		return nil, "", fmt.Errorf("%s 的成员分组均没有模型 %s 的可用渠道: %w", combinationName, modelName, errNoEligibleMember)
	}
	changed := item.Index > runtime.CurrentIndex || (runtime.SelectedChannel != nil && runtime.SelectedIndex != item.Index)
	runtime.SelectedIndex, runtime.SelectedChannel = item.Index, channel
	if changed {
		runtime.CurrentIndex = item.Index
		if !routing.IsPreview(c) {
			persistGroupCombinationRuntime(runtime)
		}
	}
	if runtime.OwnFallback {
		model.TraceGroup(c, "own_fallback", item.Group)
	} else {
		model.GroupRouteStep{Reason: "member", Group: item.Group, Rank: item.Index + 1}.Record(c)
	}
	return channel, item.Group, nil
}

func getGroupMemberChannel(c *gin.Context, group, modelName string, preferredID int, excludedChannelIDs []int) (*model.Channel, error) {
	session := lockedRelaySession(c)
	if session == nil && preferredID <= 0 {
		preferredID = preferredCodexChannel(c, group, modelName)
		if preferredID > 0 {
			c.Set(codexContinuationKey, preferredID)
		}
	}
	if session != nil && (session.LastGroup != group || session.LastChannelID != preferredID) {
		return nil, errSessionChannelUnavailable
	}
	if preferredID > 0 && !slices.Contains(excludedChannelIDs, preferredID) && model.IsChannelEnabledForConcreteGroupModel(group, modelName, preferredID) {
		channel, err := model.CacheGetChannel(preferredID)
		if err == nil && channel != nil && channel.Status == common.ChannelStatusEnabled {
			blocked, quota := channelRestriction(c, channel)
			if !blocked {
				MarkChannelAffinityUsed(c, group, channel.Id)
				return channel, nil
			}
			if session != nil && quota && common.GetContextKeyString(c, constant.ContextKeyTokenSpecificChannelId) == "" {
				// Only an exhausted account may displace a durable lock. Search
				// the same concrete group and defer the CAS until binding succeeds.
				next, err := getRandomChannelForRequest(c, group, modelName, 0, []int{channel.Id})
				if err != nil {
					return nil, err
				}
				if next != nil {
					c.Set(quotaRotationKey, next.Id)
					return next, nil
				}
				return nil, quotaSelectionError(c)
			}
		}
	}
	if session != nil {
		return nil, errSessionChannelUnavailable
	}
	return getRandomChannelForRequest(c, group, modelName, 0, excludedChannelIDs)
}

// ResolveGroupCombinationChannel selects the first member group that has an
// available channel for the requested model.
func ResolveGroupCombinationChannel(group, modelName string) (*model.Channel, string, bool, error) {
	return ResolveGroupCombinationChannelWithExclusions(group, modelName, nil)
}

func ResolveGroupCombinationChannelWithExclusions(group, modelName string, excludedChannelIDs []int) (*model.Channel, string, bool, error) {
	return resolveGroupCombinationChannelWithContext(nil, group, modelName, excludedChannelIDs)
}

func resolveGroupCombinationChannelWithContext(c *gin.Context, group, modelName string, excludedChannelIDs []int) (*model.Channel, string, bool, error) {
	if channelID, configured, routed := ratio_setting.GetGroupCombinationChannelID(group, modelName); configured {
		if !routed {
			return nil, group, true, fmt.Errorf("组合分组 %s 未配置模型 %s 的渠道: %w", group, modelName, errNoEligibleMember)
		}
		for _, excludedChannelID := range excludedChannelIDs {
			if excludedChannelID == channelID {
				return nil, group, true, fmt.Errorf("组合分组 %s 配置的固定渠道 #%d 已被排除", group, channelID)
			}
		}
		channel, err := model.CacheGetChannel(channelID)
		if err != nil || channel == nil {
			return nil, group, true, fmt.Errorf("组合分组 %s 配置的渠道 #%d 不存在: %w", group, channelID, errNoEligibleMember)
		}
		if channel.Status != common.ChannelStatusEnabled {
			return nil, group, true, fmt.Errorf("组合分组 %s 配置的渠道 #%d 已停用: %w", group, channelID, errNoEligibleMember)
		}
		if !model.ChannelExposesRequestedModel(channel, modelName) {
			return nil, group, true, fmt.Errorf("组合分组 %s 配置的渠道 #%d 不支持模型 %s: %w", group, channelID, modelName, errNoEligibleMember)
		}
		model.TraceGroup(c, "legacy", group)
		model.ChannelRouteStep{Reason: "legacy", Group: group, Channel: channel.Id}.Record(c)
		return channel, group, true, nil
	}

	members, configured := ratio_setting.GetGroupCombinationMembers(group)
	if !configured {
		return nil, "", false, nil
	}

	runtime := getGroupCombinationRuntime(c, group, modelName, members)
	channel, selectedGroup, err := resolveGroupCombinationRuntimeChannel(c, runtime, "组合分组 "+group, modelName, excludedChannelIDs)
	return channel, selectedGroup, true, err
}

// PrepareGroupCombinationFailover advances a retryable request to the next
// configured member. A successful draw persists the change for this session.
func PrepareGroupCombinationFailover(c *gin.Context, retryParam *RetryParam) bool {
	if c == nil || retryParam == nil || lockedRelaySession(c) != nil {
		return false
	}
	anyRuntime, ok := c.Get(ginKeyGroupCombinationRuntime)
	if !ok {
		return false
	}
	runtime, ok := anyRuntime.(*groupCombinationRuntime)
	if !ok || runtime == nil || runtime.ModelName != retryParam.ModelName {
		return false
	}
	if runtime.Source == groupCombinationSourceSetting && runtime.RootGroup != retryParam.TokenGroup {
		return false
	}
	if runtime.Source == groupCombinationSourceToken && !common.GetContextKeyBool(c, constant.ContextKeyTokenModelGroupCombinationEnabled) {
		return false
	}
	nextIndex := runtime.SelectedIndex + 1
	if nextIndex <= runtime.CurrentIndex {
		nextIndex = runtime.CurrentIndex + 1
	}
	if nextIndex < 0 || nextIndex >= len(runtime.Members) {
		return false
	}
	if runtime.SelectedIndex >= 0 && runtime.SelectedIndex < len(runtime.Members) {
		model.TraceGroup(c, "retry", runtime.Members[runtime.SelectedIndex].Group)
	}
	// Persist only after the next draw succeeds. A failed search must not
	// leave the session pointing at an unavailable member.
	runtime.CurrentIndex = nextIndex
	return true
}

func ResolveGroupCombinationChannelGroup(group, modelName string, channelID int) (string, bool) {
	if routedChannelID, configured, routed := ratio_setting.GetGroupCombinationChannelID(group, modelName); configured {
		if routed && routedChannelID == channelID && model.IsGroupCombinationChannelAvailable(group, modelName, channelID) {
			return group, true
		}
		return "", false
	}

	members, configured := ratio_setting.GetGroupCombinationMembers(group)
	if !configured {
		return "", false
	}
	configuredForModel := false
	for _, member := range members {
		if !ratio_setting.GroupCombinationMemberSupportsModel(member, modelName) {
			continue
		}
		configuredForModel = true
		if model.IsChannelEnabledForConcreteGroupModel(member.Group, modelName, channelID) {
			return member.Group, true
		}
	}
	if !configuredForModel && ratio_setting.GroupCombinationHasOwnGroup(group, members) && model.IsChannelEnabledForConcreteGroupModel(group, modelName, channelID) {
		return group, true
	}
	return "", false
}
