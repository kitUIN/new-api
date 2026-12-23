package service

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/Ikaleio/dubias/sdk/go"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var fingerprintBank struct {
	sync.Mutex
	detector *lmfpd.Detector
	reloadAt time.Time
}

// Load lazily, sharing the parsed bank between channels. Periodic loads let
// the SDK check its disk cache and pick up background reference updates.
func loadFingerprintDetector(ctx context.Context) *lmfpd.Detector {
	fingerprintBank.Lock()
	defer fingerprintBank.Unlock()
	if time.Now().Before(fingerprintBank.reloadAt) {
		return fingerprintBank.detector
	}
	options := lmfpd.LoadOptions{}
	if dir := os.Getenv("LMFPD_DATA_DIR"); dir != "" {
		options.Sources = []string{dir}
	}
	loadCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	detector, err := lmfpd.Load(loadCtx, options)
	if err != nil {
		common.SysError("failed to load fingerprint reference data: " + err.Error())
		fingerprintBank.reloadAt = time.Now().Add(time.Minute)
	} else {
		fingerprintBank.detector = detector
		fingerprintBank.reloadAt = time.Now().Add(time.Hour)
	}
	return fingerprintBank.detector
}

type fingerprintAnalyzer interface {
	Analyze([]lmfpd.Output, bool) (*lmfpd.Analysis, error)
}

type FingerprintSample func(ctx context.Context, prompt string) (string, error)

// Generate and score locally. Only the existing channel test adapter sees
// credentials. Sequential requests also work on single-concurrency channels.
func DetectChannelFingerprint(ctx context.Context, sample FingerprintSample) model.FingerprintResult {
	detector := loadFingerprintDetector(ctx)
	if detector == nil {
		return model.FingerprintResult{Decision: "reference_error"}
	}
	return scoreChannelFingerprint(ctx, detector, sample)
}

func scoreChannelFingerprint(ctx context.Context, detector fingerprintAnalyzer, sample FingerprintSample) model.FingerprintResult {
	challenges, err := lmfpd.GenerateChallenges(3)
	if err != nil {
		return model.FingerprintResult{Decision: "detector_error"}
	}
	outputs := make([]lmfpd.Output, 0, len(challenges))
	for _, challenge := range challenges {
		if ctx.Err() != nil {
			break
		}
		sampleCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		text, err := sample(sampleCtx, challenge.Prompt)
		cancel()
		if err == nil {
			outputs = append(outputs, lmfpd.Output{Text: text, ExpectedCount: challenge.ExpectedCount})
		}
	}
	if len(outputs) == 0 {
		return model.FingerprintResult{Decision: "request_error"}
	}
	analysis, err := detector.Analyze(outputs, false)
	if err != nil {
		return model.FingerprintResult{Decision: "detector_error"}
	}
	return model.FingerprintResult{
		Decision:    analysis.Decision,
		Prediction:  analysis.Prediction,
		Probability: analysis.Probability,
		UsedOutputs: analysis.UsedOutputs,
	}
}
