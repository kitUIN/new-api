package common

import (
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// RequestBodyInfo describes the encoded payload, excluding headers and transport
// framing. A missing size means the length is unknown and the read is incomplete.
type RequestBodyInfo struct {
	Size          *int64 `json:"size,omitempty"`
	Encoding      string `json:"encoding"`
	RawSize       *int64 `json:"raw_size,omitempty"`
	ImageCount    *int   `json:"image_count,omitempty"`
	AudioCount    *int   `json:"audio_count,omitempty"`
	WSReused      bool   `json:"ws_reused,omitempty"`
	WSDelta       bool   `json:"ws_delta,omitempty"`
	WSMissReason  string `json:"ws_miss_reason,omitempty"`
	WSDialMS      *int64 `json:"ws_dial_ms,omitempty"`
	WSPreflightMS *int64 `json:"ws_preflight_ms,omitempty"`
	WSDeflate     bool   `json:"ws_deflate,omitempty"`
	WSImageURLs   int    `json:"ws_image_urls,omitempty"`
	WSInputSaved  int64  `json:"ws_input_saved_bytes,omitempty"`
}

func CountRequestImages(data []byte) *int {
	images, _ := CountRequestMedia(data)
	return images
}

// CountRequestMedia counts input media parts without decoding base64 or fetching
// remote URLs. Only request content containers are visited: tool schemas and
// arbitrary text mentioning images must not be counted as attachments.
func CountRequestMedia(data []byte) (images, audio *int) {
	if !gjson.ValidBytes(data) {
		return nil, nil
	}
	root := gjson.ParseBytes(data)
	if !root.IsObject() {
		return nil, nil
	}
	count, sounds := 0, 0
	var visit func(gjson.Result)
	visit = func(value gjson.Result) {
		if value.IsArray() {
			value.ForEach(func(_, item gjson.Result) bool { visit(item); return true })
			return
		}
		if !value.IsObject() {
			return
		}
		switch value.Get("type").Str {
		case "input_audio", "audio", "audio_url":
			sounds++
			return
		case "input_file", "file":
			if strings.HasPrefix(value.Get("file_data").Str, "data:audio/") || strings.HasPrefix(value.Get("file.file_data").Str, "data:audio/") {
				sounds++
			}
			return
		case "image_url", "input_image", "image":
			count++
			return
		}
		value.ForEach(func(key, part gjson.Result) bool {
			switch key.Str {
			case "content", "parts", "output":
				visit(part)
			case "inlineData", "inline_data", "fileData", "file_data":
				mimeType := part.Get("mimeType").Str
				if mimeType == "" {
					mimeType = part.Get("mime_type").Str
				}
				switch strings.SplitN(strings.ToLower(mimeType), "/", 2)[0] {
				case "image":
					count++
				case "audio":
					sounds++
				}
			}
			return true
		})
	}
	root.ForEach(func(key, value gjson.Result) bool {
		switch key.Str {
		case "messages", "input", "contents", "system", "systemInstruction", "system_instruction":
			visit(value)
		case "input_audio", "audio_url":
			if value.IsObject() || value.Str != "" {
				sounds++
			}
		case "image", "images", "image_url", "mask":
			if value.IsArray() {
				value.ForEach(func(_, image gjson.Result) bool {
					if image.IsObject() || (image.Type == gjson.String && image.Str != "") {
						count++
					}
					return true
				})
			} else if value.IsObject() || (value.Type == gjson.String && value.Str != "") {
				count++
			}
		}
		return true
	})
	return &count, &sounds
}

func recordClientJSONMedia(c *gin.Context, data []byte) {
	if info := GetRequestBodyInfo(c, constant.ContextKeyClientRequestBodyInfo); info != nil && info.ImageCount == nil {
		info.ImageCount, info.AudioCount = CountRequestMedia(data)
		SetContextKey(c, constant.ContextKeyClientRequestBodyInfo, *info)
	}
}

func recordClientMultipartMedia(c *gin.Context, form *multipart.Form) {
	info := GetRequestBodyInfo(c, constant.ContextKeyClientRequestBodyInfo)
	if info == nil || info.ImageCount != nil {
		return
	}
	count, sounds := 0, 0
	for name, files := range form.File {
		for _, file := range files {
			mime := strings.ToLower(file.Header.Get("Content-Type"))
			if strings.HasPrefix(mime, "audio/") || name == "audio" || name == "audio[]" ||
				(name == "file" && (strings.HasPrefix(c.Request.URL.Path, "/v1/audio/") || isAudioFilename(file.Filename))) {
				sounds++
			} else if strings.HasPrefix(mime, "image/") ||
				name == "image" || name == "image[]" || name == "images" || name == "images[]" || name == "mask" {
				count++
			}
		}
	}
	info.ImageCount, info.AudioCount = &count, &sounds
	SetContextKey(c, constant.ContextKeyClientRequestBodyInfo, *info)
}

func isAudioFilename(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".wav", ".flac", ".m4a", ".ogg", ".opus", ".aac", ".pcm":
		return true
	}
	return false
}

type observedRequestBody struct {
	io.ReadCloser
	info     RequestBodyInfo
	read     atomic.Int64
	complete atomic.Bool
}

func (b *observedRequestBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.read.Add(int64(n))
	if err == io.EOF {
		b.complete.Store(true)
	}
	return n, err
}

// TrackRequestBody must run before client decompression or after upstream
// conversion/compression. Counting reads also supports chunked requests without
// buffering another copy of the body or counting cached reads on relay retries.
func TrackRequestBody(c *gin.Context, req *http.Request, key constant.ContextKey) {
	if c == nil || req == nil {
		return
	}
	encoding := strings.ToLower(strings.TrimSpace(req.Header.Get("Content-Encoding")))
	if encoding == "" {
		encoding = "identity"
	}
	info := RequestBodyInfo{Encoding: encoding}
	if req.Body == nil || req.Body == http.NoBody {
		info.Size = GetPointer(int64(0))
		SetContextKey(c, key, info)
		return
	}
	if req.ContentLength > 0 {
		info.Size = GetPointer(req.ContentLength)
	}
	body := &observedRequestBody{ReadCloser: req.Body, info: info}
	req.Body = body
	SetContextKey(c, key, body)
}

// GetRequestBodyInfo returns an immutable snapshot; HTTP transports may still be
// closing/reading a request body when an upstream error is logged.
func GetRequestBodyInfo(c *gin.Context, key constant.ContextKey) *RequestBodyInfo {
	if c == nil {
		return nil
	}
	value, _ := c.Get(string(key))
	switch body := value.(type) {
	case RequestBodyInfo:
		return &body
	case *observedRequestBody:
		info := body.info
		if body.complete.Load() {
			info.Size = GetPointer(body.read.Load())
		}
		return &info
	default:
		return nil
	}
}
