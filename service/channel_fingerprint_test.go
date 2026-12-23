package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Ikaleio/dubias/sdk/go"
	"github.com/stretchr/testify/require"
)

type fingerprintAnalyzerFunc func([]lmfpd.Output, bool) (*lmfpd.Analysis, error)

func (f fingerprintAnalyzerFunc) Analyze(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
	return f(outputs, strict)
}

func TestScoreChannelFingerprint(t *testing.T) {
	for _, tc := range []struct {
		valid int
		want  string
	}{{3, "scored"}, {2, "partial"}, {1, "partial"}, {0, "request_error"}} {
		t.Run(tc.want, func(t *testing.T) {
			prompts := map[string]bool{}
			sample := func(ctx context.Context, prompt string) (string, error) {
				_, hasDeadline := ctx.Deadline()
				require.True(t, hasDeadline)
				require.NotEmpty(t, prompt)
				prompts[prompt] = true
				if len(prompts) > tc.valid {
					return "private", errors.New("upstream credentials must not leak")
				}
				return "numbers", nil
			}
			detector := fingerprintAnalyzerFunc(func(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
				require.False(t, strict)
				require.Positive(t, tc.valid)
				require.Len(t, outputs, tc.valid)
				for _, out := range outputs {
					require.Equal(t, "numbers", out.Text)
					require.Positive(t, out.ExpectedCount)
				}
				a := &lmfpd.Analysis{Decision: tc.want, Prediction: "candidate", UsedOutputs: len(outputs)}
				if len(outputs) == 3 {
					probability := 0.85
					a.Probability = &probability
				}
				return a, nil
			})
			result := scoreChannelFingerprint(context.Background(), detector, sample)
			require.Len(t, prompts, 3)
			require.Equal(t, tc.want, result.Decision)
			require.Equal(t, tc.valid, result.UsedOutputs)
			if tc.valid == 3 {
				require.Equal(t, 0.85, *result.Probability)
			} else {
				require.Nil(t, result.Probability)
			}
		})
	}
}
