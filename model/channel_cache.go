package model

import (
	"cmp"
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	selection "github.com/QuantumNous/new-api/internal/routing"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/go-redis/redis/v8"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
var channelSyncLock sync.RWMutex

type ChannelCacheStats struct {
	Version     uint64 `json:"version"`
	Failures    uint64 `json:"failures"`
	LastSuccess int64  `json:"last_success"`
	Channels    int    `json:"channels"`
}

var channelReload sync.Mutex
var channelStats ChannelCacheStats

const channelTopic = "new-api:channel-refresh"

func GetChannelCacheStats() ChannelCacheStats {
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	return channelStats
}

func InitChannelCache() {
	if !common.MemoryCacheEnabled {
		return
	}
	_ = ReloadChannelCache(context.Background(), 0)
	publishChannelChange(0)
}

func publishChannelChange(id int) {
	if !redisRelays() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = common.RDB.Publish(ctx, channelTopic, usageLogNodeID+":"+strconv.Itoa(id)).Err()
}

func sortChannelIDs(ids []int, group string, channels map[int]*Channel) {
	slices.SortFunc(ids, func(a, b int) int {
		return cmp.Or(cmp.Compare(channels[b].groupPriority(group), channels[a].groupPriority(group)), cmp.Compare(a, b))
	})
}

func ReloadChannelCache(ctx context.Context, id int) (err error) {
	channelReload.Lock()
	defer channelReload.Unlock()
	defer func() {
		if err != nil {
			channelSyncLock.Lock()
			channelStats.Failures++
			channelSyncLock.Unlock()
			common.SysError("channel refresh failed, keeping last snapshot: " + err.Error())
		}
	}()
	newChannelId2channel := make(map[int]*Channel)
	var channels []*Channel
	query := DB.WithContext(ctx)
	if id > 0 {
		query = query.Where("id = ?", id)
	}
	if err = query.Find(&channels).Error; err != nil {
		return err
	}
	if id > 0 {
		var fresh *Channel
		if len(channels) > 0 {
			fresh = channels[0]
			if fresh.ChannelInfo.IsMultiKey {
				fresh.Keys = fresh.GetKeys()
			}
		}
		poll := GetChannelPollingLock(id)
		poll.Lock()
		defer poll.Unlock()
		channelSyncLock.Lock()
		defer channelSyncLock.Unlock()
		if old := channelsIDM[id]; old != nil && fresh != nil && fresh.ChannelInfo.IsMultiKey && fresh.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling && old.ChannelInfo.IsMultiKey && old.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
			fresh.ChannelInfo.MultiKeyPollingIndex = old.ChannelInfo.MultiKeyPollingIndex
		}
		replaceCachedChannel(id, fresh)
		channelStats.Version++
		channelStats.LastSuccess = time.Now().Unix()
		channelStats.Channels = len(channelsIDM)
		return nil
	}
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
	}
	// Membership derives solely from enabled channels. Empty ability groups
	// already have identical lookup semantics to missing map entries.
	newGroup2model2channels := make(map[string]map[string][]int)
	for _, channel := range newChannelId2channel {
		if channel.Status != common.ChannelStatusEnabled {
			continue // skip disabled channels
		}
		groups := channel.GetGroups()
		models := strings.Split(channel.Models, ",")
		for _, group := range groups {
			// 与 AddAbilities 保持一致：跳过空分组（多余逗号、纯空白分组等）
			if strings.TrimSpace(group) == "" {
				continue
			}
			model2channels, ok := newGroup2model2channels[group]
			if !ok {
				model2channels = make(map[string][]int)
				newGroup2model2channels[group] = model2channels
			}
			for _, model := range models {
				model2channels[model] = append(model2channels[model], channel.Id)
			}
		}
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for _, ids := range model2channels {
			sortChannelIDs(ids, group, newChannelId2channel)
		}
	}

	// Match the lock order in GetNextEnabledKey. Never wait for a channel
	// polling lock while holding the global snapshot write lock.
	for _, channel := range channels {
		if !channel.ChannelInfo.IsMultiKey {
			continue
		}
		channel.Keys = channel.GetKeys()
		if channel.ChannelInfo.MultiKeyMode != constant.MultiKeyModePolling {
			continue
		}
		lock := GetChannelPollingLock(channel.Id)
		lock.Lock()
		channelSyncLock.RLock()
		old := channelsIDM[channel.Id]
		if old != nil && old.ChannelInfo.IsMultiKey && old.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
			channel.ChannelInfo.MultiKeyPollingIndex = old.ChannelInfo.MultiKeyPollingIndex
		}
		channelSyncLock.RUnlock()
		lock.Unlock()
	}
	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	channelsIDM = newChannelId2channel
	channelStats.Version++
	channelStats.LastSuccess = time.Now().Unix()
	channelStats.Channels = len(channelsIDM)
	channelSyncLock.Unlock()
	return nil
}

func SyncChannelCache(ctx context.Context, frequency int) {
	ticker := time.NewTicker(time.Duration(max(1, frequency)) * time.Second)
	defer ticker.Stop()
	var changes <-chan *redis.Message
	if redisRelays() {
		sub := common.RDB.Subscribe(ctx, channelTopic)
		defer sub.Close()
		changes = sub.Channel()
	}
	for {
		id := 0
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-changes:
			if !ok {
				changes = nil
				continue
			}
			node, raw, valid := strings.Cut(msg.Payload, ":")
			if !valid || node == usageLogNodeID {
				continue
			}
			id, _ = strconv.Atoi(raw)
		case <-ticker.C:
		}
		_ = ReloadChannelCache(ctx, id)
	}
}

func GetRandomSatisfiedChannel(group string, model string, retry int) (*Channel, error) {
	return GetRandomSatisfiedChannelWithExclusions(group, model, retry, nil)
}

func GetRandomSatisfiedChannelWithExclusions(group string, model string, retry int, excludedChannelIDs []int) (*Channel, error) {
	return selectChannel(group, model, retry, excludedChannelIDs, &ChannelRouteStep{}, rand.Intn)
}

// SelectChannelWithTrace returns a decision for the caller to record only after
// checking access restrictions. No extra query or random draw is made.
func SelectChannelWithTrace(group, model string, retry int, excludedChannelIDs []int) (*Channel, ChannelRouteStep, error) {
	return SelectChannelWithDraw(group, model, retry, excludedChannelIDs, rand.Intn)
}
func SelectChannelWithDraw(group, model string, retry int, excludedChannelIDs []int, intn func(int) int) (*Channel, ChannelRouteStep, error) {
	step := ChannelRouteStep{Group: group, Reason: "priority", PriorityRetry: retry}
	ch, err := selectChannel(group, model, retry, excludedChannelIDs, &step, intn)
	return ch, step, err
}

func selectChannel(group, model string, retry int, excludedChannelIDs []int, step *ChannelRouteStep, intn func(int) int) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return getChannelWithTrace(group, model, retry, excludedChannelIDs, step, intn)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	// First, try to find channels with the exact model name.
	channels := group2model2channels[group][model]

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.FormatMatchingModelName(model)
		channels = group2model2channels[group][normalizedModel]
		step.MatchedModel = normalizedModel
	}

	if len(channels) == 0 {
		return nil, nil
	}
	if len(channels) == 1 {
		id := channels[0]
		ch := channelsIDM[id]
		if ch == nil {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", id)
		}
		if ch.Status != common.ChannelStatusEnabled || slices.Contains(excludedChannelIDs, id) {
			return nil, nil
		}
		step.Channel, step.Priority, step.Candidates = id, ch.groupPriority(group), 1
		return ch, nil
	}
	return drawCachedChannelPool(group, channels, retry, excludedChannelIDs, step, intn)
}

// The caller holds channelSyncLock for the entire draw. Keep the pool
// allocation off the single-channel path.
func drawCachedChannelPool(group string, channels []int, retry int, excludedChannelIDs []int, step *ChannelRouteStep, intn func(int) int) (*Channel, error) {
	excludedSet := buildExcludedChannelIDSet(excludedChannelIDs)
	// The snapshot is ordered by group priority. Count only non-empty
	// tiers and keep the last one when retry exceeds the available tiers.
	var local [16]channelChoice
	pool := local[:0]
	for _, id := range channels {
		ch := channelsIDM[id]
		if ch == nil {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", id)
		}
		if _, excluded := excludedSet[id]; excluded || ch.Status != common.ChannelStatusEnabled {
			continue
		}
		priority := ch.groupPriority(group)
		if len(pool) > 0 && priority != step.Priority {
			if retry <= 0 {
				break
			}
			retry--
			pool = pool[:0]
		}
		step.Priority = priority
		pool = append(pool, channelChoice{ID: id, Weight: ch.groupWeight(group)})
	}
	if len(pool) == 0 {
		return nil, nil
	}
	return channelsIDM[drawChannel(pool, step, intn)], nil
}

type channelChoice = selection.Choice

func drawChannel(pool []channelChoice, step *ChannelRouteStep, intn func(int) int) int {
	draw := selection.Pick(pool, intn)
	step.Candidates = len(pool)
	step.Channel = draw.ID
	if len(pool) > 1 {
		step.Reason = draw.Reason
	}
	if draw.Total > 0 {
		step.TotalWeight, step.Weight = draw.Total, draw.Weight
	}
	return draw.ID
}

func buildExcludedChannelIDSet(excludedChannelIDs []int) map[int]struct{} {
	if len(excludedChannelIDs) == 0 {
		return nil
	}
	excludedSet := make(map[int]struct{}, len(excludedChannelIDs))
	for _, channelID := range excludedChannelIDs {
		if channelID > 0 {
			excludedSet[channelID] = struct{}{}
		}
	}
	return excludedSet
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return &c.ChannelInfo, nil
}

// Caller holds channelSyncLock. Touch only the old and new memberships, so
// changing one channel does not rebuild or sort unrelated routing pools.
func replaceCachedChannel(id int, ch *Channel) {
	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if group2model2channels == nil {
		group2model2channels = make(map[string]map[string][]int)
	}
	if old := channelsIDM[id]; old != nil {
		for _, group := range old.GetGroups() {
			pool := group2model2channels[group]
			for _, model := range strings.Split(old.Models, ",") {
				ids := slices.DeleteFunc(pool[model], func(v int) bool { return v == id })
				if len(ids) == 0 {
					delete(pool, model)
				} else {
					pool[model] = ids
				}
			}
			if len(pool) == 0 {
				delete(group2model2channels, group)
			}
		}
	}
	if ch == nil {
		delete(channelsIDM, id)
		return
	}
	channelsIDM[id] = ch
	if ch.Status != common.ChannelStatusEnabled {
		return
	}
	for _, group := range ch.GetGroups() {
		if group == "" {
			continue
		}
		pool := group2model2channels[group]
		if pool == nil {
			pool = make(map[string][]int)
			group2model2channels[group] = pool
		}
		for _, model := range strings.Split(ch.Models, ",") {
			pool[model] = append(pool[model], id)
			sortChannelIDs(pool[model], group, channelsIDM)
		}
	}
}

func CacheUpdateChannelStatus(id, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	poll := GetChannelPollingLock(id)
	poll.Lock()
	defer poll.Unlock()
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if old := channelsIDM[id]; old != nil {
		updated := *old
		updated.Status = status
		replaceCachedChannel(id, &updated)
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled || channel == nil {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	replaceCachedChannel(channel.Id, channel)
}
