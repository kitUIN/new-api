package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestChannelStatsRejectInvalidFilters(t *testing.T) {
	for _, query := range []string{
		"start_timestamp=bad&end_timestamp=20",
		"start_timestamp=0",
		"start_timestamp=20&end_timestamp=10",
		"start_timestamp=0&end_timestamp=20&user_id=0",
		"start_timestamp=0&end_timestamp=20&user_id=bad",
		"start_timestamp=0&end_timestamp=20&dimension=other",
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/data/channels?"+query, nil)
		GetQuotaDatesByChannel(c)
		require.Equal(t, http.StatusBadRequest, w.Code, query)
	}
}
