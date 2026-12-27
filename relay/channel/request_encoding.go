package channel

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/klauspost/compress/zstd"
)

type assetResponseBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *assetResponseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}

// RewriteResponsesWebSocketImages runs on the final full or incremental frame.
// The caller holds the returned leases until the upstream finishes this turn.
func RewriteResponsesWebSocketImages(info *relaycommon.RelayInfo, payload []byte) ([]byte, func(), int) {
	if info.ChannelMeta == nil || !info.ChannelSetting.ResponsesImageURLs {
		return payload, nil, 0
	}
	start := time.Now()
	body, release, count := service.RewriteRelayAssetURLs(payload, service.RelayAssets, service.RelayAssetRewriteOptions{
		Protocol: "responses", ImagesOnly: true, UserID: info.UserId, BaseURL: service.RelayAssetBaseURL(),
	})
	info.RecordPreparationDuration("asset_rewrite", time.Since(start))
	return body, release, count
}

// WriteResponsesWebSocketFrame uses the size after image substitution. Toggle
// compression on every write because consecutive messages can differ in size.
func WriteResponsesWebSocketFrame(conn *websocket.Conn, payload []byte, negotiated bool) (bool, error) {
	compress := negotiated && len(payload) >= 32<<10
	conn.EnableWriteCompression(compress)
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return compress, conn.WriteMessage(websocket.TextMessage, payload)
}

func upstreamAssetProtocol(req *http.Request) string {
	path := strings.TrimRight(req.URL.Path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		return "chat"
	case strings.HasSuffix(path, "/responses"), strings.HasSuffix(path, "/responses/compact"):
		return "responses"
	case strings.HasSuffix(path, "/messages"):
		return "claude"
	case strings.Contains(path, ":generateContent"), strings.Contains(path, ":streamGenerateContent"):
		return "gemini"
	}
	return ""
}

// prepareUpstreamJSONBody runs after provider conversion and header overrides.
// Cleanup belongs to the response lifetime, not the incoming request context.
func prepareUpstreamJSONBody(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo, source ...io.Reader) (func(), error) {
	noop := func() {}
	media, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if req.Body == nil || info == nil || info.ChannelMeta == nil || (media != "application/json" && !strings.HasSuffix(media, "+json")) {
		return noop, nil
	}
	// Send ordinary JSON to the moderation endpoint, including large inline images.
	if info.RelayMode == relayconstant.RelayModeModerations {
		return noop, nil
	}
	auth := strings.ToUpper(req.Header.Get("Authorization"))
	if info.ChannelType == constant.ChannelTypeAws || info.ChannelType == constant.ChannelTypeTencent || strings.HasPrefix(auth, "TC3-") || strings.Contains(auth, "AWS4-") || strings.Contains(auth, "HMAC-SHA256") {
		return noop, nil
	}
	compression := info.ChannelSetting.GetRequestBodyCompression()
	// Images endpoints can reject Content-Encoding with HTTP 415. Keep URL
	// rewriting independent and allow multimodal chat and Responses to compress.
	compress := compression != "none" &&
		info.RelayMode != relayconstant.RelayModeImagesGenerations &&
		info.RelayMode != relayconstant.RelayModeImagesEdits
	rewrite := info.ChannelSetting.ResponsesImageURLs
	if !compress && !rewrite {
		return noop, nil
	}
	if req.Header.Get("Content-Encoding") != "" {
		return noop, fmt.Errorf("automatic upstream JSON encoding conflicts with Content-Encoding override")
	}
	stageStart := time.Now()
	var original []byte
	var err error
	if len(source) > 0 {
		if buf, ok := source[0].(*bytes.Buffer); ok {
			original = buf.Bytes()
		}
	}
	if original == nil {
		original, err = io.ReadAll(req.Body)
	}
	_ = req.Body.Close()
	info.RecordPreparationDuration("request_encode_read", time.Since(stageStart))
	if err != nil {
		return noop, err
	}
	body := original
	release := noop
	count := 0
	if rewrite {
		stageStart = time.Now()
		body, release, count = service.RewriteRelayAssetURLs(body, service.RelayAssets, service.RelayAssetRewriteOptions{Protocol: upstreamAssetProtocol(req), ChannelType: info.ChannelType, Model: info.UpstreamModelName, UserID: info.UserId, BaseURL: service.RelayAssetBaseURL()})
		info.RecordPreparationDuration("asset_rewrite", time.Since(stageStart))
	}
	encoding := "identity"
	if compress && len(body) >= 1024 {
		stageStart = time.Now()
		compressed, err := compressRelayBody(body, compression)
		if err != nil {
			release()
			return noop, err
		}
		if len(compressed) < len(body) {
			body = compressed
			encoding = compression
			req.Header.Set("Content-Encoding", encoding)
		}
		info.RecordPreparationDuration("request_compress", time.Since(stageStart))
	}
	stageStart = time.Now()
	storage, err := common.CreateBodyStorage(body)
	info.RecordPreparationDuration("request_encode_storage", time.Since(stageStart))
	if err != nil {
		release()
		return noop, err
	}
	// Each replay owns an independent reader. The source storage survives
	// transport closing req.Body and is reclaimed when the upstream body closes.
	req.Body = io.NopCloser(storage)
	req.GetBody = func() (io.ReadCloser, error) {
		// A read-only view needs its own offset, not a second full buffer.
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	req.ContentLength = int64(len(body))
	req.Header.Del("Content-Length")
	req.TransferEncoding = nil
	var once sync.Once
	cleanup := func() { once.Do(func() { storage.Close(); release() }) }
	logger.LogInfo(c, fmt.Sprintf("upstream request encoding original_bytes=%d sent_bytes=%d encoding=%s asset_urls=%d", len(original), len(body), encoding, count))
	return cleanup, nil
}

var zstdEncoders sync.Pool
var gzipWriters sync.Pool

func compressRelayBody(body []byte, encoding string) ([]byte, error) {
	if encoding == "zstd" {
		enc, _ := zstdEncoders.Get().(*zstd.Encoder)
		if enc == nil {
			var err error
			enc, err = zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.SpeedFastest))
			if err != nil {
				return nil, err
			}
		}
		data := enc.EncodeAll(body, nil)
		zstdEncoders.Put(enc)
		return data, nil
	}
	var buf bytes.Buffer
	writer, _ := gzipWriters.Get().(*gzip.Writer)
	if writer == nil {
		writer = gzip.NewWriter(&buf)
	} else {
		writer.Reset(&buf)
	}
	if _, err := writer.Write(body); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	writer.Reset(io.Discard)
	gzipWriters.Put(writer)
	return buf.Bytes(), nil
}
