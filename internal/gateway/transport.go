package gateway

// Transport captures irreversible writes at the end of a single attempt.
// The WebSocket handshake alone does not commit a response.create round.
type Transport struct {
	ResponseStarted, HTTPWritten, FrameSent bool
}

func (t Transport) CanRetry(retryable, withinBudget, locked bool) bool {
	return retryable && withinBudget && !locked && !t.ResponseStarted && !t.HTTPWritten && !t.FrameSent
}
