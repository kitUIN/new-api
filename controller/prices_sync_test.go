package controller

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncPricesInUSD(t *testing.T) {
	sheet, err := openRouterPrices(strings.NewReader(`{"data":[
 {"id":"m","pricing":{"prompt":"0","completion":"0.00000245","input_cache_read":"0","input_cache_write":"0.00000035"}},
 {"id":"invalid","pricing":{"prompt":"-1","completion":"0"}},
 {"id":"missing","pricing":{"prompt":"1"}},
 {"id":"free","pricing":{"prompt":"0","completion":"0"}}]}`))
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"m": 0, "free": 0}, sheet["input_price"])
	require.Equal(t, map[string]float64{"m": 2.45, "free": 0}, sheet["output_price"])
	require.Equal(t, map[string]float64{"m": 0}, sheet["cache_read_price"])
	require.Equal(t, 0.35, sheet["cache_write_price"]["m"])
	require.NotContains(t, sheet, "completion_ratio")

	dev, err := modelsDevPrices(strings.NewReader(`{"provider":{"models":{"m":{"cost":{"input":0,"output":2.45,"cache_read":0,"cache_write":0.35}}}}}`))
	require.NoError(t, err)
	require.Equal(t, 2.45, dev["output_price"]["m"])
	require.Equal(t, 0.35, dev["cache_write_price"]["m"])
	require.NotContains(t, buildDifferences(sheet, []upstreamResult{{Name: "dev", Data: dev}}), "m")
}

func TestGatewayPriceFormatsAndZeroChanges(t *testing.T) {
	config, err := gatewayPrices([]byte(`{"token_prices":{"m":{"input":0,"output":2.45,"audio_output":0,"cache_write_1h":5}},"model_price":{"fixed":0.03},"model_ratio":{"m":10}}`))
	require.NoError(t, err)
	listing, err := gatewayPrices([]byte(`[{"model_name":"m","token_prices":{"input":0,"output":2.45,"audio_output":0,"cache_write_1h":5}},{"model_name":"fixed","quota_type":1,"model_price":0.03},{"model_name":"unconfigured","quota_type":0}]`))
	require.NoError(t, err)
	require.Equal(t, config, listing)
	require.Equal(t, map[string]float64{"m": 0}, config["audio_output_price"])
	require.Equal(t, 5.0, config["cache_write_1h_price"]["m"])
	require.Equal(t, 0.03, config["model_price"]["fixed"])
	diffs := buildDifferences(priceSheet{"output_price": {"m": 2.45}}, []upstreamResult{{Name: "gateway", Data: config}})
	require.NotContains(t, diffs["m"], "output_price")
	require.Equal(t, 0.0, diffs["m"]["input_price"].Upstreams["gateway"])
	require.Nil(t, diffs["m"]["input_price"].Current)
	legacy, err := gatewayPrices([]byte(`{"model_ratio":{"m":1},"completion_ratio":{"m":3},"quota_per_unit":1000000}`))
	require.NoError(t, err)
	require.Equal(t, 3.0, legacy["output_price"]["m"])
}
