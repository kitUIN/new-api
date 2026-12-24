package model

import (
	"context"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Pinned rows need a numeric UI key before SQL assigns a primary key. Only
// the full, server-generated ID is used for lookups and deduplication.
func (log *Log) pinLiveID(id string) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	log.Id = -1 - int(h.Sum64()&((1<<52)-1))
	log.LiveID = id
}

func fetchLiveRows(ctx context.Context, userID int, ids []string) ([]*Log, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var snapshots, queued *redis.SliceCmd
	_, err := common.RDB.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		snapshots = pipe.HMGet(ctx, relayLive, ids...)
		queued = pipe.HMGet(ctx, relayQueued, ids...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	rows := make([]*Log, 0, len(ids))
	for i, raw := range snapshots.Val() {
		var log Log
		data, ok := raw.(string)
		if !ok || common.UnmarshalJsonStr(data, &log) != nil || (userID != 0 && log.UserId != userID) {
			continue
		}
		if start, ok := queued.Val()[i].(string); ok {
			at, _ := strconv.ParseInt(start, 10, 64)
			ms := gjson.Get(log.Other, "concurrency_queue_ms").Int() + max(int64(1), time.Now().UnixMilli()-at)
			log.Other, _ = sjson.Set(log.Other, "concurrency_queue_ms", ms)
			log.Other, _ = sjson.Set(log.Other, "concurrency_queue_intervals.-1.start_at", time.UnixMilli(at).Format(time.RFC3339Nano))
			log.Status = "queued"
		}
		log.pinLiveID(ids[i])
		rows = append(rows, &log)
	}
	return rows, nil
}

type liveLogQuery struct {
	UsageLogFilter
	owner, channel               int
	start, end                   int64
	model, token, group, request string
}

// Active requests are pinned above history. Only matched rows shift the SQL
// offset, so a page crossing the live/history boundary is still one page.
func (q liveLogQuery) page(kind, offset, size int) ([]*Log, int) {
	if !redisRelays() || (kind != LogTypeUnknown && kind != LogTypePending) {
		return nil, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	owner := q.owner
	if owner == 0 {
		owner = q.UserID
	}
	key := relayAll
	if owner > 0 {
		key = relayPrefix + "own:" + strconv.Itoa(owner)
	} else if q.channel > 0 || q.group != "" {
		// Older nodes do not write secondary indexes. Fall back to the full
		// active set while rolling upgrades have unindexed rows.
		var routes, live *redis.IntCmd
		_, err := common.RDB.Pipelined(ctx, func(p redis.Pipeliner) error {
			routes = p.HLen(ctx, relayLive+":routes")
			live = p.HLen(ctx, relayLive)
			return nil
		})
		if err == nil && routes.Val() == live.Val() {
			key = relayGroupScope(q.group) + ":live"
			if q.channel > 0 {
				key = relayChannelScope(q.channel) + ":live"
			}
		}
	}
	minScore, maxScore := "-inf", "+inf"
	if q.start != 0 {
		minScore = strconv.FormatInt(q.start, 10) + "000000"
	}
	if q.end != 0 {
		maxScore = strconv.FormatInt(q.end, 10) + "999999"
	}
	if !q.CompactionOnly && q.channel == 0 && q.model == "" && q.group == "" && q.token == "" && q.request == "" && q.Username == "" && q.RequestClient == "" && q.ChannelAffinityKey == "" && (q.UserID <= 0 || q.UserID == owner) {
		var total *redis.IntCmd
		var ids *redis.StringSliceCmd
		_, err := common.RDB.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			total = pipe.ZCount(ctx, key, minScore, maxScore)
			ids = pipe.ZRevRangeByScore(ctx, key, &redis.ZRangeBy{Min: minScore, Max: maxScore, Offset: int64(offset), Count: int64(size)})
			return nil
		})
		if err != nil {
			common.SysError("live log page: " + err.Error())
			return nil, 0
		}
		rows, err := fetchLiveRows(ctx, owner, ids.Val())
		if err != nil {
			common.SysError("live log snapshots: " + err.Error())
			return nil, 0
		}
		return rows, int(total.Val())
	}
	var pattern *regexp.Regexp
	if q.model != "" {
		s := strings.ReplaceAll(regexp.QuoteMeta(q.model), "%", ".*")
		if q.owner == 0 {
			s = strings.ReplaceAll(s, "_", ".")
		}
		if LOG_DB.Dialector.Name() != "postgres" {
			s = "(?i)" + s
		}
		var err error
		pattern, err = regexp.Compile("^" + s + "$")
		if err != nil {
			return nil, 0
		}
	}
	var rows []*Log
	count := 0
	for {
		entries, err := common.RDB.ZRevRangeByScoreWithScores(ctx, key, &redis.ZRangeBy{Min: minScore, Max: maxScore, Count: 256}).Result()
		if err != nil {
			common.SysError("live log index: " + err.Error())
			return nil, 0
		}
		if len(entries) == 0 {
			break
		}
		ids := make([]string, len(entries))
		for i, entry := range entries {
			ids[i] = entry.Member.(string)
		}
		logs, err := fetchLiveRows(ctx, owner, ids)
		if err != nil {
			common.SysError("live log snapshots: " + err.Error())
			return nil, 0
		}
		for _, log := range logs {
			if (q.UserID > 0 && log.UserId != q.UserID) || (q.UserID <= 0 && q.Username != "" && log.Username != q.Username) ||
				(q.start != 0 && log.CreatedAt < q.start) || (q.end != 0 && log.CreatedAt > q.end) ||
				(q.group != "" && log.Group != q.group) || (q.token != "" && log.TokenName != q.token) ||
				(q.request != "" && log.RequestId != q.request) || (q.channel != 0 && log.ChannelId != q.channel) ||
				(pattern != nil && !pattern.MatchString(log.ModelName)) ||
				(q.CompactionOnly && !isCompactionLog(log.Other)) ||
				(q.RequestClient != "" && gjson.Get(log.Other, "request_client").String() != q.RequestClient) ||
				(q.ChannelAffinityKey != "" && !strings.Contains(log.Other, strings.TrimSpace(q.ChannelAffinityKey))) {
				continue
			}
			if count >= offset && len(rows) < size {
				rows = append(rows, log)
			}
			count++
		}
		if len(entries) < 256 {
			break
		}
		maxScore = "(" + strconv.FormatInt(int64(entries[len(entries)-1].Score), 10)
	}
	return rows, count
}

func isCompactionLog(other string) bool {
	return gjson.Get(other, "native_compaction_v2").Type == gjson.True ||
		gjson.Get(other, "request_path").Str == responsesCompactPath
}
