package model

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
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
		channelSyncLock.RLock()
		for existingID, ch := range channelsIDM {
			if existingID != id {
				newChannelId2channel[existingID] = ch
			}
		}
		channelSyncLock.RUnlock()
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
		for model, channels := range model2channels {
			sort.Slice(channels, func(i, j int) bool {
				a, b := newChannelId2channel[channels[i]].groupPriority(group), newChannelId2channel[channels[j]].groupPriority(group)
				if a == b {
					return channels[i] < channels[j]
				}
				return a > b
			})
			newGroup2model2channels[group][model] = channels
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
	return selectChannel(group, model, retry, excludedChannelIDs, &ChannelRouteStep{})
}

// SelectChannelWithTrace returns a decision for the caller to record only after
// checking access restrictions. No extra query or random draw is made.
func SelectChannelWithTrace(group, model string, retry int, excludedChannelIDs []int) (*Channel, ChannelRouteStep, error) {
	step := ChannelRouteStep{Group: group, Reason: "priority", PriorityRetry: retry}
	ch, err := selectChannel(group, model, retry, excludedChannelIDs, &step)
	return ch, step, err
}

func selectChannel(group, model string, retry int, excludedChannelIDs []int, step *ChannelRouteStep) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return getChannelWithTrace(group, model, retry, excludedChannelIDs, step)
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

	excludedSet := buildExcludedChannelIDSet(excludedChannelIDs)
	candidateIDs := make([]int, 0, len(channels))
	for _, channelID := range channels {
		channel, ok := channelsIDM[channelID]
		if !ok {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelID)
		}
		if channel.Status != common.ChannelStatusEnabled {
			continue
		}
		if _, excluded := excludedSet[channelID]; excluded {
			continue
		}
		candidateIDs = append(candidateIDs, channelID)
	}
	channels = candidateIDs
	if len(channels) == 0 {
		return nil, nil
	}

	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			step.Channel, step.Priority, step.Candidates = channel.Id, channel.groupPriority(group), 1
			return channel, nil
		}
		return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channels[0])
	}

	uniquePriorities := make(map[int]bool)
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			uniquePriorities[int(channel.groupPriority(group))] = true
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}
	var sortedUniquePriorities []int
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(sortedUniquePriorities)))

	if retry >= len(uniquePriorities) {
		retry = len(uniquePriorities) - 1
	}
	targetPriority := int64(sortedUniquePriorities[retry])

	// get the priority for the given retry number
	var sumWeight = 0
	var targetChannels []*Channel
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			if channel.groupPriority(group) == targetPriority {
				sumWeight += channel.groupWeight(group)
				targetChannels = append(targetChannels, channel)
			}
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}

	if len(targetChannels) == 0 {
		return nil, errors.New(fmt.Sprintf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority))
	}

	// smoothing factor and adjustment
	smoothingFactor := 1
	smoothingAdjustment := 0

	if sumWeight == 0 {
		// when all channels have weight 0, set sumWeight to the number of channels and set smoothing adjustment to 100
		// each channel's effective weight = 100
		sumWeight = len(targetChannels) * 100
		smoothingAdjustment = 100
	} else if sumWeight/len(targetChannels) < 10 {
		// when the average weight is less than 10, set smoothing factor to 100
		smoothingFactor = 100
	}

	// Calculate the total weight of all channels up to endIdx
	totalWeight := sumWeight * smoothingFactor

	// Generate a random value in the range [0, totalWeight)
	randomWeight := rand.Intn(totalWeight)

	// Find a channel based on its weight
	for _, channel := range targetChannels {
		randomWeight -= channel.groupWeight(group)*smoothingFactor + smoothingAdjustment
		if randomWeight < 0 {
			step.Channel, step.Priority, step.Candidates = channel.Id, targetPriority, len(targetChannels)
			if step.Candidates > 1 {
				if smoothingAdjustment != 0 {
					step.Reason = "uniform"
				} else {
					step.Reason, step.Weight, step.TotalWeight = "weighted", channel.groupWeight(group), sumWeight
				}
			}
			return channel, nil
		}
	}
	// return null if no channel is not found
	return nil, errors.New("channel not found")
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

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel == nil {
		return
	}
	channelsIDM[channel.Id] = channel
}
