package service

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func TestCombinationOverflowPasses(t *testing.T) {
	setupRelaySessionTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	policy, enabled := setting.RelayConcurrencyJSON(), setting.GroupOverflowAtCapacityEnabled.Load()
	oldRedis, oldClient, oldLogs := common.RedisEnabled, common.RDB, common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB, common.LogConsumeEnabled = oldRedis, oldClient, oldLogs
		setting.GroupOverflowAtCapacityEnabled.Store(enabled)
		require.NoError(t, setting.UpdateRelayConcurrency(policy))
	})
	require.NoError(t, setting.UpdateRelayConcurrency(`{"user_default":0,"channel_default":8,"queue_limit":4}`))
	r := &groupCombinationRuntime{ModelName: "gpt-test"}
	for i, group := range []string{"group-a", "group-b", "group-c"} {
		ch := &model.Channel{Id: i + 1, Group: group, Status: common.ChannelStatusEnabled, Models: r.ModelName, Key: "test"}
		require.NoError(t, model.DB.Create(ch).Error)
		if i == 0 {
			r.SelectedChannel = ch
		}
		if i == 2 {
			require.NoError(t, ch.AddAbilities(nil))
		}
		r.Members = append(r.Members, ratio_setting.GroupCombinationMember{Group: group})
	}
	// The second channel in A must be tried before moving to B.
	backup := &model.Channel{Id: 4, Group: "group-a", Status: common.ChannelStatusEnabled, Models: r.ModelName, Key: "test"}
	require.NoError(t, model.DB.Create(backup).Error)
	require.NoError(t, backup.AddAbilities(nil))
	// One physical channel is also a member of the second group.
	require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 1, Group: "group-b", Model: r.ModelName, Enabled: true}).Error)
	for _, distributed := range []bool{false, true} {
		for _, atCapacity := range []bool{true, false} {
			t.Run(fmt.Sprintf("redis=%v/rotateFirst=%v", distributed, atCapacity), func(t *testing.T) {
				common.RedisEnabled = distributed
				if distributed {
					server := miniredis.RunT(t)
					client := redis.NewClient(&redis.Options{Addr: server.Addr()})
					common.RDB = client
					defer client.Close()
				}
				setting.GroupOverflowAtCapacityEnabled.Store(atCapacity)
				// Hold slots without waiting so all 32 running and 16 queued leases coexist.
				for i := 0; i <= 48; i++ {
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
					info := &relaycommon.RelayInfo{UserId: 100 + i, StartTime: time.Now()}
					route, err := r.reserve(c, info)
					defer model.FinishRequestLog(c, info, err)
					if i == 48 {
						require.NotNil(t, err)
						require.Equal(t, 429, err.StatusCode)
						break
					}
					require.Nil(t, err)
					want := i / 12
					if atCapacity {
						want = i / 8
						if i >= 32 {
							want = i % 4
						}
					}
					require.Equal(t, []int{0, 0, 1, 2}[want], route.index, "admission %d", i+1)
					require.Equal(t, []int{1, 4, 2, 3}[want], route.channel.Id)
				}
			})
		}
	}
}

func TestFixedGroupOverflowPasses(t *testing.T) {
	setupRelaySessionTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	oldPolicy, oldMode := setting.RelayConcurrencyJSON(), setting.GroupOverflowAtCapacityEnabled.Load()
	oldRedis, oldLogs := common.RedisEnabled, common.LogConsumeEnabled
	common.RedisEnabled, common.LogConsumeEnabled = false, false
	t.Cleanup(func() {
		common.RedisEnabled, common.LogConsumeEnabled = oldRedis, oldLogs
		setting.GroupOverflowAtCapacityEnabled.Store(oldMode)
		require.NoError(t, setting.UpdateRelayConcurrency(oldPolicy))
	})
	for id := 1; id <= 3; id++ {
		ch := &model.Channel{Id: id, Group: "fixed", Status: common.ChannelStatusEnabled, Models: "m", Key: "test", Priority: common.GetPointer(int64(4 - id))}
		if id == 2 {
			ch.OtherSettings = `{"client_restrictions":{"codex":"allow_only"}}`
		}
		require.NoError(t, model.DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}
	for _, tc := range []struct {
		rotate bool
		queue  int
		want   []int
	}{
		{true, 2, []int{1, 3, 1, 3, 1, 3}},
		{false, 2, []int{1, 1, 1, 3, 3, 3}},
		{true, 0, []int{1, 3}},
		{false, 0, []int{1, 3}},
	} {
		t.Run(fmt.Sprintf("rotate=%v/queue=%d", tc.rotate, tc.queue), func(t *testing.T) {
			setting.GroupOverflowAtCapacityEnabled.Store(tc.rotate)
			require.NoError(t, setting.UpdateRelayConcurrency(fmt.Sprintf(`{"channel_default":1,"user_default":1,"queue_limit":%d}`, tc.queue)))
			if tc.queue > 0 {
				// User 100's first request in fixed will wait on the user cap. It must
				// still count toward the channel's occupancy, even with no runner.
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
				info := &relaycommon.RelayInfo{UserId: 100, StartTime: time.Now()}
				slot, err := model.ReserveRelayRoute(c, info, "outside", 4, nil, false)
				defer model.FinishRequestLog(c, info, err)
				require.Nil(t, err)
				require.True(t, slot.Accepted)
			}
			for i := 0; i <= len(tc.want); i++ {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
				ch, group, err := CacheGetRandomSatisfiedChannel(&RetryParam{Ctx: c, TokenGroup: "fixed", ModelName: "m"})
				require.NoError(t, err)
				require.NotNil(t, ch)
				require.Equal(t, 1, ch.Id)
				_, combination := c.Get(ginKeyGroupCombinationRuntime)
				require.False(t, combination)
				common.SetContextKey(c, constant.ContextKeyChannelId, ch.Id)
				info := &relaycommon.RelayInfo{UserId: 100 + i, UsingGroup: group, OriginModelName: "m", StartTime: time.Now()}
				next, apiErr := ReserveGroupRoute(c, info)
				defer model.FinishRequestLog(c, info, apiErr)
				if i == len(tc.want) {
					require.NotNil(t, apiErr)
					require.Equal(t, 429, apiErr.StatusCode)
					break
				}
				require.Nil(t, apiErr)
				if next != nil {
					ch = next
				}
				require.Equal(t, tc.want[i], ch.Id, "admission %d", i+1)
				require.Equal(t, "fixed", info.UsingGroup)
				require.False(t, PendingGroupRoute(c))
			}
		})
	}
}

func TestCombinationContinuationDetection(t *testing.T) {
	for _, request := range []dto.Request{
		&dto.OpenAIResponsesRequest{PreviousResponseID: "resp_1"},
		&dto.OpenAIResponsesRequest{Conversation: []byte(`"conv_1"`)},
		&dto.OpenAIResponsesRequest{Input: []byte(`[{"type":"function_call_output"}]`)},
		&dto.GeneralOpenAIRequest{Messages: []dto.Message{{Role: "assistant"}}},
		&dto.ClaudeRequest{Messages: []dto.ClaudeMessage{{Role: "assistant"}}},
		&dto.GeminiChatRequest{Contents: []dto.GeminiChatContent{{Role: "model"}}},
	} {
		require.True(t, hasConversationHistory(request), "%T", request)
	}
	require.False(t, hasConversationHistory(&dto.OpenAIResponsesRequest{Input: []byte(`[{"role":"user","content":"hello"}]`)}))
}

// Simulate the worst first-turn interleaving deterministically: both requests
// read an unbound session, and B has room while the first request holds A.
func TestCombinationConcurrentSessionClaim(t *testing.T) {
	setupRelaySessionTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	ch := model.Channel{Id: 1, Group: "group-a", Models: "gpt-test", Status: common.ChannelStatusEnabled, Key: "test"}
	require.NoError(t, model.DB.Create(&ch).Error)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 2, Group: "group-b", Models: "gpt-test", Status: common.ChannelStatusEnabled, Key: "test"}).Error)
	oldPolicy, oldMode := setting.RelayConcurrencyJSON(), setting.GroupOverflowAtCapacityEnabled.Swap(true)
	oldRedis, oldClient, oldLogs := common.RedisEnabled, common.RDB, common.LogConsumeEnabled
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	common.RedisEnabled, common.RDB, common.LogConsumeEnabled = true, client, false
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB, common.LogConsumeEnabled = oldRedis, oldClient, oldLogs
		_ = client.Close()
		setting.GroupOverflowAtCapacityEnabled.Store(oldMode)
		require.NoError(t, setting.UpdateRelayConcurrency(oldPolicy))
	})
	require.NoError(t, setting.UpdateRelayConcurrency(`{"user_default":2,"channel_default":1}`))
	newRequest := func() (*gin.Context, *relaycommon.RelayInfo) {
		c := relaySessionTestContext(1, 10, "overlap")
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		_, err := PrepareRelaySession(c, "gpt-test")
		require.NoError(t, err)
		common.SetContextKey(c, constant.ContextKeyChannelId, 1)
		c.Set(ginKeyGroupCombinationRuntime, &groupCombinationRuntime{ModelName: "gpt-test", SelectedChannel: &ch, Members: []ratio_setting.GroupCombinationMember{{Group: "group-a"}, {Group: "group-b"}}})
		return c, &relaycommon.RelayInfo{UserId: 1, UsingGroup: "group-a", OriginModelName: "gpt-test", StartTime: time.Now()}
	}
	first, a := newRequest()
	next, b := newRequest()
	defer model.FinishRequestLog(first, a, nil)
	_, err := ReserveGroupRoute(first, a)
	require.Nil(t, err)
	require.Nil(t, BeginRelayLog(first, a))
	channel, err := ReserveGroupRoute(next, b)
	require.Nil(t, err)
	require.Nil(t, channel, "the concurrent first request must not send to B")
	require.Equal(t, "group-a", b.UsingGroup)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	next.Request = next.Request.WithContext(ctx)
	done := make(chan int, 1)
	go func() {
		defer close(done)
		e := BeginRelayLog(next, b)
		model.FinishRequestLog(next, b, e)
		if e == nil {
			done <- 200
			return
		}
		done <- e.StatusCode
	}()
	defer func() { cancel(); <-done }()
	count := func(scope string) int64 { return client.ZCard(context.Background(), "new-api:{relay}:"+scope).Val() }
	require.Eventually(t, func() bool { return count("channel:1:wait") == 1 }, time.Second, time.Millisecond*10)
	require.Zero(t, count("channel:2:run"))
	require.Zero(t, count("channel:2:wait"))
	cancel()
	require.Equal(t, 499, <-done)
	require.Zero(t, count("channel:1:wait"))
	require.Zero(t, count("user:1:wait"))
	model.FinishRequestLog(first, a, nil)
	require.Zero(t, count("channel:1:run"))
	require.Zero(t, count("user:1:run"))
}
