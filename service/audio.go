package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
)

// Estimate only: 1,200 billable input tokens/minute already includes the
// audio weighting. Never add this to a reported upstream input_tokens total.
func estimateAstraAudioTokens(ctx context.Context, file *types.FileMeta, inspectMedia bool) int {
	const fallback = 256
	source, ok := file.Source.(*types.Base64Source)
	if !ok || len(source.Base64Data) > 50<<20 {
		return fallback
	}
	data, mime := source.Base64Data, source.MimeType
	if strings.HasPrefix(data, "data:") {
		header, payload, found := strings.Cut(data[5:], ",")
		if !found || !strings.HasSuffix(header, ";base64") {
			return fallback
		}
		mime, _, _ = strings.Cut(header, ";")
		data = payload
	}
	var seconds float64
	switch strings.ToLower(mime) {
	case "audio/pcm":
		// Mono signed 16-bit PCM: only the byte count is needed.
		if file.AudioSampleRate < 8000 || file.AudioSampleRate > 48000 {
			return fallback
		}
		size := base64.RawStdEncoding.DecodedLen(len(strings.TrimRight(data, "=")))
		seconds = float64(size) / (2 * float64(file.AudioSampleRate))
	default:
		if !inspectMedia {
			return fallback
		}
		var ext string
		switch strings.ToLower(mime) {
		case "audio/wav", "audio/x-wav", "audio/wave":
			ext = ".wav"
		case "audio/mp3", "audio/mpeg":
			ext = ".mp3"
		case "audio/mp4", "audio/m4a", "audio/x-m4a":
			ext = ".m4a"
		case "audio/ogg", "audio/opus":
			ext = ".ogg"
		default:
			return fallback
		}
		decoded, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return fallback
		}
		seconds, err = common.GetAudioDuration(ctx, bytes.NewReader(decoded), ext)
		if err != nil {
			return fallback
		}
	}
	if !(seconds > 0 && seconds <= 20*60) {
		return fallback
	}
	return int(math.Ceil(seconds * 20))
}

func parseAudio(audioBase64 string, format string) (duration float64, err error) {
	audioData, err := base64.StdEncoding.DecodeString(audioBase64)
	if err != nil {
		return 0, fmt.Errorf("base64 decode error: %v", err)
	}

	var samplesCount int
	var sampleRate int

	switch format {
	case "pcm16":
		samplesCount = len(audioData) / 2 // 16位 = 2字节每样本
		sampleRate = 24000                // 24kHz
	case "g711_ulaw", "g711_alaw":
		samplesCount = len(audioData) // 8位 = 1字节每样本
		sampleRate = 8000             // 8kHz
	default:
		samplesCount = len(audioData) // 8位 = 1字节每样本
		sampleRate = 8000             // 8kHz
	}

	duration = float64(samplesCount) / float64(sampleRate)
	return duration, nil
}

func DecodeBase64AudioData(audioBase64 string) (string, error) {
	// 检查并移除 data:audio/xxx;base64, 前缀
	idx := strings.Index(audioBase64, ",")
	if idx != -1 {
		audioBase64 = audioBase64[idx+1:]
	}

	// 解码 Base64 数据
	_, err := base64.StdEncoding.DecodeString(audioBase64)
	if err != nil {
		return "", fmt.Errorf("base64 decode error: %v", err)
	}

	return audioBase64, nil
}
