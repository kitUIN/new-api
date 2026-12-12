package dto

import (
	"bytes"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// HasInputAudio is used after channel model mapping, before choosing Chat vs Responses.
func (r *GeneralOpenAIRequest) HasInputAudio() bool {
	for i := range r.Messages {
		msg := &r.Messages[i]
		if msg.Role != "user" || msg.IsStringContent() {
			continue
		}
		for _, part := range msg.ParseContent() {
			if part.Type == ContentTypeInputAudio {
				return true
			}
		}
	}
	return false
}

// Responses takes a data URL, whereas Chat sends {data, format}.
func (a *MessageInputAudio) ResponsesAudioURL() string {
	if a == nil || a.Data == "" {
		return ""
	}
	if strings.HasPrefix(a.Data, "data:") {
		return a.Data
	}
	format := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Format)), "audio/")
	switch format {
	case "mp3":
		format = "mpeg"
	case "m4a":
		format = "mp4"
	case "":
		return ""
	}
	return "data:audio/" + format + ";base64," + a.Data
}

func parseResponsesAudio(part gjson.Result) MediaInput {
	audio := MediaInput{
		Type:            ContentTypeInputAudio,
		AudioURL:        part.Get("audio_url").Str,
		FileID:          part.Get("file_id").Str,
		AudioSampleRate: int(part.Get("format.sample_rate").Int()),
	}
	if audio.AudioURL == "" && audio.FileID == "" {
		legacy := part.Get("input_audio")
		audio.AudioURL = (&MessageInputAudio{Data: legacy.Get("data").Str, Format: legacy.Get("format").Str}).ResponsesAudioURL()
	}
	return audio
}

// Some clients send Chat-shaped parts directly to /responses. Rewrite only
// those parts, leaving native PCM formats, cache breakpoints and history intact.
func (r *OpenAIResponsesRequest) NormalizeAstraAudio() error {
	// Avoid a second parse of large native audio_url requests.
	if !common.IsGPT63Astra(r.Model) || !bytes.Contains(r.Input, []byte(`"input_audio"`)) || !bytes.Contains(r.Input, []byte(`"data"`)) {
		return nil
	}
	var out bytes.Buffer
	var offset int
	var err error
	gjson.ParseBytes(r.Input).ForEach(func(_, item gjson.Result) bool {
		if item.Get("role").Str != "user" {
			return true
		}
		content := item.Get("content")
		if !content.IsArray() {
			return true
		}
		content.ForEach(func(_, part gjson.Result) bool {
			if part.Get("type").Str != ContentTypeInputAudio || !part.Get("input_audio").IsObject() ||
				part.Get("audio_url").Exists() || part.Get("file_id").Exists() {
				return true
			}
			url := parseResponsesAudio(part).AudioURL
			if url == "" {
				return true
			}
			var updated string
			updated, err = sjson.Delete(part.Raw, "input_audio")
			if err == nil {
				updated, err = sjson.Set(updated, "audio_url", url)
			}
			if err != nil {
				return false
			}
			out.Write(r.Input[offset:part.Index])
			out.WriteString(updated)
			offset = part.Index + len(part.Raw)
			return true
		})
		return err == nil
	})
	if err == nil && offset > 0 {
		out.Write(r.Input[offset:])
		r.Input = out.Bytes()
	}
	return err
}
