package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/imroc/req/v3"
	"github.com/samber/hot/pkg/base"
	"github.com/samber/hot/pkg/lru"
)

type codexPoolKey struct {
	accountID int
	proxy     [32]byte
	http1     bool
}

type codexProxyHealth struct {
	firstFailure time.Time
	http1Until   time.Time
}

// Account and proxy determine connection reuse. Only protocol compatibility
// is shared across accounts using the same HTTP CONNECT proxy.
var codexPools = struct {
	sync.Mutex
	clients  *lru.LRUCache[codexPoolKey, *http.Client]
	accounts *lru.LRUCache[[32]byte, *CodexAccountClients]
	health   *lru.LRUCache[[32]byte, codexProxyHealth]
}{
	clients: lru.NewLRUCacheWithEvictionCallback(2048, func(_ base.EvictionReason, _ codexPoolKey, client *http.Client) {
		client.CloseIdleConnections()
	}),
	accounts: lru.NewLRUCacheWithEvictionCallback(256, func(_ base.EvictionReason, _ [32]byte, c *CodexAccountClients) {
		c.OAuth.CloseIdleConnections()
		c.Management.CloseIdleConnections()
	}),
	health: lru.NewLRUCache[[32]byte, codexProxyHealth](2048),
}

func resetCodexHTTPClients() {
	codexPools.Lock()
	defer codexPools.Unlock()
	for _, client := range codexPools.clients.Values() {
		client.CloseIdleConnections()
	}
	codexPools.clients.Purge()
	codexPools.health.Purge()
	for _, c := range codexPools.accounts.Values() {
		c.OAuth.CloseIdleConnections()
		c.Management.CloseIdleConnections()
	}
	codexPools.accounts.Purge()
}

// CodexAccountClients separates token exchange from browser-style account
// operations. Both follow the exact same route as managed inference.
type CodexAccountClients struct {
	OAuth      *http.Client
	Management *http.Client
}

// GetCodexAccountClients returns shared clients. Callers must not mutate them.
func GetCodexAccountClients(proxyURL string) (*CodexAccountClients, error) {
	key := sha256.Sum256([]byte(proxyURL))
	codexPools.Lock()
	defer codexPools.Unlock()
	if c, ok := codexPools.accounts.Get(key); ok {
		return c, nil
	}
	var route *http.Transport
	if proxyURL == "" {
		route = newRelayTransport()
	} else {
		var err error
		route, err = newProxyTransport(proxyURL)
		if err != nil {
			return nil, err
		}
	}
	// Use the Firefox transport directly. No cookie jar, redirect following,
	// request retries or automatic JSON conversion on account operations.
	browser := req.C().ImpersonateFirefox().SetProxy(route.Proxy).SetDial(route.DialContext).DisableAutoDecode()
	browser.Transport.WrapRoundTripFunc(func(next http.RoundTripper) req.HttpRoundTripFunc {
		return func(r *http.Request) (*http.Response, error) {
			r = r.Clone(r.Context())
			for k, values := range browser.Headers {
				if _, exists := r.Header[k]; !exists {
					r.Header[k] = append([]string(nil), values...)
				}
			}
			return next.RoundTrip(r)
		}
	})
	client := func(t http.RoundTripper) *http.Client {
		return &http.Client{
			Transport: t, Timeout: defaultHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	clients := &CodexAccountClients{OAuth: client(route), Management: client(browser.Transport)}
	codexPools.accounts.Set(key, clients)
	return clients, nil
}

// GetCodexHTTPClient returns a pooled relay client. Callers must not mutate it.
func GetCodexHTTPClient(accountID int, proxyURL string) (*http.Client, error) {
	if accountID <= 0 {
		return getCodexOAuthHTTPClient(proxyURL)
	}
	key := codexPoolKey{accountID: accountID, proxy: sha256.Sum256([]byte(proxyURL))}
	codexPools.Lock()
	defer codexPools.Unlock()
	health, _ := codexPools.health.Get(key.proxy)
	key.http1 = time.Now().Before(health.http1Until)
	if client, ok := codexPools.clients.Get(key); ok {
		return client, nil
	}

	var transport *http.Transport
	if proxyURL == "" {
		// Managed inference has an explicit direct route when no proxy is bound.
		transport = newRelayTransport()
	} else {
		// Clone the configured dialer and trust roots, never the shared pool.
		proxy, err := NewProxyHttpClient(proxyURL)
		if err != nil {
			return nil, err
		}
		template, ok := proxy.Transport.(*http.Transport)
		if !ok {
			return nil, errors.New("invalid Codex proxy transport")
		}
		transport = template.Clone()
	}
	if key.http1 {
		transport.ForceAttemptHTTP2 = false
		transport.Protocols = &http.Protocols{}
		transport.Protocols.SetHTTP1(true)
	} else {
		transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 15 * time.Second, PingTimeout: 15 * time.Second}
	}
	client := newRelayClient(transport)
	if !key.http1 && transport.Proxy != nil {
		client.Transport = &codexProxyTransport{Transport: transport, proxy: key.proxy}
	}
	codexPools.clients.Set(key, client)
	return client, nil
}

type codexProxyTransport struct {
	*http.Transport
	proxy [32]byte
}

func (t *codexProxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(req)
	if err == nil || (req.Context().Err() == nil && codexHTTP2ProtocolError(err)) {
		recordCodexProxyResult(t.proxy, err == nil, time.Now())
	}
	return resp, err
}

func codexHTTP2ProtocolError(err error) bool {
	var networkErr net.Error
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &networkErr) && networkErr.Timeout()) {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"alpn", "no application protocol", "protocol error", "stream error", "goaway", "refused_stream", "frame too large"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// Two protocol failures in one minute affect subsequent requests only. Never
// replay a POST here: a failed stream may already have generated billable output.
func recordCodexProxyResult(proxy [32]byte, success bool, now time.Time) {
	codexPools.Lock()
	defer codexPools.Unlock()
	state, _ := codexPools.health.Get(proxy)
	if now.Before(state.http1Until) {
		return
	}
	if success {
		codexPools.health.Delete(proxy)
		return
	}
	if state.firstFailure.IsZero() || now.Sub(state.firstFailure) > time.Minute {
		state = codexProxyHealth{firstFailure: now}
	} else {
		state = codexProxyHealth{http1Until: now.Add(10 * time.Minute)}
	}
	codexPools.health.Set(proxy, state)
}
