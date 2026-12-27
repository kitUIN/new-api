package channel

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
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
	channelID                      int
	owner, scope, headers, options wsDigest
	handshake                      wsDigest // exact headers when a peer cannot consume frame metadata
	// If only opaque reasoning is omitted, an otherwise proven replay may
	// reuse the same thread's transport (or a matching Chat tool call),
	// but never its implicit history.
	visibleHistory wsDigest
	visibleCount   int
	thread         bool
	chat           bool
	managedCodex   bool
	// Same input and output count as history, with server metadata omitted
	// only from the last Codex output. Client-supplied metadata stays significant.
	codexReplay wsDigest
	history     wsDigest
	count       int // zero disables automatic history matching, not explicit continuation
}

type idleResponsesSocket struct {
	wsContinuation
	conn          *websocket.Conn
	responseID    string
	born, expires time.Time
	limit         int64
	timer         *time.Timer
	deflate       bool
	frameMetadata bool
	nonce         string
	ready         chan struct{}
	first         chan wsFrame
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
	if idle {
		s.timer.Stop()
	}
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
	s.watch(p)
	p.idle[s] = struct{}{}
	s.timer = time.AfterFunc(time.Until(s.expires), func() { p.discard(s) })
	p.mu.Unlock()
	if evict != nil {
		_ = evict.conn.Close()
	}
}

// Take exclusive ownership. A concurrent request or a branch with different
// history gets a new connection rather than waiting on a running generation.
func (p *responsesSocketPool) take(turn *wsContinuation, parent string, prefixes []wsDigest) (*idleResponsesSocket, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var best, full *idleResponsesSocket
	reason := "cold"
	now := time.Now()
	matches := func(count int, history wsDigest) bool {
		return count > 0 && count < len(prefixes) && prefixes[count-1] == history
	}
	for s := range p.idle {
		if !now.Before(s.expires) || s.owner != turn.owner {
			continue
		}
		if s.scope != turn.scope {
			if reason == "cold" {
				reason = "scope"
			}
			continue
		}
		if s.headers != turn.headers || (!s.frameMetadata && s.handshake != turn.handshake) {
			if reason == "cold" || reason == "scope" {
				reason = "headers"
			}
			continue
		}
		if parent != "" {
			if s.responseID == parent {
				best = s
				break
			}
			reason = "previous_id"
			continue
		}
		if s.options != turn.options {
			if reason != "history" {
				reason = "options"
			}
			continue
		}
		reason = "history"
		matched := matches(s.count, s.history) || (s.managedCodex && matches(s.count, s.codexReplay))
		if matched && (best == nil || s.count > best.count) {
			best = s
		}
		if matches(s.visibleCount, s.visibleHistory) && (full == nil || s.visibleCount > full.visibleCount) {
			full = s
		}
	}
	if best != nil {
		reason = ""
	} else if full != nil {
		best = full
		reason = "missing_reasoning"
	}
	if best != nil {
		delete(p.idle, best)
		best.timer.Stop()
	}
	return best, reason
}

// Only normalize assistant messages, calls with a stable ID and sealed
// reasoning. Other items, including tool results, must match byte-for-byte.
func wsNormalizedItem(item gjson.Result) map[string]json.RawMessage {
	if len(item.Raw) > 1<<20 {
		return nil
	}
	kind := item.Get("type").Str
	isTool := (kind == "function_call" || kind == "custom_tool_call") && item.Get("call_id").Str != ""
	isReasoning := wsIsSealedReasoning(item)
	if !isTool && !isReasoning && (item.Get("role").Str != "assistant" || (kind != "" && kind != "message")) {
		return nil
	}
	var msg map[string]json.RawMessage
	if common.Unmarshal(common.StringToByteSlice(item.Raw), &msg) != nil {
		return nil
	}
	if string(msg["type"]) == `"message"` {
		delete(msg, "type")
	}
	if string(msg["status"]) == `"completed"` {
		delete(msg, "status")
	}
	delete(msg, "id")
	if isReasoning {
		wsNormalizeReasoning(msg)
	}
	content := item.Get("content")
	if !isTool && !isReasoning && content.IsArray() && content.Get("#").Int() == 1 {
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
	return msg
}

func wsItemDigest(item gjson.Result) wsDigest {
	digest, _ := wsItemDigests(item, false)
	return digest
}

// Only completed server output can have a second representation. Client
// input is always hashed with its metadata intact.
func wsItemDigests(item gjson.Result, managedOutput bool) (wsDigest, wsDigest) {
	msg := wsNormalizedItem(item)
	if msg == nil {
		digest := sha256.Sum256(common.StringToByteSlice(item.Raw))
		return digest, digest
	}
	if managedOutput {
		// PrepareCodexAccountFields removes this field before matching input.
		delete(msg, "internal_chat_message_metadata_passthrough")
	}
	normalized, err := common.Marshal(msg)
	if err != nil {
		digest := sha256.Sum256(common.StringToByteSlice(item.Raw))
		return digest, digest
	}
	digest := sha256.Sum256(normalized)
	if managedOutput && msg["metadata"] != nil {
		// Codex clients may omit top-level output metadata on replay. A
		// different value must still miss both the exact and omitted forms.
		delete(msg, "metadata")
		if replay, err := common.Marshal(msg); err == nil {
			return digest, sha256.Sum256(replay)
		}
	}
	return digest, digest
}

func (turn *wsContinuation) append(digest wsDigest) {
	var pair [2 * sha256.Size]byte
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
	visible := *turn
	replay := *turn
	anchored := turn.thread
	if output.IsArray() {
		output.ForEach(func(_, item gjson.Result) bool {
			kind := item.Get("type").Str
			if turn.chat && kind == "function_call" && strings.TrimSpace(item.Get("call_id").Str) != "" {
				// ChatCompletionsRequestToResponsesRequest emits one empty
				// assistant message before a tool-only assistant's calls. Prove
				// that exact placeholder instead of ignoring arbitrary messages.
				if visible.count == before {
					empty := wsItemDigest(gjson.Parse(`{"role":"assistant","content":""}`))
					turn.append(empty)
					visible.append(empty)
					replay.append(empty)
				}
				// The visible replay must match the complete call, including
				// its ID and arguments. Missing reasoning never permits a delta.
				anchored = true
			}
			digest, replayDigest := wsItemDigests(item, turn.managedCodex)
			turn.append(digest)
			if turn.managedCodex {
				replay.append(replayDigest)
			}
			if kind != "reasoning" {
				visible.append(digest)
			}
			return turn.count <= maxResponsesHistoryItems
		})
	}
	turn.codexReplay = replay.history
	if before == turn.count || turn.count > maxResponsesHistoryItems {
		turn.count = 0
	} else if anchored && visible.count > before && visible.count < turn.count {
		turn.visibleCount, turn.visibleHistory = visible.count, visible.history
	}
}

// Returns a shortened wire payload only for a proven replay. The caller keeps
// the unmodified fields for a safe pre-send miss or a rejected synthetic ID.
func planResponsesContinuation(c *gin.Context, info *relaycommon.RelayInfo, target *webSocketTarget, fields map[string]json.RawMessage, wire *common.RequestBodyInfo) (*wsContinuation, *idleResponsesSocket, []byte) {
	if !info.ChannelOtherSettings.IsResponsesWebSocketReuseEnabled() {
		wire.WSMissReason = "disabled"
		return nil, nil, nil
	}
	wire.WSMissReason = "unsupported"
	if info.UserId <= 0 || info.TokenId <= 0 || info.ChannelId <= 0 ||
		fields["conversation"] != nil || fields["prompt"] != nil || fields["generate"] != nil ||
		(info.ResponsesUsageInfo != nil && info.ResponsesUsageInfo.HasCompactionTrigger) {
		return nil, nil, nil
	}
	// Include client identities even when the affinity rule drops them. Never
	// key a socket by prompt_cache_key alone or retain unhashed credentials.
	headers, metadata, thread := wsLeaseMetadata(target.header, fields["client_metadata"])
	sourceMeta, sourceThread := wsTurnKey(c.GetHeader(codexTurnHeader))
	owner, err := common.Marshal([]any{info.UserId, info.TokenId, info.TokenKey, info.ChannelId})
	if err != nil {
		return nil, nil, nil
	}
	scope, err := common.Marshal([]any{info.UsingGroup, info.ChannelType, info.ChannelMultiKeyIndex,
		info.ApiKey, info.OpenAIAccountID, info.ChannelSetting.Proxy, target.url, target.compress, info.ChannelSetting.ResponsesImageURLs,
		info.RelayFormat, info.OriginModelName, fields["model"],
		c.GetHeader("Session_id"), c.GetHeader("Session-Id"), c.GetHeader("X-Session-ID"), c.GetHeader("X-Conversation-ID"),
		c.GetHeader("Thread-Id"), c.GetHeader("X-Codex-Window-Id"), c.GetHeader("X-OpenAI-Subagent"), sourceMeta, metadata != nil, metadata})
	if err != nil {
		return nil, nil, nil
	}
	headerBytes, err := common.Marshal(headers)
	if err != nil {
		return nil, nil, nil
	}
	turn := &wsContinuation{
		channelID: info.ChannelId, owner: sha256.Sum256(owner), scope: sha256.Sum256(scope), headers: sha256.Sum256(headerBytes),
		chat:         info.RelayFormat == types.RelayFormatOpenAI,
		managedCodex: info.OpenAIAccountID > 0,
		thread:       thread || sourceThread || strings.TrimSpace(c.GetHeader("Thread-Id")) != "",
	}
	if fields["client_metadata"] == nil && target.header.Get(codexTurnHeader) != "" {
		turn.handshake = sha256.Sum256([]byte(target.header.Get(codexTurnHeader)))
	}
	if raw, explicit := fields["previous_response_id"]; explicit {
		var parent string
		if common.Unmarshal(raw, &parent) != nil || parent == "" {
			return turn, nil, nil
		}
		cached, reason := upstreamResponsesSockets.take(turn, parent, nil)
		wire.WSMissReason = reason
		return turn, cached, nil
	}
	input := fields["input"]
	if len(input) == 0 || input[0] != '[' {
		return turn, nil, nil
	}
	// The client metadata (including lane/window) is already in scope.
	options := make(map[string]json.RawMessage, len(fields))
	for k, v := range fields {
		if k != "input" && k != "client_metadata" {
			options[k] = v
		}
	}
	encoded, err := common.Marshal(options)
	if err != nil {
		return nil, nil, nil
	}
	turn.options = sha256.Sum256(encoded)
	var prefixes []wsDigest
	var offsets []int
	gjson.ParseBytes(input).ForEach(func(_, item gjson.Result) bool {
		turn.append(wsItemDigest(item))
		prefixes = append(prefixes, turn.history)
		offsets = append(offsets, item.Index)
		return turn.count <= maxResponsesHistoryItems
	})
	if turn.count > maxResponsesHistoryItems {
		return nil, nil, nil
	}
	cached, reason := upstreamResponsesSockets.take(turn, "", prefixes)
	wire.WSMissReason = reason
	if cached == nil || reason != "" {
		return turn, cached, nil
	}
	// Copy only the unmatched suffix. Preserve its original numeric values,
	// unknown fields and the current frame's unmodified client_metadata.
	offset := offsets[cached.count]
	suffix := append([]byte{'['}, input[offset:]...)
	fields["input"] = suffix
	fields["previous_response_id"], _ = common.Marshal(cached.responseID)
	delta, err := marshalWSFrame(fields, cached, target.header)
	fields["input"] = input
	delete(fields, "previous_response_id")
	if err != nil {
		_ = cached.conn.Close()
		wire.WSMissReason = "unsupported"
		return turn, nil, nil
	}
	wire.WSInputSaved = int64(len(input) - len(suffix))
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
	upstreamResponsesSockets.put(&idleResponsesSocket{
		wsContinuation: *b.turn, conn: b.conn, responseID: strings.Clone(id),
		born: b.born, limit: b.limit, deflate: b.info.ResponsesWebSocketDeflate, frameMetadata: b.frameMetadata,
	})
	return true
}
