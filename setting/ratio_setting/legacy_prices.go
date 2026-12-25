package ratio_setting

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
)

// Preserve historical model overrides during the one-time database migration.
// These factors are never consulted for a USD quote or a price reset.
func IsLegacyPriceOption(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "modelratio", "completionratio", "cacheratio", "createcacheratio", "imageratio", "audioratio", "audiocompletionratio", "completionratiometa", "quotaperunit":
		return true
	}
	return false
}

func LegacyUnit(unit float64) decimal.Decimal {
	if unit <= 0 {
		unit = 500000
	}
	return decimal.NewFromFloat(unit)
}

func ImportLegacyPrices(options map[string]string, unit decimal.Decimal) (TokenCatalog, error) {
	if !unit.IsPositive() {
		return nil, fmt.Errorf("invalid legacy dollar unit")
	}
	factors := map[string]map[string]float64{
		"ModelRatio": nil, "CompletionRatio": defaultCompletionRatio, "CacheRatio": defaultCacheRatio,
		"CreateCacheRatio": defaultCreateCacheRatio, "ImageRatio": defaultImageRatio,
		"AudioRatio": defaultAudioRatio, "AudioCompletionRatio": defaultAudioCompletionRatio,
	}
	for k := range factors {
		if raw, ok := options[k]; ok {
			var values map[string]float64
			if err := common.UnmarshalJsonStr(raw, &values); err != nil || values == nil {
				return nil, fmt.Errorf("invalid legacy option %s", k)
			}
			factors[k] = values
		}
	}
	inputs := factors["ModelRatio"]
	if inputs == nil {
		inputs = make(map[string]float64, len(defaultTokenPrices))
		for n, p := range defaultTokenPrices {
			inputs[n] = p.Input / 2
		}
	}
	rows := make(TokenCatalog, len(inputs))
	for name, r := range inputs {
		normalized := FormatMatchingModelName(name)
		input := decimal.NewFromFloat(r).Shift(6).Div(unit)
		price := func(f float64) *float64 { v := input.Mul(decimal.NewFromFloat(f)).InexactFloat64(); return &v }
		output, locked := legacyOutputFactor(normalized)
		if v, ok := factors["CompletionRatio"][normalized]; ok && (!locked || strings.Contains(normalized, "/")) {
			output = v
		}
		p := types.TokenPrices{Input: input.InexactFloat64(), Output: *price(output)}
		if v, ok := factors["CacheRatio"][name]; ok {
			p.CacheRead = price(v)
		}
		write, ok := factors["CreateCacheRatio"][name]
		if !ok {
			write = 1.25
		}
		p.CacheWrite = price(write)
		p.CacheWrite1h = price(write * 1.6)
		if v, ok := factors["ImageRatio"][name]; ok {
			p.Image = price(v)
		}
		ai, hasIn := factors["AudioRatio"][normalized]
		ao, hasOut := factors["AudioCompletionRatio"][normalized]
		if hasIn || hasOut {
			if !hasIn {
				ai = 1
			}
			if !hasOut {
				ao = 1
			}
			p.AudioInput = price(ai)
			p.AudioOutput = price(ai * ao)
		}
		if p.AudioInput == nil {
			if price := operation_setting.GetGeminiInputAudioPricePerMillionTokens(name); price > 0 {
				p.AudioInput = &price
			}
		}
		rows[name] = p
	}
	return rows, nil
}

var defaultAudioRatio = map[string]float64{
	"gpt-4o-audio-preview":         16,
	"gpt-4o-mini-audio-preview":    66.67,
	"gpt-4o-realtime-preview":      8,
	"gpt-4o-mini-realtime-preview": 16.67,
	"gpt-4o-mini-tts":              25,
}

var defaultAudioCompletionRatio = map[string]float64{
	"gpt-4o-realtime":      2,
	"gpt-4o-mini-realtime": 2,
	"gpt-4o-mini-tts":      1,
	"tts-1":                0,
	"tts-1-hd":             0,
	"tts-1-1106":           0,
	"tts-1-hd-1106":        0,
}

var defaultCompletionRatio = map[string]float64{
	"gpt-4-gizmo-*":  2,
	"gpt-4o-gizmo-*": 3,
	"gpt-4-all":      2,
	"gpt-image-1":    8,
}

var defaultImageRatio = map[string]float64{
	"gpt-image-1": 2,
}

func legacyOutputFactor(name string) (float64, bool) {

	isReservedModel := strings.HasSuffix(name, "-all") || strings.HasSuffix(name, "-gizmo-*")
	if isReservedModel {
		return 2, false
	}

	if strings.HasPrefix(name, "gpt-") {
		if strings.HasPrefix(name, "gpt-4o") {
			if name == "gpt-4o-2024-05-13" {
				return 3, true
			}
			if strings.HasPrefix(name, "gpt-4o-mini-tts") {
				return 20, false
			}
			return 4, false
		}
		// gpt-5 匹配
		if strings.HasPrefix(name, "gpt-5") {
			if strings.HasPrefix(name, "gpt-5.4") {
				if strings.HasPrefix(name, "gpt-5.4-nano") {
					return 6.25, true
				}
				return 6, true
			}
			return 6, true
		}
		// gpt-4.5-preview匹配
		if strings.HasPrefix(name, "gpt-4.5-preview") {
			return 2, true
		}
		if strings.HasPrefix(name, "gpt-4-turbo") || strings.HasSuffix(name, "gpt-4-1106") || strings.HasSuffix(name, "gpt-4-1105") {
			return 3, true
		}
		// 没有特殊标记的 gpt-4 模型默认倍率为 2
		return 2, false
	}
	if strings.HasPrefix(name, "o1") || strings.HasPrefix(name, "o3") {
		return 4, true
	}
	if name == "chatgpt-4o-latest" {
		return 3, true
	}

	if strings.Contains(name, "claude-3") {
		return 5, true
	} else if strings.Contains(name, "claude-sonnet-4") || strings.Contains(name, "claude-opus-4") || strings.Contains(name, "claude-haiku-4") {
		return 5, true
	}

	if strings.HasPrefix(name, "gpt-3.5") {
		if name == "gpt-3.5-turbo" || strings.HasSuffix(name, "0125") {
			// https://openai.com/blog/new-embedding-models-and-api-updates
			// Updated GPT-3.5 Turbo model and lower pricing
			return 3, true
		}
		if strings.HasSuffix(name, "1106") {
			return 2, true
		}
		return 4.0 / 3.0, true
	}
	if strings.HasPrefix(name, "mistral-") {
		return 3, true
	}
	if strings.HasPrefix(name, "gemini-") {
		if strings.HasPrefix(name, "gemini-1.5") {
			return 4, true
		} else if strings.HasPrefix(name, "gemini-2.0") {
			return 4, true
		} else if strings.HasPrefix(name, "gemini-2.5-pro") { // 移除preview来增加兼容性，这里假设正式版的倍率和preview一致
			return 8, false
		} else if strings.HasPrefix(name, "gemini-2.5-flash") { // 处理不同的flash模型倍率
			if strings.HasPrefix(name, "gemini-2.5-flash-preview") {
				if strings.HasSuffix(name, "-nothinking") {
					return 4, false
				}
				return 3.5 / 0.15, false
			}
			if strings.HasPrefix(name, "gemini-2.5-flash-lite") {
				return 4, false
			}
			return 2.5 / 0.3, false
		} else if strings.HasPrefix(name, "gemini-robotics-er-1.5") {
			return 2.5 / 0.3, false
		} else if strings.HasPrefix(name, "gemini-3-pro") {
			if strings.HasPrefix(name, "gemini-3-pro-image") {
				return 60, false
			}
			return 6, false
		}
		return 4, false
	}
	if strings.HasPrefix(name, "command") {
		switch name {
		case "command-r":
			return 3, true
		case "command-r-plus":
			return 5, true
		case "command-r-08-2024":
			return 4, true
		case "command-r-plus-08-2024":
			return 4, true
		default:
			return 4, false
		}
	}
	// hint 只给官方上4倍率，由于开源模型供应商自行定价，不对其进行旧版输出系数进行强制对齐
	if strings.HasPrefix(name, "ERNIE-Speed-") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Lite-") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Character") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Functions") {
		return 2, true
	}
	switch name {
	case "llama2-70b-4096":
		return 0.8 / 0.64, true
	case "llama3-8b-8192":
		return 2, true
	case "llama3-70b-8192":
		return 0.79 / 0.59, true
	}
	return 1, false
}
