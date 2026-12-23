package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestApplySystemUpdateSurvivesDisconnect(t *testing.T) {
	requestCtx, disconnect := context.WithTimeout(t.Context(), time.Minute)
	defer disconnect()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequestWithContext(requestCtx, http.MethodPost, "/api/system/update",
		strings.NewReader(`{"repository":"owner/repo","version":"v2"}`))

	var updateCtx context.Context
	applySystemUpdate(c, func(ctx context.Context, repository, version string) (*service.SystemUpdateInfo, error) {
		updateCtx = ctx
		disconnect() // The browser leaves while the release is downloading.
		require.NoError(t, ctx.Err())
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		requestDeadline, _ := requestCtx.Deadline()
		require.True(t, deadline.After(requestDeadline))
		require.Equal(t, "owner/repo", repository)
		require.Equal(t, "v2", version)
		return &service.SystemUpdateInfo{LatestVersion: version}, nil
	})

	require.NotNil(t, updateCtx)
	require.ErrorIs(t, updateCtx.Err(), context.Canceled)
	var result struct {
		Success bool
		Data    service.SystemUpdateInfo
	}
	require.NoError(t, common.DecodeJson(recorder.Body, &result))
	require.True(t, result.Success)
	require.Equal(t, "v2", result.Data.LatestVersion)
}

func TestApplySystemUpdateReleasesContextOnError(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/system/update",
		strings.NewReader(`{"repository":"owner/repo","version":"v2"}`))

	var updateCtx context.Context
	applySystemUpdate(c, func(ctx context.Context, _, _ string) (*service.SystemUpdateInfo, error) {
		updateCtx = ctx
		return nil, errors.New("checksum mismatch")
	})

	require.NotNil(t, updateCtx)
	require.ErrorIs(t, updateCtx.Err(), context.Canceled)
	var result struct {
		Success bool
		Message string
	}
	require.NoError(t, common.DecodeJson(recorder.Body, &result))
	require.False(t, result.Success)
	require.Equal(t, "checksum mismatch", result.Message)
}
