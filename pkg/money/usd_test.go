package money_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/stretchr/testify/require"
)

func TestDollarsAtJSONAndSQLBoundaries(t *testing.T) {
	for _, raw := range []string{"0", "1", "0.000000001", "-0.123456789", "1000.2345"} {
		a, err := money.Parse(raw)
		require.NoError(t, err)
		b, err := common.Marshal(a)
		require.NoError(t, err)
		require.Equal(t, raw, string(b))
		var decoded money.USD
		require.NoError(t, common.Unmarshal(b, &decoded))
		require.Equal(t, a, decoded)
		sql, err := a.Value()
		require.NoError(t, err)
		require.Equal(t, raw, sql)
		require.NoError(t, decoded.Scan([]byte(raw)))
		require.Equal(t, a, decoded)
	}
	for _, raw := range []string{"9223372037", "1e1000000", "NaN"} {
		_, err := money.Parse(raw)
		require.Error(t, err)
	}
}
