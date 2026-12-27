package service

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const responsesSSEFallbackTTL = 5 * time.Minute

func responsesSSEFallbackKey(channelID int) string {
	return "new-api:responses:sse_fallback:" + strconv.Itoa(channelID)
}

// A channel can have several handshakes in flight. Only the first rejection
// starts a window, so subsequent requests neither extend it nor get a badge.
func StartResponsesSSEFallback(ctx context.Context, channelID int) bool {
	if channelID <= 0 {
		return false
	}
	if common.RedisEnabled && common.RDB != nil {
		started, err := common.RDB.SetNX(ctx, responsesSSEFallbackKey(channelID), "1", responsesSSEFallbackTTL).Result()
		if err == nil {
			return started
		}
	}
	return localResponsesFallback.start(channelID, time.Now())
}

func ResponsesSSEFallbackActive(ctx context.Context, channelID int) bool {
	if channelID <= 0 {
		return false
	}
	if localResponsesFallback.active(channelID, time.Now()) {
		return true
	}
	if common.RedisEnabled && common.RDB != nil {
		count, err := common.RDB.Exists(ctx, responsesSSEFallbackKey(channelID)).Result()
		return err == nil && count > 0
	}
	return false
}

// Standalone nodes and nodes temporarily unable to reach Redis still switch
// transports. Entries are keyed only by configured channel IDs.
type responsesFallbackWindows struct {
	mu    sync.Mutex
	until map[int]time.Time
}

var localResponsesFallback responsesFallbackWindows

func (w *responsesFallbackWindows) active(id int, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return now.Before(w.until[id])
}

func (w *responsesFallbackWindows) start(id int, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now.Before(w.until[id]) {
		return false
	}
	if w.until == nil {
		w.until = make(map[int]time.Time)
	}
	for k, end := range w.until {
		if !now.Before(end) {
			delete(w.until, k)
		}
	}
	w.until[id] = now.Add(responsesSSEFallbackTTL)
	return true
}
