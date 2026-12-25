package middleware

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMemorySuccessLimitChecksCompletedRequestsOnly(t *testing.T) {
	id := int(time.Now().UnixNano())
	call := func(status, limit int) int {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
		c.Set("id", id)
		memoryRateLimitHandler(c, 60, 0, limit, func() { c.Status(status) })
		return c.Writer.Status()
	}
	require.Equal(t, 503, call(503, 1))
	require.Equal(t, 502, call(502, 1))
	require.Equal(t, 200, call(200, 1))
	require.Equal(t, 429, call(200, 1))
	require.Equal(t, 200, call(200, 0))
	require.Equal(t, 200, call(200, 3))
	require.Equal(t, 429, call(200, 1))
}
