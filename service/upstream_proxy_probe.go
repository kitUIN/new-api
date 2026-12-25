package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/QuantumNous/new-api/model"
)

type UpstreamProxyProbe struct {
	OK         bool  `json:"ok"`
	LatencyMS  int64 `json:"latency_ms"`
	StatusCode int   `json:"status_code,omitempty"`
	Timeout    bool  `json:"timeout,omitempty"`
}

// Keep CONNECT failures distinct from responses from the HTTPS target.
// In particular, a proxy's own 401 must never count as a reachable GPT endpoint.
type proxyConnectError int

func (e proxyConnectError) Error() string { return http.StatusText(int(e)) }

// Administrators can check a disabled proxy before enabling it for accounts.
func ProbeUpstreamProxy(ctx context.Context, id int, kind string) (*UpstreamProxyProbe, error) {
	p, err := model.GetUpstreamProxy(id)
	if err != nil {
		return nil, errors.New("无法找到已选代理")
	}
	raw, err := decryptUpstreamProxy(p)
	if err != nil {
		return nil, err
	}
	// Use the relay's dialers, but never reuse a warm account connection.
	transport, err := newProxyTransport(raw)
	if err != nil {
		return nil, invalidProxy
	}
	defer transport.CloseIdleConnections()
	transport.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
		if resp.StatusCode != http.StatusOK {
			return proxyConnectError(resp.StatusCode)
		}
		return nil
	}
	return runUpstreamProxyProbe(ctx, transport, kind)
}

func runUpstreamProxyProbe(ctx context.Context, transport http.RoundTripper, kind string) (*UpstreamProxyProbe, error) {
	var target string
	switch kind {
	case "latency":
		target = "https://www.gstatic.com/generate_204"
	case "gpt":
		target = "https://chatgpt.com/backend-api/wham/usage"
	default:
		return nil, errors.New("无效的代理检测类型")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if kind == "gpt" {
		req.Header.Set("Accept", "application/json")
		req.Header.Set("originator", "codex_cli_rs")
	}
	// One unauthenticated request. Do not follow redirects or expose transport
	// errors, response bodies or headers that could contain proxy credentials.
	start := time.Now()
	resp, err := transport.RoundTrip(req)
	result := &UpstreamProxyProbe{LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		var connectErr proxyConnectError
		if errors.As(err, &connectErr) {
			result.StatusCode = int(connectErr)
		}
		result.Timeout = errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err)
		return result, nil
	}
	defer resp.Body.Close()
	result.StatusCode = resp.StatusCode
	result.OK = resp.StatusCode == http.StatusNoContent
	if kind == "gpt" {
		// The usage endpoint normally requires a token. A 401 confirms reachability.
		result.OK = resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized
	}
	return result, nil
}
