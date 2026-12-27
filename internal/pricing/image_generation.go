package pricing

import (
	"math"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// ImageGeneration is the entire Responses tool bill, separate from the
// calling model. Input counts include their cached subsets.
type ImageGeneration struct {
	TextInput   int  `json:"text_input_tokens"`
	ImageInput  int  `json:"image_input_tokens"`
	CachedText  int  `json:"cached_text_tokens"`
	CachedImage int  `json:"cached_image_tokens"`
	ImageOutput int  `json:"image_output_tokens"`
	Estimated   bool `json:"estimated_output"`
}

// Standard GPT Image 2 family rates in USD per million tokens.
// https://developers.openai.com/api/docs/pricing#image-generation
func (u ImageGeneration) CostUSD() decimal.Decimal {
	cost := decimal.NewFromInt(int64(u.ImageOutput)).Mul(decimal.NewFromInt(30))
	cost = cost.Add(decimal.NewFromInt(int64(u.TextInput - u.CachedText)).Mul(decimal.NewFromInt(5)))
	cost = cost.Add(decimal.NewFromInt(int64(u.ImageInput - u.CachedImage)).Mul(decimal.NewFromInt(8)))
	cost = cost.Add(decimal.NewFromInt(int64(u.CachedText)).Mul(decimal.New(125, -2)))
	cost = cost.Add(decimal.NewFromInt(int64(u.CachedImage)).Mul(decimal.NewFromInt(2)))
	return cost.Shift(-6)
}

// EstimateImageOutputTokens follows the OpenAI calculator for one completed
// image. Codex defaults to GPT-Image-2. Resolve missing or auto quality
// and size independently, using medium and 1024x1024 respectively.
// https://developers.openai.com/api/docs/guides/image-generation#calculating-costs
func EstimateImageOutputTokens(model, quality, size string) int {
	width, height, _ := strings.Cut(strings.ToLower(strings.TrimSpace(size)), "x")
	w, errW := strconv.Atoi(width)
	h, errH := strconv.Atoi(height)
	if errW != nil || errH != nil || w <= 0 || h <= 0 || max(w, h) > 3840 ||
		w%16 != 0 || h%16 != 0 || max(w, h) > 3*min(w, h) || w*h < 655360 || w*h > 8294400 {
		w, h = 1024, 1024
	}

	quality = strings.ToLower(strings.TrimSpace(quality))
	v26 := strings.HasPrefix(model, "gpt-image-2.6-")
	side := 48
	if v26 || strings.HasPrefix(model, "gpt-image-2.5-") {
		switch quality {
		case "low":
			side = 16
		case "high":
			side = 48
		case "xhigh":
			side = 64
		case "max":
			side = 96
		default:
			quality, side = "medium", 24
		}
	} else {
		switch quality {
		case "low":
			side = 16
		case "high":
			side = 96
		}
	}
	// The short grid edge rounds to nearest even. Round the pixel-adjusted
	// grid up before applying the additional 2.6 low/medium multiplier.
	short := math.RoundToEven(float64(side*min(w, h)) / float64(max(w, h)))
	tokens := math.Ceil(float64(side) * short * float64(2_000_000+w*h) / 4_000_000)
	if v26 {
		switch quality {
		case "low":
			tokens = math.Ceil(tokens * 42 / 10)
		case "medium":
			tokens = math.Ceil(tokens * 33 / 10)
		}
	}
	return int(tokens)
}
