package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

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
			require.NotContains(t, string(raw), "大狗叫 Ciallo")
			require.NotContains(t, string(raw), `"truncated"`)
			for i, check := range result.Checks {
				require.False(t, check.Truncated)
				if check.Status == "request_error" {
					require.Empty(t, check.Reply)
				} else {
					require.Equal(t, []string{tc.first, tc.second}[i], check.Reply)
				}
			}
		})
	}
}

func TestDetectChannelDegradationReplyLimit(t *testing.T) {
	prefix := strings.Repeat("猫", maxDegradationReplyRunes)
	result := DetectChannelDegradation(t.Context(), func(_ context.Context, prompt string) (string, error) {
		if prompt == "ciallo" {
			return prefix + "Ciallo", nil
		}
		return prefix, nil
	})
	require.Equal(t, "mismatch", result.Checks[0].Status)
	require.False(t, result.Checks[0].Truncated)
	require.Equal(t, "passed", result.Checks[1].Status)
	require.True(t, result.Checks[1].Truncated)
	for _, check := range result.Checks {
		require.True(t, utf8.ValidString(check.Reply))
		require.Equal(t, prefix, check.Reply)
	}
	raw, err := common.Marshal(result)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"truncated":true`)
	require.Contains(t, string(raw), `"reply":"`+prefix+`"`)
}

func TestDetectChannelDegradationCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := DetectChannelDegradation(ctx, func(context.Context, string) (string, error) {
		cancel()
		return "partial 大狗叫", nil
	})
	for _, check := range result.Checks {
		require.Equal(t, "request_error", check.Status)
		require.Empty(t, check.Reply)
		require.False(t, check.Truncated)
	}
}
