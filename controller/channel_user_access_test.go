package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDisabledUserCannotReuseOriginChannel(t *testing.T) {
	db := setupUserQuotaTest(t)
	oldCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = oldCache })
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Task{}, &model.Midjourney{}))
	channel := model.Channel{Id: 1, Type: constant.ChannelTypeOpenAI, Key: "origin-key", Status: common.ChannelStatusEnabled, OtherSettings: `{"disabled_user_ids":[42]}`}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, db.Create(&model.Task{TaskID: "video", UserId: 42, ChannelId: channel.Id, Status: model.TaskStatusSuccess}).Error)
	require.NoError(t, db.Create(&model.Midjourney{MjId: "image", UserId: 42, ChannelId: channel.Id}).Error)

	engine := gin.New()
	engine.Use(func(c *gin.Context) { common.SetContextKey(c, constant.ContextKeyUserId, 42) })
	engine.POST("/v1/videos/:video_id/remix", RelayTask)
	engine.GET("/v1/videos/:task_id/content", VideoProxy)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/v1/videos/video/remix", nil),
		httptest.NewRequest(http.MethodGet, "/v1/videos/video/content", nil),
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		if req.Method == http.MethodPost {
			require.Contains(t, w.Body.String(), string(types.ErrorCodeUserNotAllowed))
		}
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/mj/task/image/image-seed", nil)
	c.AddParam("id", "image")
	common.SetContextKey(c, constant.ContextKeyUserId, 42)
	mjErr := relay.RelayMidjourneyTaskImageSeed(c)
	require.NotNil(t, mjErr)
	require.Contains(t, mjErr.Description, "已被禁用")
	require.Empty(t, c.Request.Header.Get("Authorization"))
}
