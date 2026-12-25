package ratio_setting

import (
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// A single snapshot keeps the fixed and token prices consistent when a model
// changes billing mode. Published maps are read-only.
type PriceBook struct {
	Tokens TokenCatalog
	Fixed  map[string]float64
}

var currentPrices atomic.Pointer[PriceBook]

func CurrentPrices() PriceBook {
	if p := currentPrices.Load(); p != nil {
		return *p
	}
	return PriceBook{Tokens: defaultTokenPrices, Fixed: defaultModelPrice}
}

func PublishPrices(prices PriceBook) { currentPrices.Store(&prices) }

func GetExposedData() gin.H {
	p := CurrentPrices()
	return gin.H{"token_prices": p.Tokens, "model_price": p.Fixed}
}

func ModelPrice2JSONString() string {
	raw, err := common.Marshal(CurrentPrices().Fixed)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func UpdateModelPriceByJSONString(raw string) error {
	prices := CurrentPrices()
	fixed, err := ParseFixedPrices(raw)
	if err != nil {
		return err
	}
	prices.Fixed = fixed
	PublishPrices(prices)
	return nil
}
