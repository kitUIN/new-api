package model

import (
	"context"
	"maps"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/go-redis/redis/v8"
)

// Use the same clock and exclusive expiry boundary as relay_admission.lua.
// Read every group in one snapshot, without fetching request IDs or logs.
var groupRunningScript = redis.NewScript(`
local now = redis.call('TIME')[1]
local counts = {}
for i, key in ipairs(KEYS) do
    counts[i] = redis.call('ZCOUNT', key, '(' .. now, '+inf')
end
return counts`)

func readGroupRunning(counts map[string]int64) error {
	if !redisRelays() {
		localRelays.Lock()
		defer localRelays.Unlock()
		for group := range counts {
			if scope := localRelays.scopes[relayGroupScope(group)]; scope != nil {
				counts[group] = int64(len(scope.running))
			}
		}
		return nil
	}
	groups := make([]string, 0, len(counts))
	keys := make([]string, 0, len(counts))
	for group := range counts {
		groups = append(groups, group)
		keys = append(keys, relayGroupScope(group)+":run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	values, err := groupRunningScript.Run(ctx, common.RDB, keys).Int64Slice()
	if err != nil {
		return err
	}
	for i, group := range groups {
		counts[group] = values[i]
	}
	return nil
}

// A zero limit means unlimited. Only a group-specific channel override
// creates a separate pool when the same channel serves multiple members.
type channelPools map[string]int

func (pools channelPools) capacity() int64 {
	var total int64
	for _, limit := range pools {
		if limit == 0 {
			return 0
		}
		total += int64(limit)
	}
	return total
}

func groupConcurrencyLimit(sources []string, pools map[string]channelPools) int64 {
	combined := make(channelPools)
	var total int64
	for _, source := range sources {
		if len(pools[source]) == 0 {
			continue
		}
		limit, _, _ := setting.RelayConcurrencyLimits(source, 0, 0)
		capacity := pools[source].capacity()
		if limit > 0 && (capacity == 0 || int64(limit) < capacity) {
			capacity = int64(limit)
		}
		if capacity == 0 {
			return 0
		}
		total += capacity
		maps.Copy(combined, pools[source])
	}
	if shared := combined.capacity(); shared > 0 {
		return min(total, shared)
	}
	return total
}

func applyPerfGroupConcurrency(groups []PerfGroupHealth, channels []Channel) {
	if len(groups) == 0 {
		return
	}
	running := make(map[string]int64)
	pools := make(map[string]channelPools)
	for i := range groups {
		for _, source := range groups[i].sourceGroups() {
			running[source] = 0
			pools[source] = make(channelPools)
		}
	}
	addChannel := func(group string, channel *Channel) {
		if channel == nil || pools[group] == nil {
			return
		}
		_, _, inherited := setting.RelayConcurrencyLimits(group, 0, channel.Id)
		lease := relayLease{group: group, channelID: channel.Id}
		limit := lease.resolveChannelLimit(inherited, channel.ConcurrencyLimit, channel.GroupOverrides)
		pools[group][lease.channelScope()] = limit
	}
	byID := make(map[int]*Channel, len(channels))
	for i := range channels {
		channel := &channels[i]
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
	err := readGroupRunning(running)
	if err != nil {
		common.SysError("group concurrency snapshot: " + err.Error())
	}
	for i := range groups {
		sources := groups[i].sourceGroups()
		groups[i].ConcurrencyLimit = groupConcurrencyLimit(sources, pools)
		if err == nil {
			var used int64
			for _, source := range sources {
				used += running[source]
			}
			groups[i].ConcurrencyUsed = &used
		}
	}
}
