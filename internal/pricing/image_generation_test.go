package pricing

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEstimateImageOutputTokens(t *testing.T) {
	for _, tc := range []struct {
		model, quality, size string
		tokens               int
	}{
		{"", "low", "1024x1024", 196},
		{"gpt-image-2", "medium", "1024x1024", 1756},
		{"gpt-image-2", "high", "1024x1024", 7024},
		{"gpt-image-2", "medium", "1536x1024", 1372},
		{"gpt-image-2", "medium", "1024x1536", 1372},
		{"gpt-image-2", "low", "1536x1024", 158},
		{"gpt-image-2", "high", "1536x1024", 5488},
		{"gpt-image-2", "medium", "1536x1104", 1508}, // 34.5 rounds to even
		{"gpt-image-2", "medium", "3840x2160", 3336},
		{"gpt-image-2.5-sunburst", "medium", "1536x1024", 343},
		{"gpt-image-2.6-flare", "medium", "1536x1024", 1132},
		{"gpt-image-2.6-sunburst", "low", "1024x1024", 824},
		{"gpt-image-2.6-flare", "xhigh", "1536x1024", 2459},
		{"", "auto", "auto", 1756},
		{"", "high", "0x0", 7024},
		{"", "medium", "9223372036854775807x1024", 1756},
	} {
		t.Run(tc.model+"/"+tc.quality+"/"+tc.size, func(t *testing.T) {
			require.Equal(t, tc.tokens, EstimateImageOutputTokens(tc.model, tc.quality, tc.size))
		})
	}
}
