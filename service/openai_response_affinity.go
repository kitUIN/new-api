package service

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/samber/hot"
)

const codexResponseTTL = time.Hour

// Ownership is independent of the best-effort channel preference. Keep
// authorization records out of the configurable routing cache.
var codexOwners = sync.OnceValue(func() *cachex.HybridCache[int] {
	return cachex.NewHybridCache(cachex.HybridCacheConfig[int]{
		Namespace:    cachex.Namespace("new-api:codex_response_owner:v1"),
		Redis:        common.RDB,
		RedisEnabled: func() bool { return common.RedisEnabled && common.RDB != nil },
		RedisCodec:   cachex.IntCodec{},
		Memory: func() *hot.HotCache[string, int] {
			return hot.NewHotCache[string, int](hot.LRU, 100_000).WithTTL(codexResponseTTL).WithJanitor().Build()
		},
	})
})

func codexOwnerKey(info *relaycommon.RelayInfo, id string) string {
	return scopedCodexOwnerKey(info, id, 512)
}

func scopedCodexOwnerKey(info *relaycommon.RelayInfo, id string, maxLen int) string {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 || info.UserId <= 0 ||
		(info.TokenId <= 0 && !info.IsPlayground) || info.UsingGroup == "" || len(id) > maxLen || strings.TrimSpace(id) == "" {
		return ""
	}
	return fmt.Sprintf("%d:%d:%x", info.OpenAIAccountID, info.TokenId, sha256.Sum256([]byte(info.UsingGroup+"\x00"+id)))
}

func OwnsCodexResponse(info *relaycommon.RelayInfo, id string) bool {
	key := codexOwnerKey(info, id)
	if key == "" {
		return false
	}
	owner, found, err := codexOwners().Get(key)
	return err == nil && found && owner == info.UserId
}

// Keep only a digest of the opaque turn state. A late response on a previous
// attempt cannot transfer ownership to the next account or another API key.
func codexTurnStateKey(info *relaycommon.RelayInfo, state string) string {
	key := scopedCodexOwnerKey(info, state, 16<<10)
	if key == "" {
		return ""
	}
	return "turn:" + key
}

func BindCodexTurnState(info *relaycommon.RelayInfo, state string) bool {
	key := codexTurnStateKey(info, state)
	return key != "" && codexOwners().SetWithTTL(key, info.UserId, codexResponseTTL) == nil
}

func OwnsCodexTurnState(info *relaycommon.RelayInfo, state string) bool {
	key := codexTurnStateKey(info, state)
	if key == "" {
		return false
	}
	owner, found, err := codexOwners().Get(key)
	return err == nil && found && owner == info.UserId
}

// Store no prompts, response bodies or raw response IDs. A hit remains a
// preference subject to access, group, model and account availability checks.
func responseRouteKey(user, token int, group, model, id string) string {
	if user <= 0 || token <= 0 || group == "" || model == "" || id == "" || len(id) > 512 {
		return ""
	}
	return fmt.Sprintf("codex-response:%d:%d:%x", user, token, sha256.Sum256([]byte(group+"\x00"+model+"\x00"+id)))
}

func BindCodexResponse(info *relaycommon.RelayInfo, id string) {
	ownerKey := codexOwnerKey(info, id)
	if ownerKey == "" {
		return
	}
	if err := codexOwners().SetWithTTL(ownerKey, info.UserId, codexResponseTTL); err != nil {
		common.SysError("保存 OpenAI 响应归属失败")
		return
	}
	if info.ChannelId <= 0 {
		return
	}
	key := responseRouteKey(info.UserId, info.TokenId, info.UsingGroup, info.OriginModelName, id)
	if key != "" {
		_ = getChannelAffinityCache().SetWithTTL(key, info.ChannelId, codexResponseTTL)
	}
}

func preferredCodexChannel(c *gin.Context, group, model string) int {
	if c == nil {
		return 0
	}
	key := responseRouteKey(c.GetInt("id"), c.GetInt("token_id"), group, model, c.GetString("codex_previous_response"))
	if key == "" {
		return 0
	}
	id, ok, err := getChannelAffinityCache().Get(key)
	if err != nil || !ok {
		return 0
	}
	return id
}
