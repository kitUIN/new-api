package types

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWithSubscriptionRatio(t *testing.T) {
	for _, tc := range []struct{ base, subscription, want float64 }{
		{0.22, 0.5, 0.11},
		{0.22, 0.462, 0.102},
		{0.22, 0.46, 0.102},
		{0.1, 3, 0.3},
		{0.001, 0.01, 0.001},
		{0, 0.5, 0},
		{0.22, 0, 0},
	} {
		base := GroupRatioInfo{GroupRatio: tc.base, GroupSpecialRatio: tc.base, HasSpecialRatio: true}
		priced := base.WithSubscriptionRatio(&tc.subscription)
		require.Equal(t, tc.want, priced.GroupRatio, "%g × %g", tc.base, tc.subscription)
		require.Equal(t, tc.base, *priced.OriginalGroupRatio)
		require.Equal(t, tc.base, priced.GroupSpecialRatio)
		require.Equal(t, tc.base, base.GroupRatio)
	}
	one := 1.0
	base := GroupRatioInfo{GroupRatio: 0.12345}
	require.Equal(t, base, base.WithSubscriptionRatio(nil))
	require.Equal(t, base, base.WithSubscriptionRatio(&one))
}
