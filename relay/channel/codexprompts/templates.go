// Package codexprompts supplies missing base instructions for managed accounts.
// templates.json contains trimmed text from openai/codex rust-v0.180.0
// (Apache-2.0, see LICENSE and NOTICE). Sources: codex-rs/models-manager/models.json
// model_messages.instructions_template and codex-rs/core/{gpt_5_codex,gpt_5_1,gpt_5_2}_prompt.md.
// Identical templates are stored once. No network access is needed at runtime.
package codexprompts

import (
	_ "embed"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

//go:embed templates.json
var data []byte

var templates = func() map[string]string {
	var m map[string]string
	if err := common.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	return m
}()

// Base selects by the final upstream model, including provider and dated aliases.
func Base(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	model = model[strings.LastIndexByte(model, '/')+1:]
	for key := model; key != ""; {
		if text := templates[key]; text != "" {
			return text
		}
		switch key {
		case "gpt-6.3":
			return templates["gpt-6.3-astra"]
		case "gpt-6.2", "gpt-6.2-sol":
			return templates["gpt-6.2-astra"]
		case "gpt-6", "gpt-6.1-terra":
			return templates["gpt-6-astra"]
		case "gpt-5.6", "codex-auto-review", "gpt-daybreak-blue-latest", "gpt-daybreak-red-latest":
			return templates["gpt-5.6-sol"]
		}
		if strings.HasPrefix(key, "gpt-5") && strings.HasSuffix(key, "-codex") {
			return templates["gpt-5-codex"]
		}
		if key == "gpt-5" || key == "gpt-5.4" || key == "gpt-5.3" {
			return templates["gpt-5.5"]
		}
		i := strings.LastIndexByte(key, '-')
		if i < 0 {
			break
		}
		key = key[:i]
	}
	return ""
}
