package ratio_setting

import (
	_ "embed"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
)

const TokenPricesKey = "ModelTokenPrices"

type TokenCatalog map[string]types.TokenPrices

func ParseTokenPrices(raw string) (TokenCatalog, error) {
	var rows TokenCatalog
	if err := common.UnmarshalJsonStr(raw, &rows); err != nil {
		return nil, err
	}
	var fields map[string]struct {
		Input  *float64 `json:"input"`
		Output *float64 `json:"output"`
	}
	if err := common.UnmarshalJsonStr(raw, &fields); err != nil || rows == nil {
		return nil, fmt.Errorf("invalid USD price list")
	}
	for name, p := range rows {
		if strings.TrimSpace(name) == "" || fields[name].Input == nil || fields[name].Output == nil {
			return nil, fmt.Errorf("%s: input and output prices in USD are required", name)
		}
		for _, v := range []*float64{&p.Input, &p.Output, p.CacheRead, p.CacheWrite, p.CacheWrite1h, p.Image, p.AudioInput, p.AudioOutput} {
			if v != nil && (*v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0)) {
				return nil, fmt.Errorf("%s: invalid USD price", name)
			}
		}
	}
	return rows, nil
}

func PublishTokenPrices(rows TokenCatalog) {
	book := CurrentPrices()
	book.Tokens = rows
	PublishPrices(book)
}

//go:embed token_prices.json
var DefaultTokenPricesJSON string

var defaultTokenPrices = func() TokenCatalog {
	catalog, err := ParseTokenPrices(DefaultTokenPricesJSON)
	if err != nil {
		panic(err)
	}
	return catalog
}()

// Catalogs are immutable after publication. A request keeps its own quote.
func TokenPricesSnapshot() TokenCatalog { return CurrentPrices().Tokens }

func GetTokenPrices(name string) (types.TokenPrices, bool) { return CurrentPrices().TokenPrice(name) }

func (p PriceBook) TokenPrice(name string) (types.TokenPrices, bool) {
	v, ok := lookupPrice(p.Tokens, name)
	if ok {
		return v, true
	}
	return types.TokenPrices{Input: 75, Output: 75}, operation_setting.SelfUseModeEnabled
}

// Only use provider cost to infer missing counts with an unmodified quote.
func IsDefaultTokenPrice(name string, p *types.TokenPrices) bool {
	d, ok := defaultTokenPrices[FormatMatchingModelName(name)]
	return ok && p != nil && d.Input == p.Input && d.Output == p.Output &&
		types.PriceOr(d.CacheRead, d.Input) == types.PriceOr(p.CacheRead, p.Input) &&
		types.PriceOr(d.CacheWrite, d.Input) == types.PriceOr(p.CacheWrite, p.Input)
}

func ParseFixedPrices(raw string) (map[string]float64, error) {
	var prices map[string]*float64
	if err := common.UnmarshalJsonStr(raw, &prices); err != nil || prices == nil {
		return nil, fmt.Errorf("invalid per-call prices")
	}
	out := make(map[string]float64, len(prices))
	for name, p := range prices {
		if strings.TrimSpace(name) == "" || p == nil || *p < 0 {
			return nil, fmt.Errorf("%s: invalid USD price", name)
		}
		out[name] = *p
	}
	return out, nil
}
