package channel

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
)

// Only idle, completed sockets are visible to other requests. Never keep a
// request, response, Gin context, credential or image in an idle entry.
const (
	maxIdleResponsesSockets  = 128
	maxIdlePerWSChannel      = 16
	responsesSocketIdle      = 2 * time.Minute
	responsesSocketLifetime  = 55 * time.Minute
	maxResponsesHistoryItems = 65536
)

type wsDigest = [sha256.Size]byte

type wsContinuation struct {
	channelID      int
	scope, options wsDigest
	history        wsDigest
	count          int // zero disables automatic history matching, not explicit continuation
}

type idleResponsesSocket struct {
	wsContinuation
	conn          *websocket.Conn
	responseID    string
	born, expires time.Time
	limit         int64
	timer         *time.Timer
}

type responsesSocketPool struct {
	mu   sync.Mutex
	idle map[*idleResponsesSocket]struct{}
}

var upstreamResponsesSockets = responsesSocketPool{idle: make(map[*idleResponsesSocket]struct{})}

func (p *responsesSocketPool) discard(s *idleResponsesSocket) {
	p.mu.Lock()
	_, idle := p.idle[s]
	delete(p.idle, s)
	p.mu.Unlock()
	if idle {
		_ = s.conn.Close()
	}
}

func (p *responsesSocketPool) put(s *idleResponsesSocket) {
	now := time.Now()
	s.expires = now.Add(responsesSocketIdle)
	if end := s.born.Add(responsesSocketLifetime); end.Before(s.expires) {
		s.expires = end
	}
	p.mu.Lock()
	if !now.Before(s.expires) {
		p.mu.Unlock()
		_ = s.conn.Close()
		return
	}
	// Leave room for active requests on upstream services that cap connections
	// per key. Evict an old idle lease rather than pinning the first sessions.
	count := 0
	var oldest, channelOldest *idleResponsesSocket
	for other := range p.idle {
		if oldest == nil || other.expires.Before(oldest.expires) {
			oldest = other
		}
		if other.channelID == s.channelID {
			count++
			if channelOldest == nil || other.expires.Before(channelOldest.expires) {
				channelOldest = other
			}
		}
	}
	var evict *idleResponsesSocket
	if count >= maxIdlePerWSChannel {
		evict = channelOldest
	} else if len(p.idle) >= maxIdleResponsesSockets {
		evict = oldest
	}
	if evict != nil {
		delete(p.idle, evict)
		evict.timer.Stop()
	}
	p.idle[s] = struct{}{}
	s.timer = time.AfterFunc(time.Until(s.expires), func() { p.discard(s) })
	p.mu.Unlock()
	if evict != nil {
		_ = evict.conn.Close()
	}
}

// Take exclusive ownership. A concurrent request or a branch with different
// history gets a new connection rather than waiting on a running generation.
func (p *responsesSocketPool) take(turn *wsContinuation, parent string, prefixes []wsDigest) *idleResponsesSocket {
	p.mu.Lock()
	defer p.mu.Unlock()
	var best *idleResponsesSocket
	now := time.Now()
	for s := range p.idle {
		if s.scope != turn.scope || !now.Before(s.expires) {
			continue
		}
		if parent != "" {
			if s.responseID == parent {
				best = s
				break
			}
			continue
		}
		if s.count > 0 && s.count < len(prefixes) && s.options == turn.options &&
			prefixes[s.count-1] == s.history && (best == nil || s.count > best.count) {
			best = s
		}
	}
	if best != nil {
		delete(p.idle, best)
		best.timer.Stop()
	}
	return best
}

// A Responses output message has server-only decorations which plain Chat
// messages and some Responses clients omit. Normalize a single plain text
// part and tool calls with a stable call_id. Never drop reasoning, nonempty
// annotations, tool outputs or extra fields.
func wsItemDigest(item gjson.Result) wsDigest {
	raw := common.StringToByteSlice(item.Raw)
	if len(raw) > 1<<20 {
		return sha256.Sum256(raw)
	}
	kind := item.Get("type").Str
	isTool := (kind == "function_call" || kind == "custom_tool_call") && item.Get("call_id").Str != ""
	if !isTool && (item.Get("role").Str != "assistant" || (kind != "" && kind != "message")) {
		return sha256.Sum256(raw)
	}
	var msg map[string]json.RawMessage
	if common.Unmarshal(raw, &msg) != nil {
		return sha256.Sum256(raw)
	}
	if string(msg["type"]) == `"message"` {
		delete(msg, "type")
	}
	if string(msg["status"]) == `"completed"` {
		delete(msg, "status")
	}
	delete(msg, "id")
	content := item.Get("content")
	if !isTool && content.IsArray() && content.Get("#").Int() == 1 {
		part := content.Get("0")
		if part.Get("type").Str == "output_text" && part.Get("text").Type == gjson.String {
			fields := part.Map()
			for _, k := range []string{"annotations", "logprobs"} {
				if fields[k].Raw == "[]" {
					delete(fields, k)
				}
			}
			if len(fields) == 2 {
				msg["content"] = json.RawMessage(part.Get("text").Raw)
			}
		}
	}
	normalized, err := common.Marshal(msg)
	if err != nil {
		return sha256.Sum256(raw)
	}
	return sha256.Sum256(normalized)
}

func (turn *wsContinuation) append(item gjson.Result) {
	var pair [2 * sha256.Size]byte
	digest := wsItemDigest(item)
	copy(pair[:], turn.history[:])
	copy(pair[sha256.Size:], digest[:])
	turn.history = sha256.Sum256(pair[:])
	turn.count++
}

// Compute the next expected prefix from the ORIGINAL input plus the complete
// ordered output, not from the shortened wire request or a lossy response DTO.
func (turn *wsContinuation) complete(data []byte) {
	if turn.count == 0 {
		return
	}
	output := gjson.GetBytes(data, "response.output")
	before := turn.count
	if output.IsArray() {
		output.ForEach(func(_, item gjson.Result) bool {
			turn.append(item)
			return turn.count <= maxResponsesHistoryItems
		})
	}
	if before == turn.count || turn.count > maxResponsesHistoryItems {
		turn.count = 0
	}
}

// Returns a shortened wire payload only for a proven replay. The caller keeps
// the unmodified fields for a safe pre-send miss or a rejected synthetic ID.
func planResponsesContinuation(c *gin.Context, info *relaycommon.RelayInfo, target *webSocketTarget, fields map[string]json.RawMessage) (*wsContinuation, *idleResponsesSocket, []byte) {
	if !info.ChannelOtherSettings.IsResponsesWebSocketReuseEnabled() || info.UserId <= 0 || info.TokenId <= 0 || info.ChannelId <= 0 ||
		fields["conversation"] != nil || fields["prompt"] != nil || fields["generate"] != nil ||
		(info.ResponsesUsageInfo != nil && info.ResponsesUsageInfo.HasCompactionTrigger) {
		return nil, nil, nil
	}
	// Affinity rules may omit or override client identifiers in target.header.
	// Identical histories on parallel threads must still use separate leases.
	scope, err := common.Marshal([]any{info.UserId, info.TokenId, info.TokenKey, info.UsingGroup, info.ChannelId, info.ChannelType, info.ChannelMultiKeyIndex,
		info.ApiKey, info.ChannelSetting.Proxy, target.url, target.header, info.RelayFormat, info.OriginModelName, fields["model"],
		c.GetHeader("Session_id"), c.GetHeader("Session-Id"), c.GetHeader("X-Session-ID"), c.GetHeader("X-Conversation-ID"),
		c.GetHeader("Thread-Id"), c.GetHeader("X-Codex-Window-Id")})
	if err != nil {
		return nil, nil, nil
	}
	turn := &wsContinuation{channelID: info.ChannelId, scope: sha256.Sum256(scope)}
	if raw, explicit := fields["previous_response_id"]; explicit {
		var parent string
		if common.Unmarshal(raw, &parent) != nil || parent == "" {
			return turn, nil, nil
		}
		return turn, upstreamResponsesSockets.take(turn, parent, nil), nil
	}
	input := fields["input"]
	if len(input) == 0 || input[0] != '[' {
		return turn, nil, nil
	}
	delete(fields, "input")
	options, err := common.Marshal(fields)
	fields["input"] = input
	if err != nil {
		return nil, nil, nil
	}
	turn.options = sha256.Sum256(options)
	var items []json.RawMessage
	var prefixes []wsDigest
	gjson.ParseBytes(input).ForEach(func(_, item gjson.Result) bool {
		turn.append(item)
		prefixes = append(prefixes, turn.history)
		items = append(items, common.StringToByteSlice(item.Raw))
		return turn.count <= maxResponsesHistoryItems
	})
	if turn.count > maxResponsesHistoryItems {
		return nil, nil, nil
	}
	cached := upstreamResponsesSockets.take(turn, "", prefixes)
	if cached == nil {
		return turn, nil, nil
	}
	suffix, err := common.Marshal(items[cached.count:])
	if err != nil {
		_ = cached.conn.Close()
		return turn, nil, nil
	}
	fields["input"] = suffix
	fields["previous_response_id"], _ = common.Marshal(cached.responseID)
	delta, err := common.Marshal(fields)
	fields["input"] = input
	delete(fields, "previous_response_id")
	if err != nil {
		_ = cached.conn.Close()
		return turn, nil, nil
	}
	return turn, cached, delta
}

func (b *responsesWebSocketBody) cacheCompleted(data []byte) bool {
	if b.turn == nil || len(data) == 0 {
		return false
	}
	id := gjson.GetBytes(data, "response.id").Str
	status := gjson.GetBytes(data, "response.status").Str
	if (status != "" && status != "completed") || strings.TrimSpace(id) == "" || len(id) > 512 {
		return false
	}
	b.turn.complete(data)
	upstreamResponsesSockets.put(&idleResponsesSocket{wsContinuation: *b.turn, conn: b.conn, responseID: strings.Clone(id), born: b.born, limit: b.limit})
	return true
}
