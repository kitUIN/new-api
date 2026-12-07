package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWalletHistoryRejectsInvalidRanges(t *testing.T) {
	for _, query := range []string{"start_time=-1", "end_time=abc", "start_time=200&end_time=100", "min_money=3&max_money=2", "min_money=NaN", "max_money=1.001", "record_type=unknown"} {
		t.Run(query, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/api/user/topup/self?"+query, nil)
			_, err := parseWalletHistoryFilter(c)
			require.Error(t, err)
		})
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/user/topup/self?min_money=0.01&max_money=0.50&channel=alipay&start_time=1&end_time=2", nil)
	filter, err := parseWalletHistoryFilter(c)
	require.NoError(t, err)
	require.Equal(t, 0.01, *filter.MinMoney)
	require.Equal(t, 0.50, *filter.MaxMoney)
}
