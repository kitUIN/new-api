package channel_test

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gorilla/websocket"
	reqclient "github.com/imroc/req/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexNonStreamResponseFormat(t *testing.T) {
	const events = "event: response.completed\r\ndata: " + completedResponse + "\r\n\r\n"
	for _, tc := range []struct {
		name, contentType, body string
		truncated               bool
	}{
		{"missing content type", "", events, false},
		{"mislabeled JSON", "application/json", events, false},
		{"data only", "text/plain; charset=utf-8", "data: " + completedResponse + "\n\n", false},
		{"leading comment", "application/octet-stream", ": keepalive\n\n" + events, false},
		{"actual JSON", "application/json", " \n" + gjson.Get(completedResponse, "response").Raw, false},
		{"truncated", "text/plain", "event: response.created\ndata: {\"type\":\"response.created\"}\n\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				if tc.contentType == "" {
					w.Header()["Content-Type"] = nil // suppress net/http's automatic detection
				} else {
					w.Header().Set("Content-Type", tc.contentType)
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer upstream.Close()
			c, info, a := bridgeTestInfo(t, upstream.URL, constant.ChannelTypeCodex, false)
			info.ChannelOtherSettings.UseResponsesWebSocket = false
			info.OpenAIAccountID = 3
			result, err := a.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test","input":"hello","stream":false}`))
			if tc.truncated {
				var apiErr *types.NewAPIError
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
				require.True(t, types.IsSkipRetryError(apiErr))
				return
			}
			require.NoError(t, err)
			resp := result.(*http.Response)
			usage, apiErr := a.DoResponse(c, resp, info)
			require.Nil(t, apiErr)
			require.Equal(t, "application/json", c.Writer.Header().Get("Content-Type"))
			require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
			require.False(t, info.IsStream)
		})
	}
}

// This test double accepts only the test credentials and a single loopback
// origin. The request never controls the destination of the actual dial.
func testAccountSOCKS(t *testing.T, origin net.Addr, connects *atomic.Int32) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				_ = client.SetDeadline(time.Now().Add(10 * time.Second))
				expect := func(want []byte) bool {
					got := make([]byte, len(want))
					_, err := io.ReadFull(client, got)
					return assert.NoError(t, err) && assert.Equal(t, want, got)
				}
				if !expect([]byte{5, 2, 0, 2}) {
					return
				}
				_, _ = client.Write([]byte{5, 2})
				if !expect([]byte("\x01\x04user\x02pw")) {
					return
				}
				_, _ = client.Write([]byte{1, 0})
				dst := origin.(*net.TCPAddr)
				request := append([]byte{5, 1, 0, 1}, dst.IP.To4()...)
				request = binary.BigEndian.AppendUint16(request, uint16(dst.Port))
				if !expect(request) {
					return
				}
				target, err := net.DialTimeout("tcp", origin.String(), time.Second)
				if !assert.NoError(t, err) {
					return
				}
				defer target.Close()
				connects.Add(1)
				_, _ = client.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				go func() { _, _ = io.Copy(target, client); _ = target.Close() }()
				_, _ = io.Copy(client, target)
			}(conn)
		}
	}()
	return listener
}

// CONNECT only to the local TLS test origin. Check authentication on both
// sides of the tunnel, including the dedicated native-WS dialer.
func TestManagedCodexProxyTransports(t *testing.T) {
	t.Setenv("CODEX_CLIENT_VERSION", "0.180.0")
	for _, scheme := range []string{"http", "https", "socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			var connects atomic.Int32
			upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/management" {
					assert.Contains(t, r.UserAgent(), "Firefox/")
					assert.Equal(t, "application/json", r.Header.Get("Accept"))
					assert.Equal(t, "no-cors", r.Header.Get("Sec-Fetch-Mode"))
					assert.Empty(t, r.Header.Get("Proxy-Authorization"))
					w.WriteHeader(http.StatusNoContent)
					return
				}
				assert.Equal(t, "/backend-api/codex/responses", r.URL.Path)
				assert.Equal(t, "Bearer codex-token", r.Header.Get("Authorization"))
				assert.Equal(t, "account-test", r.Header.Get("Chatgpt-Account-Id"))
				assert.Empty(t, r.Header.Get("Proxy-Authorization"))
				assert.Equal(t, "codex_cli_rs", r.Header.Get("Originator"))
				assert.Equal(t, "0.180.0", r.Header.Get("Version"))
				assert.Equal(t, "codex_cli_rs/0.180.0 (Windows 10.0.26100; x86_64) Windows Terminal", r.UserAgent())
				assert.Equal(t, "remote_compaction_v2", r.Header.Get("X-Codex-Beta-Features"))
				assert.NotEmpty(t, r.Header.Get("X-Codex-Installation-Id"))
				assert.NotEqual(t, "local-install", r.Header.Get("X-Codex-Installation-Id"))
				if websocket.IsWebSocketUpgrade(r) {
					assert.Equal(t, "HTTP/1.1", r.Proto)
					assert.Contains(t, r.Header.Get("Sec-WebSocket-Extensions"), "permessage-deflate")
					assert.Equal(t, "responses_websockets=2026-02-06", r.Header.Get("OpenAI-Beta"))
					assert.NotEmpty(t, r.Header.Get("X-Client-Request-Id"))
					assert.NotEqual(t, "main", r.Header.Get("X-Client-Request-Id"))
					assert.Equal(t, r.Header.Get("Thread-Id"), r.Header.Get("X-Client-Request-Id"))
					conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
					if !assert.NoError(t, err) {
						return
					}
					defer conn.Close()
					_, frame, err := conn.ReadMessage()
					if !assert.NoError(t, err) {
						return
					}
					assert.Equal(t, "response.create", gjson.GetBytes(frame, "type").Str)
					assert.Equal(t, "true", gjson.GetBytes(frame, "stream").Raw)
					assert.False(t, gjson.GetBytes(frame, "instructions").Exists())
					assert.False(t, gjson.GetBytes(frame, "stream_options").Exists())
					assert.Equal(t, "hi", gjson.GetBytes(frame, "input.0.content").Str)
					if gjson.GetBytes(frame, "model").Exists() {
						assert.Equal(t, "model=gpt-test;tier=priority", r.Header.Get("X-Codex-Routing-Hint"))
						assert.Equal(t, r.Header.Get("X-Codex-Installation-Id"), gjson.GetBytes(frame, "client_metadata.installation_id").Str)
					}
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(completedResponse)))
					return
				}
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "HTTP/2.0", r.Proto)
				assert.Empty(t, r.Header.Get("X-Client-Request-Id"))
				assert.Equal(t, "model=gpt-test;tier=priority", r.Header.Get("X-Codex-Routing-Hint"))
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.True(t, gjson.GetBytes(body, "stream").Bool())
				assert.Equal(t, r.Header.Get("X-Codex-Installation-Id"), gjson.GetBytes(body, "client_metadata.installation_id").Str)
				assert.Equal(t, "false", gjson.GetBytes(body, "store").Raw)
				assert.Equal(t, "false", gjson.GetBytes(body, "parallel_tool_calls").Raw)
				assert.Equal(t, "hi", gjson.GetBytes(body, "input.0.content").Str)
				assert.False(t, gjson.GetBytes(body, "stream_options").Exists())
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				_, _ = fmt.Fprint(w, "data: "+completedResponse+"\n\n")
			}))
			upstream.EnableHTTP2 = true
			upstream.StartTLS()
			defer upstream.Close()
			proxyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !assert.Equal(t, http.MethodConnect, r.Method) || !assert.Equal(t, upstream.Listener.Addr().String(), r.Host) {
					w.WriteHeader(400)
					return
				}
				assert.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("user:pw")), r.Header.Get("Proxy-Authorization"))
				assert.Empty(t, r.Header.Get("Authorization"))
				origin, err := net.DialTimeout("tcp", upstream.Listener.Addr().String(), time.Second)
				if !assert.NoError(t, err) {
					return
				}
				defer origin.Close()
				client, _, err := w.(http.Hijacker).Hijack()
				if !assert.NoError(t, err) {
					return
				}
				defer client.Close()
				connects.Add(1)
				_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
				go func() { _, _ = io.Copy(origin, client); _ = origin.Close() }()
				_, _ = io.Copy(client, origin)
			})
			roots := x509.NewCertPool()
			roots.AddCert(upstream.Certificate())
			var address string
			if strings.HasPrefix(scheme, "socks5") {
				proxy := testAccountSOCKS(t, upstream.Listener.Addr(), &connects)
				defer proxy.Close()
				address = proxy.Addr().String()
			} else {
				proxy := httptest.NewUnstartedServer(proxyHandler)
				if scheme == "https" {
					proxy.StartTLS()
					roots.AddCert(proxy.Certificate())
				} else {
					proxy.Start()
				}
				defer proxy.Close()
				address = proxy.Listener.Addr().String()
			}
			proxyURL := scheme + "://user:pw@" + address
			client, err := service.NewProxyHttpClient(proxyURL)
			require.NoError(t, err)
			defer service.ResetProxyClientCache()
			client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: roots}

			accounts, err := service.GetCodexAccountClients(proxyURL)
			require.NoError(t, err)
			accounts.Management.Transport.(*reqclient.Transport).SetTLSClientConfig(&tls.Config{RootCAs: roots})
			check, err := http.NewRequestWithContext(t.Context(), http.MethodGet, upstream.URL+"/management", nil)
			require.NoError(t, err)
			check.Header.Set("Accept", "application/json")
			check.Header.Set("Sec-Fetch-Mode", "no-cors")
			response, err := accounts.Management.Do(check)
			require.NoError(t, err)
			response.Body.Close()
			require.Equal(t, http.StatusNoContent, response.StatusCode)
			require.Equal(t, int32(1), connects.Load())
			setHeaders := func(h http.Header) {
				h.Set("X-Codex-Installation-Id", "local-install")
				h.Set("Thread-Id", "main")
				h.Set("X-Client-Request-Id", "main")
			}
			const raw = `{"model":"gpt-test","input":"hi","store":true,"stream":false,"stream_options":{},"parallel_tool_calls":false,"service_tier":"priority","client_metadata":{"installation_id":"local-install"}}`
			// A normal request initializes HTTP/2 on the shared proxy transport.
			// New WebSocket handshakes must work both before and after that.
			for _, ws := range []bool{true, false, true} {
				for _, stream := range []bool{false, true} {
					c, info, adaptor := bridgeTestInfo(t, upstream.URL, constant.ChannelTypeCodex, stream)
					info.OpenAIAccountID = 7
					setHeaders(c.Request.Header)
					info.HeadersOverride = map[string]any{"User-Agent": "ignored", "Originator": "ignored", "Version": "ignored", "X-Codex-Routing-Hint": "ignored"}
					info.ChannelSetting.Proxy = proxyURL
					info.ChannelSetting.RequestBodyCompression = "none"
					info.ChannelOtherSettings.UseResponsesWebSocket = ws
					reply, err := adaptor.DoRequest(c, info, strings.NewReader(raw))
					require.NoError(t, err)
					resp := reply.(*http.Response)
					if stream {
						require.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")
					} else {
						require.Equal(t, "application/json", resp.Header.Get("Content-Type"))
					}
					usage, apiErr := adaptor.DoResponse(c, resp, info)
					require.Nil(t, apiErr)
					require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
					require.Equal(t, stream, info.IsStream)
				}
			}
			c, info, adaptor := bridgeTestInfo(t, upstream.URL, constant.ChannelTypeCodex, false)
			info.OpenAIAccountID = 7
			setHeaders(c.Request.Header)
			info.ChannelSetting.Proxy = proxyURL
			info.ChannelSetting.RequestBodyCompression = "none"
			info.ChannelOtherSettings.UseResponsesWebSocket = false
			info.RelayMode = relayconstant.RelayModeResponses
			conn, err := channel.DoWssRequest(adaptor, c, info, nil)
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","stream":true,"input":[{"role":"user","content":"hi"}]}`)))
			_, _, err = conn.ReadMessage()
			require.NoError(t, err)
			require.Contains(t, client.Transport.(*http.Transport).TLSClientConfig.NextProtos, "h2")
			// The HTTP transport can reuse one CONNECT. Each WS opens its own tunnel.
			require.GreaterOrEqual(t, connects.Load(), int32(4))
		})
	}
}

func TestManagedCodexTurnStateRoundTrip(t *testing.T) {
	const stateHeader = "X-Codex-Turn-State"
	for _, ws := range []bool{false, true} {
		t.Run(fmt.Sprintf("ws=%t", ws), func(t *testing.T) {
			state := fmt.Sprintf("issued-%d", time.Now().UnixNano())
			seen := make(chan string, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Header.Get(stateHeader)
				h := http.Header{}
				h.Set(stateHeader, state)
				h.Set("Set-Cookie", "private=value")
				if websocket.IsWebSocketUpgrade(r) {
					conn, err := (&websocket.Upgrader{}).Upgrade(w, r, h)
					if !assert.NoError(t, err) {
						return
					}
					defer conn.Close()
					_, _, err = conn.ReadMessage()
					assert.NoError(t, err)
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(completedResponse)))
					return
				}
				w.Header().Set(stateHeader, state)
				w.Header().Set("Set-Cookie", "private=value")
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "data: "+completedResponse+"\n\n")
			}))
			defer upstream.Close()
			for i, account := range []int{3, 3, 4} {
				c, info, a := bridgeTestInfo(t, upstream.URL, constant.ChannelTypeCodex, i == 1)
				info.ChannelOtherSettings.UseResponsesWebSocket = ws
				info.OpenAIAccountID, info.UserId, info.TokenId, info.UsingGroup = account, 9, 10, "local"
				if i > 0 {
					c.Request.Header.Set(stateHeader, state)
				}
				result, err := a.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test","input":"hello"}`))
				require.NoError(t, err)
				resp := result.(*http.Response)
				require.Equal(t, state, resp.Header.Get(stateHeader))
				require.Empty(t, resp.Header.Get("Set-Cookie"))
				_, apiErr := a.DoResponse(c, resp, info)
				require.Nil(t, apiErr)
				require.Equal(t, state, c.Writer.Header().Get(stateHeader))
				if i == 1 {
					require.Equal(t, state, <-seen)
				} else {
					require.Empty(t, <-seen)
				}
			}
		})
	}
}
