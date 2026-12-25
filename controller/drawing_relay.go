package controller

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// The legacy channel adapters use Gin's request metadata and response writer.
// Keep those details out of the job and its persistence contract.
func runDrawingRelay(ctx context.Context, t *model.Task, input *dto.ImageRequest, path, contentType string, body []byte, start func() error) ([]dto.ImageData, error) {
	begin := time.Now()
	user, err := model.GetUserCache(t.UserId)
	if err != nil {
		return nil, err
	}
	group := t.Group
	if group == "" {
		group = user.Group
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	storage, err := common.CreateBodyStorage(body)
	if err != nil {
		return nil, err
	}
	defer storage.Close()
	output := &drawingResponse{header: make(http.Header)}
	c := &gin.Context{Request: req, Writer: output}
	c.Set(common.KeyBodyStorage, storage)
	c.Set(common.RequestIdKey, t.TaskID)
	common.SetContextKey(c, constant.ContextKeyIsPlayground, true)
	user.WriteContext(c)
	c.Set("group", group)
	if err := middleware.SetupContextForToken(c, &model.Token{UserId: t.UserId, Name: "drawing-" + t.TaskID, Group: group, UnlimitedQuota: true}); err != nil {
		return nil, err
	}
	channel, selected, err := service.ResolveDrawingChannel(c, group, input.Model, input.Size)
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, fmt.Errorf("分组 %s 下没有支持模型 %s 和尺寸 %s 的渠道", group, input.Model, input.Size)
	}
	common.SetContextKey(c, constant.ContextKeyUsingGroup, selected)
	if apiErr := middleware.SetupContextForSelectedChannel(c, channel, input.Model); apiErr != nil {
		return nil, apiErr
	}
	if t.Action == "edit" {
		if err := req.ParseMultipartForm(32 << 20); err != nil {
			return nil, err
		}
		defer req.MultipartForm.RemoveAll()
	}
	if err := helper.NormalizeImageRequest(input, t.Action == "edit"); err != nil {
		return nil, err
	}
	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAIImage, input, nil)
	if err != nil {
		return nil, err
	}
	if err := start(); err != nil {
		return nil, err
	}
	if failure := executeRelay(c, info, input, begin, time.Now()); failure != nil {
		return nil, fmt.Errorf("%s", failure.ToOpenAIErrorForResponse().Message)
	}
	var response dto.ImageResponse
	if err := common.Unmarshal(output.body.Bytes(), &response); err != nil {
		return nil, fmt.Errorf("解析上游响应失败: %w", err)
	}
	if len(response.Data) == 0 {
		return nil, fmt.Errorf("绘图响应为空")
	}
	return response.Data, nil
}

type drawingResponse struct {
	gin.ResponseWriter
	body   bytes.Buffer
	header http.Header
	status int
}

func (w *drawingResponse) Header() http.Header { return w.header }
func (w *drawingResponse) Status() int {
	if w.status == 0 {
		return 200
	}
	return w.status
}
func (w *drawingResponse) Written() bool { return w.status != 0 }
func (w *drawingResponse) Size() int     { return w.body.Len() }
func (w *drawingResponse) WriteHeader(status int) {
	if !w.Written() {
		w.status = status
	}
}
func (w *drawingResponse) WriteHeaderNow() { w.WriteHeader(200) }
func (w *drawingResponse) Flush()          { w.WriteHeaderNow() }
func (w *drawingResponse) Write(data []byte) (int, error) {
	w.WriteHeaderNow()
	return w.body.Write(data)
}
func (w *drawingResponse) WriteString(data string) (int, error) { return w.Write([]byte(data)) }
