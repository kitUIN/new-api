package service

import (
	"context"
	"errors"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestDetectChannelDegradation(t *testing.T) {
	for _, tc := range []struct {
		name, first, second                 string
		firstStatus, secondStatus, decision string
	}{
		{"both substrings", "叮咚鸡，大狗叫！", "Hello, Ciallo～", "passed", "passed", "passed"},
		{"case sensitive", "大狗叫", "ciallo CIALLO", "passed", "mismatch", "mismatch"},
		{"first mismatch", "大狗", "Ciallo", "mismatch", "passed", "mismatch"},
		{"both wrong", "Ciallo", "大狗叫", "mismatch", "mismatch", "mismatch"},
		{"empty reply", " ", "Ciallo", "request_error", "passed", "request_error"},
		{"request failure", "大狗叫", "error", "passed", "request_error", "request_error"},
		{"still run second", "error", "ciallo", "request_error", "mismatch", "mismatch"},
		{"mismatch then failure", "叮咚鸡", "error", "mismatch", "request_error", "mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var prompts []string
			result := DetectChannelDegradation(t.Context(), func(ctx context.Context, prompt string) (string, error) {
				_, ok := ctx.Deadline()
				require.True(t, ok)
				prompts = append(prompts, prompt)
				answer := []string{tc.first, tc.second}[len(prompts)-1]
				if answer == "error" {
					return "大狗叫 Ciallo", errors.New("private upstream error")
				}
				return answer, nil
			})
			require.Equal(t, []string{"叮咚鸡", "ciallo"}, prompts)
			require.Equal(t, tc.decision, result.Decision)
			require.Len(t, result.Checks, 2)
			require.Equal(t, tc.firstStatus, result.Checks[0].Status)
			require.Equal(t, tc.secondStatus, result.Checks[1].Status)
			raw, err := common.Marshal(result)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "private")
			require.NotContains(t, string(raw), "Hello")
		})
	}
}
