package types

import (
	"fmt"

	"github.com/shopspring/decimal"
)

type GroupRatioInfo struct {
	OriginalGroupRatio     *float64                 `json:",omitempty"`
	SubscriptionModelRatio *float64                 `json:",omitempty"`
	TimedRatio             *GroupTimedRatioSnapshot `json:",omitempty"`
	GroupRatio             float64
	GroupSpecialRatio      float64
	HasSpecialRatio        bool
}

// WithSubscriptionRatio applies the model override to the resolved group, after
// user and timed pricing. Leave unconfigured groups at their original precision.
func (g GroupRatioInfo) WithSubscriptionRatio(ratio *float64) GroupRatioInfo {
	if ratio == nil || *ratio == 1 {
		return g
	}
	original := g.GroupRatio
	g.OriginalGroupRatio = &original
	g.SubscriptionModelRatio = ratio
	g.GroupRatio = decimal.NewFromFloat(original).Mul(decimal.NewFromFloat(*ratio)).RoundCeil(3).InexactFloat64()
	return g
}

type GroupTimedRatioSnapshot struct {
	OriginalRatio float64 `json:"original_ratio"`
	Ratio         float64 `json:"ratio"`
	Start         int64   `json:"start"`
	End           int64   `json:"end"`
	Remark        string  `json:"remark"`
}

type PriceData struct {
	FreeModel            bool
	ModelPrice           float64
	ModelRatio           float64
	CompletionRatio      float64
	CacheRatio           float64
	CacheCreationRatio   float64
	CacheCreation5mRatio float64
	CacheCreation1hRatio float64
	ImageRatio           float64
	AudioRatio           float64
	AudioCompletionRatio float64
	OtherRatios          map[string]float64
	UsePrice             bool
	Quota                int     // 按次计费的最终额度（MJ / Task）
	QuotaToPreConsume    int     // 按量计费的预消耗额度
	WebSearchPrice       float64 // USD per thousand standalone searches
	GroupRatioInfo       GroupRatioInfo
}

// A standalone web.run request is one search, regardless of the number of
// commands. Use the original tool price and the currently routed group.
func (p PriceData) AlphaSearchQuota(quotaPerUnit float64) int {
	return int(decimal.NewFromFloat(p.WebSearchPrice).
		Div(decimal.NewFromInt(1000)).Mul(decimal.NewFromFloat(p.GroupRatioInfo.GroupRatio)).
		Mul(decimal.NewFromFloat(quotaPerUnit)).Round(0).IntPart())
}

func (p *PriceData) AddOtherRatio(key string, ratio float64) {
	if p.OtherRatios == nil {
		p.OtherRatios = make(map[string]float64)
	}
	if ratio <= 0 {
		return
	}
	p.OtherRatios[key] = ratio
}

func (p *PriceData) ToSetting() string {
	return fmt.Sprintf("ModelPrice: %f, ModelRatio: %f, CompletionRatio: %f, CacheRatio: %f, GroupRatio: %f, UsePrice: %t, CacheCreationRatio: %f, CacheCreation5mRatio: %f, CacheCreation1hRatio: %f, QuotaToPreConsume: %d, ImageRatio: %f, AudioRatio: %f, AudioCompletionRatio: %f", p.ModelPrice, p.ModelRatio, p.CompletionRatio, p.CacheRatio, p.GroupRatioInfo.GroupRatio, p.UsePrice, p.CacheCreationRatio, p.CacheCreation5mRatio, p.CacheCreation1hRatio, p.QuotaToPreConsume, p.ImageRatio, p.AudioRatio, p.AudioCompletionRatio)
}
