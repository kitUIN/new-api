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
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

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
	for _, scheme := range []string{"http", "https", "socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			var connects atomic.Int32
			upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/backend-api/codex/responses", r.URL.Path)
				assert.Equal(t, "Bearer codex-token", r.Header.Get("Authorization"))
				assert.Equal(t, "account-test", r.Header.Get("Chatgpt-Account-Id"))
				assert.Empty(t, r.Header.Get("Proxy-Authorization"))
				if websocket.IsWebSocketUpgrade(r) {
					assert.Equal(t, "responses_websockets=2026-02-06", r.Header.Get("OpenAI-Beta"))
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
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(completedResponse)))
					return
				}
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.True(t, gjson.GetBytes(body, "stream").Bool())
				assert.Equal(t, "false", gjson.GetBytes(body, "store").Raw)
				assert.Equal(t, "false", gjson.GetBytes(body, "parallel_tool_calls").Raw)
				assert.Equal(t, "hi", gjson.GetBytes(body, "input.0.content").Str)
				assert.False(t, gjson.GetBytes(body, "stream_options").Exists())
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				_, _ = fmt.Fprint(w, "data: "+completedResponse+"\n\n")
			}))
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

			const raw = `{"model":"gpt-test","input":"hi","store":true,"stream":false,"stream_options":{},"parallel_tool_calls":false}`
			for _, ws := range []bool{false, true} {
				for _, stream := range []bool{false, true} {
					c, info, adaptor := bridgeTestInfo(t, upstream.URL, constant.ChannelTypeCodex, stream)
					info.OpenAIAccountID = 7
					info.ChannelSetting.Proxy = proxyURL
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
			info.ChannelSetting.Proxy = proxyURL
			info.ChannelOtherSettings.UseResponsesWebSocket = false
			info.RelayMode = relayconstant.RelayModeResponses
			conn, err := channel.DoWssRequest(adaptor, c, info, nil)
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","stream":true,"input":[{"role":"user","content":"hi"}]}`)))
			_, _, err = conn.ReadMessage()
			require.NoError(t, err)
			// The HTTP transport can reuse one CONNECT. Each WS opens its own tunnel.
			require.GreaterOrEqual(t, connects.Load(), int32(4))
		})
	}
}
