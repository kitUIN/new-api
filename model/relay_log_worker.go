package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
	"gorm.io/gorm/clause"
)

// Private fields travel with the durable event but never in public Log JSON.
// Embedding keeps existing in-flight stream entries readable.
type relayLogEvent struct {
	Log
	Window *UpstreamWindow `json:"upstream_window,omitempty"`
}

const relayLogGroup = "usage-log-writers"
const relayFlushInterval = 200 * time.Millisecond

// The unique, nullable lifecycle ID is independent of client request IDs.
// Expiry never replaces a real settlement; late settlements repair expiry.
func persistRelayLogs(logs []*Log, expired bool) error {
	if len(logs) == 0 {
		return nil
	}
	conflict := clause.OnConflict{Columns: []clause.Column{{Name: "lifecycle_id"}}, DoNothing: expired, UpdateAll: !expired}
	batch := 100
	if LOG_DB.Dialector.Name() == "sqlite" {
		batch = 30
	}
	return LOG_DB.Clauses(conflict).CreateInBatches(&logs, batch).Error
}

func ensureRelayStream(ctx context.Context) error {
	err := common.RDB.XGroupCreateMkStream(ctx, relayEvents, relayLogGroup, "0").Err()
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		return err
	}
	return nil
}

func claimRelayEvents(ctx context.Context) ([]redis.XMessage, error) {
	const idle = 30 * time.Second
	entries, err := common.RDB.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: relayEvents, Group: relayLogGroup, Start: "-", End: "+", Count: 500,
	}).Result()
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, item := range entries {
		if item.Idle >= idle {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return common.RDB.XClaim(ctx, &redis.XClaimArgs{Stream: relayEvents, Group: relayLogGroup, Consumer: usageLogNodeID, MinIdle: idle, Messages: ids}).Result()
}

func flushRelayEvents(ctx context.Context, reclaim bool) error {
	var events []redis.XMessage
	if reclaim {
		claimed, err := claimRelayEvents(ctx)
		if err != nil {
			return err
		}
		events = claimed
	}
	streams, err := common.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: relayLogGroup, Consumer: usageLogNodeID, Streams: []string{relayEvents, ">"}, Count: 1000, Block: -1,
	}).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return err
	}
	for _, stream := range streams {
		events = append(events, stream.Messages...)
	}
	return commitRelayEvents(ctx, events)
}

func commitRelayEvents(ctx context.Context, events []redis.XMessage) error {
	ids := make([]string, 0, len(events))
	users := make(map[int]bool)
	seen := make(map[string]bool)
	var final, expired []*Log
	for _, event := range events {
		uid, err := strconv.Atoi(fmt.Sprint(event.Values["user"]))
		id, _ := event.Values["id"].(string)
		kind := event.Values["kind"]
		if err != nil || id == "" {
			common.SysError("invalid relay event " + event.ID)
			continue
		}
		if kind == "finished" || kind == "expired" {
			var payload relayLogEvent
			if err := common.UnmarshalJsonStr(fmt.Sprint(event.Values["data"]), &payload); err != nil || payload.UserId != uid {
				common.SysError("invalid relay snapshot " + event.ID)
				continue // keep invalid entries pending, without blocking other events
			}
			log := payload.Log
			log.UpstreamWindow = payload.Window
			log.Id, log.LifecycleID = 0, &id
			if kind == "expired" {
				log.Type, log.Status, log.FinishedAt = LogTypeInterrupted, "interrupted", time.Now().Unix()
				log.Content = leaseExpiredReason
				if event.Values["reason"] == "interrupt" {
					log.Content = relayShutdownReason
				}
				expired = append(expired, &log)
			} else if !seen[id] {
				final = append(final, &log)
				seen[id] = true
			}
		}
		ids = append(ids, event.ID)
		users[uid] = true
	}
	if len(ids) == 0 {
		return nil
	}
	if err := persistRelayLogs(final, false); err != nil {
		return err
	}
	if err := persistRelayLogs(expired, true); err != nil {
		return err
	}
	_, err := common.RDB.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.XAck(ctx, relayEvents, relayLogGroup, ids...)
		pipe.XDel(ctx, relayEvents, ids...)
		return nil
	})
	if err != nil {
		return err
	}
	for uid := range users {
		NotifyUsageLogChanged(uid)
	}
	return nil
}

func updateOwnedRelayLeases(ctx context.Context, action string) error {
	// Pipeline the script by SHA, independently of potentially slow SQL writes.
	if err := admissionScript.Load(ctx, common.RDB).Err(); err != nil {
		return err
	}
	pipe := common.RDB.Pipeline()
	defer pipe.Close()
	var err error
	runningRelays.Range(func(_, v any) bool {
		l := v.(relayLease)
		admissionScript.EvalSha(ctx, pipe, l.keys(), l.args(action, "")...)
		if pipe.Len() >= 500 {
			_, err = pipe.Exec(ctx)
		}
		return err == nil
	})
	if err != nil {
		return err
	}
	_, err = pipe.Exec(ctx)
	return err
}

func maintainRelayLeases(ctx context.Context) error {
	if err := updateOwnedRelayLeases(ctx, "renew"); err != nil {
		return err
	}
	now, err := common.RDB.Time(ctx).Result()
	if err != nil {
		return err
	}
	pipe := common.RDB.Pipeline()
	defer pipe.Close()
	for {
		ids, err := common.RDB.ZRangeByScore(ctx, relayLeases, &redis.ZRangeBy{Min: "-inf", Max: strconv.FormatInt(now.Unix(), 10), Count: 500}).Result()
		if err != nil || len(ids) == 0 {
			return err
		}
		for _, id := range ids {
			uid, _, _ := strings.Cut(id, ":")
			l := relayLease{id: id, uid: uid}
			admissionScript.EvalSha(ctx, pipe, l.keys(), l.args("expire", "")...)
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return err
		}
		if len(ids) < 500 {
			return nil
		}
	}
}

func runRelayWriter(ctx context.Context) {
	ticker := time.NewTicker(relayFlushInterval)
	defer ticker.Stop()
	ready := false
	var nextClaim time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if !ready {
				if err := ensureRelayStream(ctx); err != nil {
					common.SysError("relay stream init: " + err.Error())
					continue
				}
				ready = true
			}
			reclaim := now.After(nextClaim)
			if reclaim {
				nextClaim = now.Add(5 * time.Second)
			}
			if err := flushRelayEvents(ctx, reclaim); err != nil {
				if strings.Contains(err.Error(), "NOGROUP") {
					ready = false
				}
				common.SysError("relay log batch: " + err.Error())
			}
		}
	}
}

func startRelayWorkers(jobs *common.Scheduler) {
	ctx := jobs.Context
	jobs.Go(func() { runRelayWriter(ctx) })
	jobs.Go(func() { listenRelayWakes(ctx) })
	jobs.Go(func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := maintainRelayLeases(ctx); err != nil {
					common.SysError("relay heartbeat: " + err.Error())
				}
			}
		}
	})
}
