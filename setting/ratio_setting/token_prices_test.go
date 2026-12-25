package ratio_setting

import (
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestDirectPriceCatalog(t *testing.T) {
	old := TokenPricesSnapshot()
	t.Cleanup(func() { PublishTokenPrices(old) })
	for _, s := range []string{`null`, `{"m":{"input":1}}`, `{"m":{"input":null,"output":1}}`, `{"m":{"input":1,"output":-1}}`, `{"m":{"input":0,"output":0,"cache_read":-1}}`} {
		_, err := ParseTokenPrices(s)
		require.Error(t, err)
	}
	for _, s := range []string{`null`, `{"m":-1}`, `{"m":null}`} {
		_, err := ParseFixedPrices(s)
		require.Error(t, err)
	}
	rows, err := ParseTokenPrices(`{"gpt-5.4":{"input":0,"output":3.25,"cache_write":8,"cache_write_1h":0,"audio_output":0}}`)
	require.NoError(t, err)
	PublishTokenPrices(rows)
	p, ok := GetTokenPrices("gpt-5.4")
	require.True(t, ok)
	require.False(t, p.IsFree())
	require.Equal(t, 3.25, p.Output)
	require.NotContains(t, GetExposedData(), "completion_ratio")
	require.NotContains(t, GetExposedData(), "model_ratio")
	PublishTokenPrices(TokenCatalog{})
	require.Equal(t, "0.0000145", p.CostUSD(types.TokenUsage{Input: 100, Output: 2, CacheWrite: 1, CacheWrite1h: 9, AudioOutput: 8}).String())
	require.Equal(t, "0.000012", types.TokenPrices{Input: 2, Output: 4}.CostUSD(types.TokenUsage{CacheRead: 1, CacheWrite1h: 1, Image: 1, AudioInput: 1, AudioOutput: 1}).String())
}
