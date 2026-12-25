package routing

import (
	"github.com/stretchr/testify/require"
	"math/rand"
	"testing"
)

func TestPickReproducible(t *testing.T) {
	for _, pool := range [][]Choice{{{1, 0}, {2, 2}, {3, 4}}, {{1, 0}, {2, 0}}} {
		a, b := rand.New(rand.NewSource(57)), rand.New(rand.NewSource(57))
		for range 50 {
			draw := Pick(pool, a.Intn)
			require.Equal(t, draw, Pick(pool, b.Intn))
			if draw.Total > 0 {
				require.NotZero(t, draw.Weight)
			}
		}
	}
}
