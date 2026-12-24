package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

// A detector owns its plan and results. Both use the same channel test
// transport, model validation, and bounded scheduling loop.
type channelDetector[R any] struct {
	label       string
	config      func(*model.Channel) (name string, stream bool)
	dueIDs      func(int64) ([]int, error)
	claim       func(*model.Channel, bool, int64) (bool, error)
	setSchedule func(*model.Channel, string, int, int64, bool) error
	detect      func(context.Context, service.ChannelSample) R
	finish      func(ch *model.Channel, name string, scheduled bool, result R, failure string)
}

func detectorChannel(c *gin.Context, withKey bool) *model.Channel {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的渠道 ID")
		return nil
	}
	channel, err := model.GetChannelById(id, withKey)
	if err != nil {
		common.ApiError(c, err)
		return nil
	}
	return channel
}

func supportsDetectorModel(channel *model.Channel, name string) bool {
	if name == "" || len(name) > 255 || strings.HasSuffix(name, ratio_setting.CompactModelSuffix) {
		return false
	}
	for _, source := range channel.GetModels() {
		if strings.TrimSpace(source) == name {
			return true
		}
	}
	return channel.SupportsMappedModel(name)
}

func (d channelDetector[R]) test(c *gin.Context) {
	var request struct {
		Model  string `json:"model"`
		Stream *bool  `json:"stream"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	channel := detectorChannel(c, true)
	if channel == nil {
		return
	}
	name := strings.TrimSpace(request.Model)
	if !supportsDetectorModel(channel, name) {
		common.ApiErrorMsg(c, "请选择渠道已配置的文本模型")
		return
	}
	claimed, err := d.claim(channel, false, common.GetTimestamp())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !claimed {
		common.ApiErrorMsg(c, "该渠道已禁用或正在进行"+d.label)
		return
	}
	_, stream := d.config(channel)
	if request.Stream != nil {
		stream = *request.Stream
	}
	go d.run(channel, name, false, stream)
	common.ApiSuccess(c, nil)
}

func (d channelDetector[R]) updateSchedule(c *gin.Context) {
	var request struct {
		Model           string `json:"model"`
		IntervalMinutes *int   `json:"interval_minutes"`
		Stream          *bool  `json:"stream"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || request.IntervalMinutes == nil {
		common.ApiErrorMsg(c, "请指定"+d.label+"间隔")
		return
	}
	channel := detectorChannel(c, false)
	if channel == nil {
		return
	}
	minutes := *request.IntervalMinutes
	name := strings.TrimSpace(request.Model)
	if minutes != 0 && !supportsDetectorModel(channel, name) {
		common.ApiErrorMsg(c, "请选择渠道已配置的文本模型")
		return
	}
	_, stream := d.config(channel)
	if request.Stream != nil {
		stream = *request.Stream
	}
	if err := d.setSchedule(channel, name, minutes, common.GetTimestamp(), stream); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// All terminal paths must release this detector's claim, including model
// removal between scheduling and execution and failures selecting a key.
func (d channelDetector[R]) run(ch *model.Channel, name string, scheduled, stream bool) {
	var result R
	var failure string
	defer func() {
		if recover() != nil {
			common.SysError(fmt.Sprintf("%s panicked on channel %d", d.label, ch.Id))
			failure = "detector_error"
		}
		d.finish(ch, name, scheduled, result, failure)
	}()
	if !supportsDetectorModel(ch, name) {
		failure = "invalid_model"
		return
	}
	sample, err := d.sampler(ch, name, stream)
	if err != nil {
		failure = "request_error"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), model.ChannelCheckTimeout)
	defer cancel()
	result = d.detect(ctx, sample)
}

// Pin one enabled key for the whole round without mutating cached channels.
func (d channelDetector[R]) sampler(ch *model.Channel, name string, stream bool) (service.ChannelSample, error) {
	selected := *ch
	if ch.ChannelInfo.IsMultiKey {
		key, _, err := ch.GetNextEnabledKey()
		if err != nil {
			return nil, err
		}
		selected.Key = key
		selected.ChannelInfo = model.ChannelInfo{}
	}
	return func(ctx context.Context, prompt string) (string, error) {
		return d.sample(ctx, &selected, name, prompt, stream)
	}, nil
}

func (d channelDetector[R]) sample(ctx context.Context, ch *model.Channel, name, prompt string, useStream bool) (string, error) {
	endpoint := normalizeChannelTestEndpoint(ch, name, "")
	var request dto.Request
	if endpoint == string(constant.EndpointTypeOpenAIResponse) {
		input, err := common.Marshal([]map[string]string{{"role": "user", "content": prompt}})
		if err != nil {
			return "", err
		}
		request = &dto.OpenAIResponsesRequest{Input: input, Store: []byte("false"), Stream: lo.ToPtr(useStream)}
	} else {
		endpoint = string(constant.EndpointTypeOpenAI)
		request = &dto.GeneralOpenAIRequest{
			Messages: []dto.Message{{Role: "user", Content: prompt}},
			Stream:   lo.ToPtr(useStream),
		}
		if useStream {
			request.(*dto.GeneralOpenAIRequest).StreamOptions = &dto.StreamOptions{IncludeUsage: true}
		}
	}
	result := testChannelWithOptions(ch, name, endpoint, useStream, "", channelTestOptions{
		ctx: ctx, request: request, fullStream: true, skipPricing: true, usageLogLabel: d.label, usageLogModel: name,
	})
	if result.localErr != nil {
		return "", result.localErr
	}
	if !useStream && endpoint == string(constant.EndpointTypeOpenAIResponse) {
		var response dto.OpenAIResponsesResponse
		if err := common.Unmarshal(result.responseBody, &response); err != nil {
			return "", err
		}
		return service.ExtractOutputTextFromResponses(&response), nil
	}
	if useStream {
		return extractDetectorStreamText(endpoint, result.responseBody)
	}
	var response dto.OpenAITextResponse
	if err := common.Unmarshal(result.responseBody, &response); err != nil {
		return "", err
	}
	if len(response.Choices) == 0 {
		return "", errors.New("empty detector response")
	}
	return response.Choices[0].Message.StringContent(), nil
}

func extractDetectorStreamText(endpoint string, body []byte) (string, error) {
	var text strings.Builder
	found := false
	for line := range bytes.Lines(body) {
		payload, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:"))
		if !ok {
			continue
		}
		payload = bytes.TrimSpace(payload)
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		if endpoint == string(constant.EndpointTypeOpenAIResponse) {
			var event dto.ResponsesStreamResponse
			if err := common.Unmarshal(payload, &event); err != nil {
				return "", err
			}
			if event.Type == "response.output_text.delta" {
				text.WriteString(event.Delta)
				found = true
			}
			continue
		}
		var event dto.ChatCompletionsStreamResponse
		if err := common.Unmarshal(payload, &event); err != nil {
			return "", err
		}
		for _, choice := range event.Choices {
			if content := choice.Delta.GetContentString(); content != "" {
				text.WriteString(content)
				found = true
			}
		}
	}
	if !found {
		return "", errors.New("empty detector stream response")
	}
	return text.String(), nil
}

func (d channelDetector[R]) testDue() {
	ids, err := d.dueIDs(common.GetTimestamp())
	if err != nil {
		common.SysError("listing channels for " + d.label + " failed: " + err.Error())
		return
	}
	var wg sync.WaitGroup
	workers := make(chan struct{}, 3)
	for _, id := range ids {
		workers <- struct{}{}
		wg.Go(func() {
			defer func() { <-workers }()
			ch, err := model.GetChannelById(id, true)
			if err == nil {
				var claimed bool
				claimed, err = d.claim(ch, true, common.GetTimestamp())
				if claimed {
					name, stream := d.config(ch)
					d.run(ch, name, true, stream)
				}
			}
			if err != nil {
				common.SysError(fmt.Sprintf("scheduling %s for channel %d failed: %v", d.label, id, err))
			}
		})
	}
	wg.Wait()
}

var channelCheckTasksOnce sync.Once

func StartChannelCheckTasks() {
	if !common.IsMasterNode {
		return
	}
	channelCheckTasksOnce.Do(func() {
		for _, checkDue := range []func(){fingerprintDetector.testDue, degradationDetector.testDue} {
			go func() {
				ticker := time.NewTicker(time.Minute)
				defer ticker.Stop()
				for {
					checkDue()
					<-ticker.C
				}
			}()
		}
	})
}
