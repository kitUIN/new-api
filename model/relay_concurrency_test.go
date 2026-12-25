package model

import (
	"context"
	"github.com/QuantumNous/new-api/internal/admission"
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func setupRelayRedis(t *testing.T, policy string) *miniredis.Miniredis {
	t.Helper()
	truncateTables(t)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldDB, oldEnabled, oldPolicy, oldLogs := common.RDB, common.RedisEnabled, setting.RelayConcurrencyJSON(), common.LogConsumeEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled, common.LogConsumeEnabled = oldDB, oldEnabled, oldLogs
		_ = setting.UpdateRelayConcurrency(oldPolicy)
		_ = client.Close()
		runningRelays.Clear()
	})
	require.NoError(t, setting.UpdateRelayConcurrency(policy))
	require.NoError(t, ensureRelayStream(context.Background()))
	return server
}

func relayRequest(uid int, group string) (*gin.Context, *relaycommon.RelayInfo) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Set(common.RequestIdKey, "client-same")
	return c, &relaycommon.RelayInfo{UserId: uid, RequestId: "client-same", StartTime: time.Now(), UsingGroup: group, OriginModelName: "test-model"}
}

func TestRedisRelayLifecycle(t *testing.T) {
	setupRelayRedis(t, `{"user_default":1}`)
	ctx := context.Background()
	c, info := relayRequest(42, "g")
	require.Nil(t, BeginRequestLog(c, info, nil))
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Count(&count).Error)
	require.Zero(t, count)
	live, total, err := GetUserLogs(42, 0, 0, 0, "%model", "", 0, 10, "g", "", UsageLogFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, live, 1)
	require.NotEmpty(t, live[0].LiveID)
	rows, err := RefreshUsageLogs(32, nil, []string{live[0].LiveID})
	require.NoError(t, err)
	require.Empty(t, rows)
	changes, unsubscribe := SubscribeUsageLogs(42)
	defer unsubscribe()
	require.NoError(t, flushRelayEvents(ctx, true))
	require.Len(t, changes, 1)
	RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 33, ModelName: "test-model"})
	FinishRequestLog(c, info, nil)
	require.Zero(t, common.RDB.ZCard(ctx, relayAll).Val())
	batch, err := common.RDB.XRange(ctx, relayEvents, "-", "+").Result()
	require.NoError(t, err)
	require.Len(t, batch, 1)
	require.NoError(t, flushRelayEvents(ctx, false))
	require.NoError(t, commitRelayEvents(ctx, batch))
	require.Zero(t, common.RDB.XLen(ctx, relayEvents).Val())
	require.NoError(t, LOG_DB.Model(&Log{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	rows, err = RefreshUsageLogs(42, nil, []string{live[0].LiveID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, live[0].Id, rows[0].Id)
	require.EqualValues(t, 33, rows[0].Quota)
}

func TestRedisRelayQueueBoundaries(t *testing.T) {
	for _, groupFirst := range []bool{false, true} {
		t.Run(strconv.FormatBool(groupFirst), func(t *testing.T) {
			policy := `{"users":{"42":4}}`
			if groupFirst {
				policy = `{"users":{"42":4},"groups":{"g":4}}`
			}
			setupRelayRedis(t, policy)
			var running []*gin.Context
			for i := 0; i < 4; i++ {
				c, info := relayRequest(42, "g")
				require.Nil(t, BeginRequestLog(c, info, nil))
				running = append(running, c)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan *types.NewAPIError, 4)
			for i := 0; i < 4; i++ {
				c, info := relayRequest(42, "g")
				c.Request = c.Request.WithContext(ctx)
				go func() {
					err := BeginRequestLog(c, info, nil)
					if err == nil {
						RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 1})
					}
					FinishRequestLog(c, info, err)
					done <- err
				}()
			}
			require.Eventually(t, func() bool { return common.RDB.HLen(ctx, relayQueued).Val() == 4 }, 2*time.Second, 10*time.Millisecond)
			c, info := relayRequest(42, "g")
			err := BeginRequestLog(c, info, nil)
			require.NotNil(t, err)
			require.Equal(t, 429, err.StatusCode)
			if groupFirst {
				require.Equal(t, "“g”分组并发达到限制上限4/4", err.Error())
			} else {
				require.Equal(t, "用户并发限制达到上限4/4", err.Error())
			}
			FinishRequestLog(c, info, err)
			RecordConsumeLog(running[0], 42, RecordConsumeLogParams{Quota: 30})
			for range 4 {
				select {
				case err := <-done:
					require.Nil(t, err)
				case <-time.After(3 * time.Second):
					t.Fatal("queue stalled")
				}
			}
			for _, c := range running[1:] {
				RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 30})
			}
			require.NoError(t, flushRelayEvents(ctx, false))
			var rows []Log
			require.NoError(t, LOG_DB.Find(&rows).Error)
			require.Len(t, rows, 9)
			var queued, limited int
			for _, log := range rows {
				if log.Type == LogTypeRateLimited {
					limited++
				}
				if log.Quota == 1 {
					queued++
					require.Positive(t, gjson.Get(log.Other, "concurrency_queue_ms").Int())
				}
			}
			require.Equal(t, 4, queued)
			require.Equal(t, 1, limited)
		})
	}
}

func TestRedisRelayRerouteAndCancelWithoutLogs(t *testing.T) {
	setupRelayRedis(t, `{"groups":{"first":1,"final":1},"user_default":1}`)
	common.LogConsumeEnabled = false
	c, info := relayRequest(42, "combo")
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "first")
	require.Nil(t, BeginRequestLog(c, info, nil))
	old := pendingLog(c).Lease.scopes()
	info.UsingGroup = "final"
	require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 2}))
	keys := pendingLog(c).Lease.scopes()
	ctx := context.Background()
	require.Zero(t, common.RDB.ZCard(ctx, old[0]+":run").Val())
	require.EqualValues(t, 1, common.RDB.ZCard(ctx, keys[0]+":run").Val())
	waiter, other := relayRequest(43, "final")
	timeout, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	waiter.Request = waiter.Request.WithContext(timeout)
	apiErr := BeginRequestLog(waiter, other, nil)
	require.NotNil(t, apiErr)
	FinishRequestLog(waiter, other, apiErr)
	FinishRequestLog(c, info, nil)
	require.Zero(t, common.RDB.ZCard(ctx, keys[0]+":wait").Val())
	require.Zero(t, common.RDB.ZCard(ctx, keys[1]+":run").Val())
	require.Zero(t, common.RDB.XLen(ctx, relayEvents).Val())
}

func TestRelayChannelDefaultAcrossGroups(t *testing.T) {
	for _, distributed := range []bool{false, true} {
		t.Run("redis="+strconv.FormatBool(distributed), func(t *testing.T) {
			if distributed {
				setupRelayRedis(t, `{}`)
			} else {
				oldPolicy, oldLogs := setting.RelayConcurrencyJSON(), common.LogConsumeEnabled
				t.Cleanup(func() {
					common.LogConsumeEnabled = oldLogs
					_ = setting.UpdateRelayConcurrency(oldPolicy)
				})
				require.NoError(t, setting.UpdateRelayConcurrency(`{}`))
			}
			common.LogConsumeEnabled = false
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			var wg sync.WaitGroup
			defer func() { cancel(); wg.Wait() }()
			request := func(uid, channel int) (*gin.Context, *relaycommon.RelayInfo) {
				c, info := relayRequest(uid, strconv.Itoa(uid%3))
				common.SetContextKey(c, constant.ContextKeyChannelId, channel)
				c.Request = c.Request.WithContext(ctx)
				return c, info
			}
			for i := 1; i <= 8; i++ {
				c, info := request(i, 17)
				require.Nil(t, BeginRequestLog(c, info, nil))
				defer FinishRequestLog(c, info, nil)
			}
			for i := 9; i <= 12; i++ {
				c, info := request(i, 17)
				wg.Add(1)
				go func() {
					defer wg.Done()
					err := BeginRequestLog(c, info, nil)
					FinishRequestLog(c, info, err)
				}()
			}
			key := relayPrefix + "channel:17"
			require.Eventually(t, func() bool {
				if distributed {
					return common.RDB.ZCard(ctx, key+":wait").Val() == 4
				}
				localRelays.Lock()
				defer localRelays.Unlock()
				return len(localRelays.scopes[key].waiting) == 4
			}, 2*time.Second, 10*time.Millisecond)
			c, info := request(13, 17)
			err := BeginRequestLog(c, info, nil)
			FinishRequestLog(c, info, err)
			require.NotNil(t, err)
			require.Equal(t, 429, err.StatusCode)
			require.Equal(t, "渠道并发限制达到上限8/8", err.Error())
			other, next := request(13, 18)
			require.Nil(t, BeginRequestLog(other, next, nil))
			FinishRequestLog(other, next, nil)
			cancel()
			wg.Wait()
			if distributed {
				require.Zero(t, common.RDB.ZCard(context.Background(), key+":wait").Val())
				require.Zero(t, common.RDB.ZCard(context.Background(), key+":order").Val())
			}
		})
	}
}

func TestRedisRelaySameGroupChannelRebind(t *testing.T) {
	setupRelayRedis(t, `{"group_default":5,"users":{"42":1},"channels":{"7":0,"8":0}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	first, a := relayRequest(41, "g")
	common.SetContextKey(first, constant.ContextKeyChannelId, 8)
	common.SetContextKey(first, constant.ContextKeyChannelConcurrency, common.GetPointer(1))
	require.Nil(t, BeginRequestLog(first, a, nil))
	defer FinishRequestLog(first, a, nil)
	retry, b := relayRequest(42, "g")
	retry.Request = retry.Request.WithContext(ctx)
	common.SetContextKey(retry, constant.ContextKeyChannelId, 7)
	common.SetContextKey(retry, constant.ContextKeyChannelConcurrency, common.GetPointer(2))
	(&UserBase{ConcurrencyLimit: common.GetPointer(0)}).WriteContext(retry)
	require.Nil(t, BeginRequestLog(retry, b, nil))
	count := func(key string) int64 { return common.RDB.ZCard(ctx, relayPrefix+key).Val() }
	require.EqualValues(t, 1, count("channel:7:run"))
	require.Zero(t, count("user:42:run"))
	done := make(chan struct{})
	var apiErr *types.NewAPIError
	go func() {
		defer close(done)
		apiErr = RebindRelayRoute(retry, b, &Channel{Id: 8, ConcurrencyLimit: common.GetPointer(1)})
	}()
	defer func() { cancel(); <-done; FinishRequestLog(retry, b, apiErr) }()
	require.Eventually(t, func() bool { return count("channel:8:wait") == 1 }, time.Second, 10*time.Millisecond)
	require.Zero(t, count("channel:7:run"))
	require.EqualValues(t, 1, count("group:g:run"))
	FinishRequestLog(first, a, nil)
	<-done
	require.Nil(t, apiErr)
	require.Positive(t, pendingLog(retry).Waited)
	require.Equal(t, 8, pendingLog(retry).log.ChannelId)
	require.EqualValues(t, 1, count("channel:8:run"))
	FinishRequestLog(retry, b, nil)
	require.Zero(t, count("channel:8:run"))
	require.Zero(t, count("group:g:run"))
}

func TestRedisRelayTracksUnlimitedChannelForHealth(t *testing.T) {
	setupRelayRedis(t, `{"user_default":0,"channel_default":0}`)
	common.LogConsumeEnabled = false
	c, info := relayRequest(42, "g")
	common.SetContextKey(c, constant.ContextKeyChannelId, 2)
	require.Nil(t, BeginRequestLog(c, info, nil))
	defer FinishRequestLog(c, info, nil)
	lease := pendingLog(c).Lease
	_, registered := runningRelays.Load(lease.id)
	require.True(t, registered)
	require.EqualValues(t, 1, common.RDB.ZCard(context.Background(), relayChannelScope(2)+":run").Val())
	require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 3, ConcurrencyLimit: common.GetPointer(1)}))
	key := relayPrefix + "channel:3:run"
	require.EqualValues(t, 1, common.RDB.ZCard(context.Background(), key).Val())
	FinishRequestLog(c, info, nil)
	require.Zero(t, common.RDB.ZCard(context.Background(), key).Val())
}

func TestRedisRelayExpiredThenLateSettlement(t *testing.T) {
	server := setupRelayRedis(t, `{"user_default":1}`)
	ctx := context.Background()
	now := time.Now()
	server.SetTime(now)
	c, info := relayRequest(42, "g")
	require.Nil(t, BeginRequestLog(c, info, nil))
	server.SetTime(now.Add(90 * time.Second))
	require.NoError(t, maintainRelayLeases(ctx))
	runningRelays.Delete(pendingLog(c).Lease.id)
	server.SetTime(now.Add(125 * time.Second))
	require.NoError(t, maintainRelayLeases(ctx))
	require.EqualValues(t, 1, common.RDB.ZCard(ctx, relayAll).Val())
	server.SetTime(now.Add(220 * time.Second))
	require.NoError(t, maintainRelayLeases(ctx))
	require.Zero(t, common.RDB.ZCard(ctx, relayAll).Val())
	require.NoError(t, flushRelayEvents(ctx, false))
	var row Log
	require.NoError(t, LOG_DB.First(&row).Error)
	require.Equal(t, LogTypeInterrupted, row.Type)
	RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 25})
	require.NoError(t, flushRelayEvents(ctx, false))
	var rows []Log
	require.NoError(t, LOG_DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.EqualValues(t, 25, rows[0].Quota)
}

func resetRelayShutdown() {
	relayAdmission.Lock()
	relayAdmission.stopping = false
	relayAdmission.Unlock()
}

func TestRedisRelayCleanupAfterUnconfirmedRebind(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		t.Run("shutdown="+strconv.FormatBool(shutdown), func(t *testing.T) {
			server := setupRelayRedis(t, `{"group_default":1,"channel_default":1}`)
			t.Cleanup(resetRelayShutdown)
			common.LogConsumeEnabled = false
			ctx := context.Background()
			c, info := relayRequest(42, "old")
			common.SetContextKey(c, constant.ContextKeyChannelId, 7)
			require.Nil(t, BeginRequestLog(c, info, nil))
			old := pendingLog(c).Lease
			server.SetError("ERR rebind unavailable")
			info.UsingGroup = "new"
			apiErr := RebindRelayRoute(c, info, &Channel{Id: 8})
			server.SetError("")
			require.NotNil(t, apiErr)
			if shutdown {
				require.NoError(t, ShutdownRelayRequests(ctx))
			} else {
				FinishRequestLog(c, info, apiErr)
			}
			for _, scope := range old.scopes() {
				require.Zero(t, common.RDB.ZCard(ctx, scope+":run").Val())
			}
		})
	}
}

func TestRedisRelayShutdownReleasesOnlyOwnedSlots(t *testing.T) {
	for _, logs := range []bool{true, false} {
		t.Run("logs="+strconv.FormatBool(logs), func(t *testing.T) {
			setupRelayRedis(t, `{"group_default":2,"user_default":2,"channel_default":2,"queue_limit":1}`)
			t.Cleanup(resetRelayShutdown)
			common.LogConsumeEnabled = logs
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			request := func() (*gin.Context, *relaycommon.RelayInfo) {
				c, info := relayRequest(42, "g")
				c.Request = c.Request.WithContext(ctx)
				common.SetContextKey(c, constant.ContextKeyChannelId, 7)
				return c, info
			}
			peer, other := request()
			require.Nil(t, BeginRequestLog(peer, other, nil))
			peerLease := pendingLog(peer).Lease
			runningRelays.Delete(peerLease.id) // A different worker owns this request.
			current, info := request()
			require.Nil(t, BeginRequestLog(current, info, nil))

			// A retry queues on the busy channel. The old route must not be
			// used to clean up its new group, channel and FIFO positions.
			waiter, retry := relayRequest(43, "old")
			waiter.Request = waiter.Request.WithContext(ctx)
			common.SetContextKey(waiter, constant.ContextKeyChannelId, 8)
			require.Nil(t, BeginRequestLog(waiter, retry, nil))
			retry.UsingGroup = "g"
			done := make(chan struct{})
			var apiErr *types.NewAPIError
			go func() {
				defer close(done)
				apiErr = RebindRelayRoute(waiter, retry, &Channel{Id: 7})
			}()
			defer func() { cancel(); <-done }()
			require.Eventually(t, func() bool {
				return common.RDB.ZCard(ctx, relayChannelScope(7)+":wait").Val() == 1
			}, time.Second, 10*time.Millisecond)

			reserved, probe := relayRequest(44, "probe")
			slot, err := ReserveRelayRoute(reserved, probe, "probe", 9, nil, true)
			require.Nil(t, err)
			require.True(t, slot.Accepted)
			require.NoError(t, ShutdownRelayRequests(ctx))
			<-done
			require.ErrorIs(t, apiErr, errRelayShutdown)
			require.Equal(t, "interrupted", RelayInterruptionStatus(waiter, retry, apiErr))
			require.NoError(t, ShutdownRelayRequests(ctx))
			require.NoError(t, maintainRelayLeases(ctx))

			for _, scope := range peerLease.scopes() {
				require.Equal(t, []string{peerLease.id}, common.RDB.ZRange(ctx, scope+":run", 0, -1).Val())
			}
			for _, scope := range pendingLog(waiter).Lease.scopes() {
				require.Zero(t, common.RDB.ZCard(ctx, scope+":wait").Val())
				require.Zero(t, common.RDB.ZCard(ctx, scope+":order").Val())
			}
			for _, scope := range pendingLog(reserved).Lease.scopes() {
				require.Zero(t, common.RDB.ZCard(ctx, scope+":run").Val())
			}
			counts := map[int]int64{7: 0, 8: 0, 9: 0}
			require.NoError(t, readChannelOccupancy(counts))
			require.Equal(t, map[int]int64{7: 1, 8: 0, 9: 0}, counts)
			require.Zero(t, common.RDB.HLen(ctx, relayQueued).Val())
			if !logs {
				require.Zero(t, common.RDB.XLen(ctx, relayEvents).Val())
				return
			}
			for _, key := range []string{relayLeases, relayAll, relayPrefix + "own:42"} {
				require.Equal(t, []string{peerLease.id}, common.RDB.ZRange(ctx, key, 0, -1).Val())
			}
			require.Equal(t, []string{peerLease.id}, common.RDB.HKeys(ctx, relayLive).Val())
			require.NoError(t, flushRelayEvents(ctx, false))
			var rows []Log
			require.NoError(t, LOG_DB.Find(&rows).Error)
			require.Len(t, rows, 2)
			for _, row := range rows {
				require.Equal(t, LogTypeInterrupted, row.Type)
				require.Equal(t, relayShutdownReason, row.Content)
				require.Zero(t, row.Quota)
			}
			RecordConsumeLog(current, info.UserId, RecordConsumeLogParams{Quota: 23})
			require.NoError(t, flushRelayEvents(ctx, false))
			var settled Log
			require.NoError(t, LOG_DB.Where("user_id = ?", info.UserId).First(&settled).Error)
			require.Equal(t, LogTypeConsume, settled.Type)
			require.EqualValues(t, 23, settled.Quota)
		})
	}
}

func TestRedisRelayBatchWriter(t *testing.T) {
	setupRelayRedis(t, `{"group_default":2,"user_default":1}`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Optional integration run against a dedicated empty Redis instance.
	if addr := os.Getenv("RELAY_TEST_REDIS_ADDR"); addr != "" {
		client := redis.NewClient(&redis.Options{Addr: addr})
		defer client.Close()
		count, err := client.DBSize(ctx).Result()
		require.NoError(t, err)
		require.Zero(t, count, "use a disposable empty Redis instance")
		common.RDB = client
	}
	c, info := relayRequest(42, "target")
	d, other := relayRequest(43, "target")
	require.Nil(t, BeginRequestLog(c, info, nil))
	require.Nil(t, BeginRequestLog(d, other, nil))
	require.NoError(t, maintainRelayLeases(ctx))
	logs, total, err := GetAllLogs(0, 0, 0, "", "", 0, 1, 0, "target", "", UsageLogFilter{})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.EqualValues(t, 2, total)
	RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 7})
	RecordConsumeLog(d, 43, RecordConsumeLogParams{Quota: 9})
	count := func() int64 { var n int64; LOG_DB.Model(&Log{}).Count(&n); return n }
	require.Zero(t, count())
	done := make(chan struct{})
	started := time.Now()
	go func() { defer close(done); runRelayWriter(ctx) }()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool { return count() == 2 && common.RDB.XLen(ctx, relayEvents).Val() == 0 }, 4*time.Second, 10*time.Millisecond)
	require.GreaterOrEqual(t, time.Since(started), 200*time.Millisecond)
}

func TestLocalRelayQueueAndCancel(t *testing.T) {
	truncateTables(t)
	oldPolicy := setting.RelayConcurrencyJSON()
	t.Cleanup(func() { _ = setting.UpdateRelayConcurrency(oldPolicy) })
	require.NoError(t, setting.UpdateRelayConcurrency(`{"group_default":1,"queue_limit":1}`))
	c, info := relayRequest(10, "first")
	require.Nil(t, BeginRequestLog(c, info, nil))
	defer FinishRequestLog(c, info, nil)
	w, waiting := relayRequest(11, "first")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Request = w.Request.WithContext(ctx)
	done := make(chan struct{})
	go func() { defer close(done); e := BeginRequestLog(w, waiting, nil); FinishRequestLog(w, waiting, e) }()
	require.Eventually(t, func() bool { var n int64; LOG_DB.Model(&Log{}).Where("status = ?", "queued").Count(&n); return n == 1 }, time.Second, 10*time.Millisecond)
	r, refused := relayRequest(12, "first")
	apiErr := BeginRequestLog(r, refused, nil)
	require.NotNil(t, apiErr)
	require.Equal(t, 429, apiErr.StatusCode)
	FinishRequestLog(r, refused, apiErr)
	cancel()
	<-done
	var row Log
	require.NoError(t, LOG_DB.Where("user_id = ?", 11).First(&row).Error)
	require.Equal(t, logUserInterrupted, row.Status)
	require.Positive(t, gjson.Get(row.Other, "concurrency_queue_ms").Int())
	interval := gjson.Get(row.Other, "concurrency_queue_intervals.0")
	start, end := interval.Get("start_at").Time(), interval.Get("end_at").Time()
	require.False(t, start.IsZero())
	require.True(t, end.After(start))
	require.Equal(t, max(int64(1), end.Sub(start).Milliseconds()), gjson.Get(row.Other, "concurrency_queue_ms").Int())
}

func TestRedisRelayMixedPageAndReclaim(t *testing.T) {
	server := setupRelayRedis(t, `{"groups":{"selected":1}}`)
	now := time.Now()
	server.SetTime(now)
	ctx := context.Background()
	old := &Log{UserId: 42, Type: LogTypeConsume, CreatedAt: now.Unix() - 5}
	require.NoError(t, LOG_DB.Create(old).Error)
	c, info := relayRequest(42, "selected")
	info.StartTime = now
	common.SetContextKey(c, constant.ContextKeyGroupCombination, "parent")
	require.Nil(t, BeginRequestLog(c, info, nil))
	require.EqualValues(t, 1, common.RDB.ZCard(ctx, relayPrefix+"group:selected:run").Val())
	require.Zero(t, common.RDB.ZCard(ctx, relayPrefix+"group:parent:run").Val())
	for i := 0; i < 2; i++ {
		page, total, err := GetUserLogs(42, 0, now.Unix()-10, now.Unix(), "", "", i, 1, "", "", UsageLogFilter{})
		require.NoError(t, err)
		require.EqualValues(t, 2, total)
		require.Len(t, page, 1)
		if i == 0 {
			require.Equal(t, LogTypePending, page[0].Type)
		} else {
			require.Equal(t, old.Id, page[0].Id)
		}
	}
	_, total, err := GetUserLogs(42, LogTypePending, 0, now.Unix()-1, "", "", 0, 1, "", "", UsageLogFilter{})
	require.NoError(t, err)
	require.Zero(t, total)
	RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 31})
	_, err = common.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{Group: relayLogGroup, Consumer: "dead-worker", Streams: []string{relayEvents, ">"}, Block: -1}).Result()
	require.NoError(t, err)
	server.SetTime(now.Add(31 * time.Second))
	require.NoError(t, flushRelayEvents(ctx, true))
	var n int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("quota = ?", money.USD(31)).Count(&n).Error)
	require.EqualValues(t, 1, n)
}

func TestRedisGroupQueueAcrossUsers(t *testing.T) {
	setupRelayRedis(t, `{"group_default":1,"user_default":4,"queue_limit":1}`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, i := relayRequest(21, "g")
	require.Nil(t, BeginRequestLog(c, i, nil))
	defer FinishRequestLog(c, i, nil)
	w, j := relayRequest(22, "g")
	w.Request = w.Request.WithContext(ctx)
	finished := make(chan struct{})
	go func() { defer close(finished); err := BeginRequestLog(w, j, nil); FinishRequestLog(w, j, err) }()
	defer func() { cancel(); <-finished }()
	require.Eventually(t, func() bool { return common.RDB.HLen(ctx, relayQueued).Val() == 1 }, time.Second, 10*time.Millisecond)
	r, k := relayRequest(23, "g")
	refused := BeginRequestLog(r, k, nil)
	require.NotNil(t, refused)
	require.Equal(t, "“g”分组并发达到限制上限1/1", refused.Error())
	FinishRequestLog(r, k, refused)
	page, total, err := GetUserLogs(22, 7, 0, 0, "", "", 0, 1, "", "", UsageLogFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, page, 1)
	require.Equal(t, "queued", page[0].Status)
	require.Positive(t, gjson.Get(page[0].Other, "concurrency_queue_ms").Int())
	interval := gjson.Get(page[0].Other, "concurrency_queue_intervals.0")
	require.False(t, interval.Get("start_at").Time().IsZero())
	require.False(t, interval.Get("end_at").Exists())
}

func TestRelayRoutingOptions(t *testing.T) {
	setupBillingCostTest(t)
	require.NoError(t, DB.AutoMigrate(&Option{}))
	oldOptions := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = oldOptions })
	for key, option := range map[string]*atomic.Bool{
		"GroupOverflowAtCapacityEnabled":          &setting.GroupOverflowAtCapacityEnabled,
		"SessionRerouteOnTokenGroupChangeEnabled": &setting.SessionRerouteOnTokenGroupChangeEnabled,
	} {
		t.Run(key, func(t *testing.T) {
			previous := option.Load()
			t.Cleanup(func() { option.Store(previous) })
			for _, enabled := range []bool{true, false} {
				require.NoError(t, UpdateOption(key, strconv.FormatBool(enabled)))
				require.Equal(t, enabled, option.Load())
				var saved Option
				require.NoError(t, DB.Where(&Option{Key: key}).First(&saved).Error)
				option.Store(!enabled)
				require.NoError(t, updateOptionMap(saved.Key, saved.Value))
				require.Equal(t, enabled, option.Load())
			}
		})
	}
}

// Each queued admission counts against every capped dimension, even when
// only one is the bottleneck. No goroutines or timing assumptions are needed.
func TestRelaySharedQueuePositions(t *testing.T) {
	for _, distributed := range []bool{false, true} {
		t.Run("redis="+strconv.FormatBool(distributed), func(t *testing.T) {
			setupRelayRedis(t, `{"group_default":1,"user_default":1,"channel_default":1,"queue_limit":2}`)
			common.RedisEnabled, common.LogConsumeEnabled = distributed, false
			newRequest := func(user int, group string, channel int) *pendingUsageLog {
				p := &pendingUsageLog{Session: admission.Session[relayLease]{Lease: newRelayLease(user)}, log: Log{UserId: user}}
				p.Lease.group, p.Lease.channelID, p.Lease.tracked = group, channel, true
				t.Cleanup(func() { require.NoError(t, p.release(nil)) })
				return p
			}
			c, _ := relayRequest(1, "g")
			check := func(p *pendingUsageLog, want int) {
				t.Helper()
				limits, limitErr := p.limits(c, nil)
				require.Nil(t, limitErr)
				result, err := p.tryAdmission(context.Background(), limits, nil, false)
				require.Nil(t, err)
				require.Equal(t, want, result)
			}
			first := newRequest(1, "a", 1)
			check(first, 1)
			// Channel 1 is full. Waiting on it must also reserve a position
			// in group b and for user 2, whichever channel they try next.
			waiter := newRequest(2, "b", 1)
			check(waiter, 0)
			byUser := newRequest(2, "c", 2)
			byGroup := newRequest(3, "b", 3)
			check(byUser, 0)
			check(byGroup, 0)
			byChannel := newRequest(4, "d", 2)
			check(byChannel, 0)
			check(newRequest(2, "b", 1), 0)
			check(newRequest(5, "b", 5), -1)
			check(newRequest(2, "f", 5), -2)
			check(newRequest(6, "f", 1), -3)
			require.NoError(t, first.release(nil))
			check(byUser, 0)
			check(waiter, 1)
			check(byGroup, 0)
			require.NoError(t, waiter.release(nil))
			check(byGroup, 1)
			check(byUser, 1)
			check(byChannel, 0)
			require.NoError(t, byUser.release(nil))
			check(byChannel, 1)
		})
	}
}

func TestRelayZeroQueueLimit(t *testing.T) {
	for _, distributed := range []bool{false, true} {
		t.Run("redis="+strconv.FormatBool(distributed), func(t *testing.T) {
			setupRelayRedis(t, `{"channel_default":1,"queue_limit":0}`)
			common.RedisEnabled, common.LogConsumeEnabled = distributed, false
			first, info := relayRequest(1, "a")
			common.SetContextKey(first, constant.ContextKeyChannelId, 7)
			require.Nil(t, BeginRequestLog(first, info, nil))
			defer FinishRequestLog(first, info, nil)
			second, next := relayRequest(2, "b")
			slot, err := ReserveRelayRoute(second, next, "b", 7, nil, true)
			defer FinishRequestLog(second, next, err)
			require.NotNil(t, err)
			require.Equal(t, 429, err.StatusCode)
			require.Equal(t, -1, slot.QueueDepth)
			require.False(t, slot.Accepted)
		})
	}
}

func TestOpenAIAccountConcurrencyAcrossChannels(t *testing.T) {
	for _, distributed := range []bool{false, true} {
		t.Run(strconv.FormatBool(distributed), func(t *testing.T) {
			setupRelayRedis(t, `{"user_default":0,"channel_default":3,"queue_limit":0}`)
			common.RedisEnabled = distributed
			common.LogConsumeEnabled = false
			require.NoError(t, DB.AutoMigrate(&OpenAIAccount{}))
			a := OpenAIAccount{Identity: "test-" + t.Name(), ConcurrencyLimit: common.GetPointer(1)}
			require.NoError(t, DB.Create(&a).Error)
			t.Cleanup(func() { DB.Delete(&a) })
			c, info := relayRequest(1, "g")
			c.Set("channel_id", 1)
			common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, a.ID)
			require.Nil(t, BeginRequestLog(c, info, nil))
			defer FinishRequestLog(c, info, nil)
			second, next := relayRequest(2, "other")
			slot, err := ReserveRelayRoute(second, next, "other", 2, nil, true, a.ID)
			require.False(t, slot.Accepted)
			require.NotNil(t, err)
			require.Equal(t, 429, err.StatusCode)
			require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 3}))
			slot, err = ReserveRelayRoute(second, next, "other", 2, nil, true, a.ID)
			require.Nil(t, err)
			require.True(t, slot.Accepted)
			FinishRequestLog(second, next, nil)
			third, last := relayRequest(3, "other")
			slot, err = ReserveRelayRoute(third, last, "other", 2, nil, true, a.ID)
			require.Nil(t, err)
			require.True(t, slot.Accepted)
			FinishRequestLog(third, last, nil)
		})
	}
}

func TestRedisIndependentAdmissionClients(t *testing.T) {
	server := setupRelayRedis(t, `{"group_default":1,"user_default":1}`)
	addr := os.Getenv("RELAY_TEST_REDIS_ADDR")
	if addr == "" {
		addr = server.Addr()
	}
	one := redis.NewClient(&redis.Options{Addr: addr, DB: 2})
	two := redis.NewClient(&redis.Options{Addr: addr, DB: 2})
	defer one.Close()
	defer two.Close()
	ctx := t.Context()
	require.Zero(t, one.DBSize(ctx).Val())
	a, b := newRelayLease(601), newRelayLease(602)
	a.group, b.group = "shared", "shared"
	admit := func(client *redis.Client, l relayLease) int {
		args := append(l.args("admit", ""), 1, 1, 0, "", "", time.Now().UnixMilli(), time.Now().Unix(), false, 0, 0, "")
		n, err := admissionScript.Run(ctx, client, l.keys(), args...).Int()
		require.NoError(t, err)
		return n
	}
	require.Equal(t, 1, admit(one, a))
	require.Negative(t, admit(two, b))
	require.NoError(t, one.Close())
	require.Negative(t, admit(two, b))
	require.NoError(t, admissionScript.Run(ctx, two, a.keys(), a.args("finish", "")...).Err())
	require.Equal(t, 1, admit(two, b))
	require.NoError(t, admissionScript.Run(ctx, two, b.keys(), b.args("finish", "")...).Err())
	require.Zero(t, two.ZCard(ctx, relayGroupScope("shared")+":run").Val())
}
