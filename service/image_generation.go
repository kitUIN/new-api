package service

import (
	"math"

	"github.com/QuantumNous/new-api/internal/pricing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// Discard invalid counters before arithmetic on provider-supplied totals.
func imageTokenCount(n int) int {
	if n < 0 || n > math.MaxInt32 {
		return 0
	}
	return n
}

// The caller has verified that this attempt produced at least one image.
func imageGenerationUsage(info *relaycommon.RelayInfo) pricing.ImageGeneration {
	var u pricing.ImageGeneration
	if reported := info.ImageGenerationUsage; reported != nil {
		u.ImageOutput = imageTokenCount(reported.OutputTokens)
		if details := reported.OutputTokensDetails; details != nil {
			if images := imageTokenCount(details.ImageTokens); images > 0 {
				u.ImageOutput = images
			} else {
				u.ImageOutput -= imageTokenCount(details.TextTokens)
			}
		}
		u.TextInput = imageTokenCount(reported.InputTokensDetails.TextTokens)
		u.ImageInput = imageTokenCount(reported.InputTokensDetails.ImageTokens)
		if total := imageTokenCount(reported.InputTokens); total > 0 {
			// Use the lower text rate for unclassified input and never bill
			// more than the reported total if the breakdown is inconsistent.
			u.ImageInput = min(u.ImageInput, max(0, total-u.TextInput))
			u.TextInput = total - u.ImageInput
		}
		if cache := reported.CachedTokensDetails; cache != nil {
			u.CachedImage = min(u.ImageInput, max(0, cache.ImageTokens))
			u.CachedText = min(u.TextInput, max(0, cache.TextTokens))
		} else if reported.CachedTokens > 0 {
			// If the split is unknown, apply the larger discount first.
			u.CachedImage = min(u.ImageInput, reported.CachedTokens)
			u.CachedText = min(u.TextInput, reported.CachedTokens-u.CachedImage)
		}
	}
	if u.ImageOutput <= 0 {
		u.Estimated = true
		u.ImageOutput = 0
		for _, image := range info.GeneratedImages {
			u.ImageOutput += pricing.EstimateImageOutputTokens(info.ImageGenerationModel, image.Quality, image.Size)
		}
	}
	return u
}
