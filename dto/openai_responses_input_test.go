package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraAudioPreservesNativePartsAndHistory(t *testing.T) {
	const input = `[{"role":"user","content":[{"type":"input_text","text":"listen"},{"type":"input_audio","audio_url":"data:audio/pcm;base64,AAAAAA==","format":{"type":"audio/pcm","sample_rate":16000},"prompt_cache_breakpoint":{"ttl":"30m"}},{"type":"input_audio","file_id":"file-a"}]},{"type":"configuration_update","id":9007199254740993,"flag":false,"count":0}]`
	req := &OpenAIResponsesRequest{Model: "gpt-6.3-astra", Input: []byte(input)}
	require.NoError(t, req.NormalizeAstraAudio())
	require.Equal(t, input, string(req.Input))
	meta := req.GetTokenCountMeta()
	require.Equal(t, "listen", meta.CombineText)
	require.Len(t, meta.Files, 2)
	require.Equal(t, types.FileTypeAudio, meta.Files[0].FileType)
	require.Equal(t, 16000, meta.Files[0].AudioSampleRate)
	require.Equal(t, "data:audio/pcm;base64,AAAAAA==", meta.Files[0].Source.GetRawData())
	require.Equal(t, types.FileTypeAudio, meta.Files[1].FileType)
	require.Nil(t, meta.Files[1].Source)
	compact := &OpenAIResponsesCompactionRequest{Model: req.Model, Input: req.Input}
	require.Equal(t, "listen", compact.GetTokenCountMeta().CombineText)
}

func TestAstraAudioNormalizesOnlyLegacyUserParts(t *testing.T) {
	const input = `[{"role":"user","content":[{"type":"input_audio","input_audio":{"format":"mp3","data":"QQ=="},"flag":false},{"type":"input_audio","input_audio":{"format":"wav","data":"data:audio/wav;base64,Qg=="}}]}, {"role":"user","content":[{"type":"input_audio","input_audio":{"format":"m4a","data":"Qw=="}}]}, {"type":"function_call","arguments":"input_audio","id":9007199254740993}]`
	var req OpenAIResponsesRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-4o-audio-preview","input":`+input+`}`, &req))
	require.NoError(t, req.NormalizeAstraAudio())
	require.Equal(t, input, string(req.Input))
	req.Model = "openai/gpt-6.3-astra-2026-12-11"
	require.NoError(t, req.NormalizeAstraAudio())
	require.True(t, gjson.ValidBytes(req.Input))
	require.Equal(t, "data:audio/mpeg;base64,QQ==", gjson.GetBytes(req.Input, "0.content.0.audio_url").Str)
	require.Equal(t, "false", gjson.GetBytes(req.Input, "0.content.0.flag").Raw)
	require.False(t, gjson.GetBytes(req.Input, "0.content.0.input_audio").Exists())
	require.Equal(t, "data:audio/wav;base64,Qg==", gjson.GetBytes(req.Input, "0.content.1.audio_url").Str)
	require.Equal(t, "data:audio/mp4;base64,Qw==", gjson.GetBytes(req.Input, "1.content.0.audio_url").Str)
	require.Equal(t, "9007199254740993", gjson.GetBytes(req.Input, "2.id").Raw)
}

func TestResponsesParseInputPreservesTokenMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        []MediaInput
	}{
		{"string", `"hello\n世界"`, []MediaInput{{Type: "input_text", Text: "hello\n世界"}}},
		{"content", `[{"role":"user","content":"hello"},{"content":[{"type":"input_text","text":"world"},{"type":"input_image","image_url":"data:image/png;base64,YWJj"},{"type":"input_image","image_url":{"url":"https://example.test/a.png"}},{"type":"input_file","file_url":{"url":"https://example.test/a.pdf"}},{"type":"input_file","file_url":"https://example.test/b.pdf"}]}]`, []MediaInput{
			{Type: "input_text", Text: "hello"}, {Type: "input_text", Text: "world"},
			{Type: "input_image", ImageUrl: "data:image/png;base64,YWJj"}, {Type: "input_image", ImageUrl: "https://example.test/a.png"},
			{Type: "input_file", FileUrl: "https://example.test/a.pdf"}, {Type: "input_file", FileUrl: "https://example.test/b.pdf"},
		}},
		{"unsupported", `[null,1,{"content":[null,1,{}, {"type":"output_text","text":"skip"},{"type":"input_text","text":42},{"type":"input_image","image_url":false},{"type":"input_file","file_url":{"url":7}}]}]`, []MediaInput{{Type: "input_text"}, {Type: "input_image"}, {Type: "input_file"}}},
		{"duplicate keys", `[{"content":[{"type":"input_text","text":"first","text":"last"}]}]`, []MediaInput{{Type: "input_text", Text: "last"}}},
		{"case insensitive struct field", `[{"Content":"first","CONTENT":"last"}]`, []MediaInput{{Type: "input_text", Text: "last"}}},
		{"lite tools", `[{"type":"additional_tools","tools":[{"name":"exec"}]},{"type":"message","tools":["ignored"],"content":"ok"}]`, []MediaInput{{Type: "input_text", Text: `[{"name":"exec"}]`}, {Type: "input_text", Text: "ok"}}},
		{"empty", `[]`, nil}, {"null", `null`, nil}, {"object", `{}`, nil}, {"invalid", `[{`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &OpenAIResponsesRequest{Input: []byte(tc.input)}
			require.Equal(t, tc.want, r.ParseInput())
		})
	}
	r := &OpenAIResponsesRequest{Input: []byte(`[{"content":[{"type":"input_text","text":"hello"},{"type":"input_image","image_url":"https://example.test/a.png"}]}]`), Tools: []byte(`[]`)}
	meta := r.GetTokenCountMeta()
	require.Equal(t, "hello\n[]", meta.CombineText)
	require.Len(t, meta.Files, 1)
	require.Equal(t, types.FileTypeImage, meta.Files[0].FileType)
}
