package model

import (
	"context"
	"maps"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/go-redis/redis/v8"
)

// Read all channels at one Redis time, excluding expired leases just as admission does.
var channelOccupancyScript = redis.NewScript(`
local now = '(' .. redis.call('TIME')[1]
local counts = {}
for i, key in ipairs(KEYS) do
    counts[i] = redis.call('ZCOUNT', key .. ':run', now, '+inf') + redis.call('ZCOUNT', key .. ':wait', now, '+inf')
end
return counts`)

func readChannelOccupancy(counts map[int]int64) error {
	if len(counts) == 0 {
		return nil
	}
	if !redisRelays() {
		localRelays.Lock()
		defer localRelays.Unlock()
		for id := range counts {
			if scope := localRelays.scopes[relayChannelScope(id)]; scope != nil {
				counts[id] = int64(len(scope.running) + len(scope.waiting))
			}
		}
		return nil
	}
	ids := make([]int, 0, len(counts))
	keys := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
		keys = append(keys, relayChannelScope(id))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	values, err := channelOccupancyScript.Run(ctx, common.RDB, keys).Int64Slice()
	if err != nil {
		return err
	}
	for i, id := range ids {
		counts[id] = values[i]
	}
	return nil
}

func applyPerfGroupConcurrency(groups []PerfGroupHealth, channels []Channel) {
	if len(groups) == 0 {
		return
	}
	occupancy := make(map[int]int64)
	pools := make(map[string]map[int]int)
	for i := range groups {
		for _, source := range groups[i].sourceGroups() {
			pools[source] = make(map[int]int)
		}
	}
	addChannel := func(group string, channel *Channel) {
		if channel == nil || pools[group] == nil {
			return
		}
		_, _, inherited := setting.RelayConcurrencyLimits(group, 0, channel.Id)
		pools[group][channel.Id] = resolveChannelLimit(channel.Id, inherited, channel.ConcurrencyLimit)
		occupancy[channel.Id] = 0
	}
	byID := make(map[int]*Channel, len(channels))
	for i := range channels {
		channel := &channels[i]
		// Keep this snapshot read-only: GetOtherSettings can persist repairs.
		var settings dto.ChannelOtherSettings
		if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &settings) == nil && settings.HideGroupConcurrency {
			continue
		}
		byID[channel.Id] = channel
		names := channel.GetGroups()
		if len(names) == 0 {
			names = []string{"default"}
		}
		for _, name := range names {
			addChannel(normalizePerfMetricGroupName(name), channel)
		}
	}
	for group, routes := range ratio_setting.GetLegacyGroupCombinationsCopy() {
		for _, id := range routes {
			addChannel(group, byID[id])
		}
	}
	err := readChannelOccupancy(occupancy)
	if err != nil {
		common.SysError("channel concurrency snapshot: " + err.Error())
	}
	for i := range groups {
		// A shared channel contributes once, regardless of the group its traffic used.
		channels := make(map[int]int)
		for _, source := range groups[i].sourceGroups() {
			maps.Copy(channels, pools[source])
		}
		var used, capacity int64
		unlimited := false
		for id, limit := range channels {
			used += occupancy[id]
			capacity += int64(limit)
			unlimited = unlimited || limit == 0
		}
		if unlimited {
			capacity = 0
		}
		groups[i].ConcurrencyHidden = len(channels) == 0
		groups[i].ConcurrencyLimit = capacity
		groups[i].ConcurrencyUsed = nil
		if err == nil && !groups[i].ConcurrencyHidden {
			groups[i].ConcurrencyUsed = &used
		}
	}
}
