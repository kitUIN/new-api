package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWebPageLimitExcludesOnlyExistingStaticAssets(t *testing.T) {
	files := fstest.MapFS{
		"web/dist/index.html":           {},
		"web/dist/static/js/async/a.js": {},
		"web/dist/static/css/app.css":   {},
	}
	engine := gin.New()
	remaining := 1
	engine.Use(limitWebPages(files, func(c *gin.Context) {
		if remaining == 0 {
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}
		remaining--
	}))
	engine.NoRoute(func(c *gin.Context) { c.Status(http.StatusOK) })
	request := func(method, path string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Code
	}

	for range 80 {
		require.Equal(t, http.StatusOK, request(http.MethodGet, "/static/js/async/a.js?v=1"))
	}
	require.Equal(t, http.StatusOK, request(http.MethodGet, "/channels"))
	require.Equal(t, http.StatusOK, request(http.MethodHead, "/static/css/app.css"))
	require.Equal(t, http.StatusOK, request(http.MethodGet, "/static/js/async/a.js"))
	for _, path := range []string{"/", "/channels", "/index.html", "/static/js", "/static/missing.js", "/static/../index.html"} {
		require.Equal(t, http.StatusTooManyRequests, request(http.MethodGet, path), path)
	}
	require.Equal(t, http.StatusTooManyRequests, request(http.MethodPost, "/static/js/async/a.js"))
}
