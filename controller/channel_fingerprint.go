package controller

import (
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
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

func fingerprintChannel(c *gin.Context, withKey bool) *model.Channel {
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

func supportsFingerprintModel(channel *model.Channel, name string) bool {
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

func TestChannelFingerprint(c *gin.Context) {
	var request struct {
		Model  string `json:"model"`
		Stream *bool  `json:"stream"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	channel := fingerprintChannel(c, true)
	if channel == nil {
		return
	}
	name := strings.TrimSpace(request.Model)
	if !supportsFingerprintModel(channel, name) {
		common.ApiErrorMsg(c, "请选择渠道已配置的文本模型")
		return
	}
	claimed, err := channel.ClaimFingerprint(false, common.GetTimestamp())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !claimed {
		common.ApiErrorMsg(c, "该渠道已禁用或正在进行指纹检测")
		return
	}
	// The reference download and three upstream requests can outlive the
	// admin's HTTP connection. The channel detail endpoint reports progress.
	stream := channel.Fingerprint.IsStream()
	if request.Stream != nil {
		stream = *request.Stream
	}
	go runChannelFingerprint(channel, name, false, stream)
	common.ApiSuccess(c, nil)
}

func UpdateChannelFingerprintSchedule(c *gin.Context) {
	var request struct {
		Model           string `json:"model"`
		IntervalMinutes *int   `json:"interval_minutes"`
		Stream          *bool  `json:"stream"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || request.IntervalMinutes == nil {
		common.ApiErrorMsg(c, "请指定指纹检测间隔")
		return
	}
	channel := fingerprintChannel(c, false)
	if channel == nil {
		return
	}
	minutes := *request.IntervalMinutes
	name := strings.TrimSpace(request.Model)
	if minutes != 0 && !supportsFingerprintModel(channel, name) {
		common.ApiErrorMsg(c, "请选择渠道已配置的文本模型")
		return
	}
	stream := channel.Fingerprint.IsStream()
	if request.Stream != nil {
		stream = *request.Stream
	}
	if err := channel.SetFingerprintSchedule(name, minutes, common.GetTimestamp(), stream); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func fingerprintSample(ctx context.Context, ch *model.Channel, name, prompt string, stream ...bool) (string, error) {
	useStream := true
	if len(stream) > 0 {
		useStream = stream[0]
	}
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
		ctx: ctx, request: request, skipPricing: true, usageLogLabel: "指纹检测", usageLogModel: name,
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
		return extractFingerprintStreamText(endpoint, result.responseBody)
	}
	var response dto.OpenAITextResponse
	if err := common.Unmarshal(result.responseBody, &response); err != nil {
		return "", err
	}
	if len(response.Choices) == 0 {
		return "", errors.New("empty fingerprint response")
	}
	return response.Choices[0].Message.StringContent(), nil
}

func extractFingerprintStreamText(endpoint string, body []byte) (string, error) {
	var text strings.Builder
	found := false
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if endpoint == string(constant.EndpointTypeOpenAIResponse) {
			var event dto.ResponsesStreamResponse
			if err := common.UnmarshalJsonStr(payload, &event); err != nil {
				return "", err
			}
			if event.Type == "response.output_text.delta" {
				text.WriteString(event.Delta)
				found = true
			}
			continue
		}
		var event dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(payload, &event); err != nil {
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
		return "", errors.New("empty fingerprint stream response")
	}
	return text.String(), nil
}

func runChannelFingerprint(ch *model.Channel, name string, scheduled bool, stream ...bool) {
	result := model.FingerprintResult{Decision: "request_error"}
	useStream := ch.Fingerprint.IsStream()
	if len(stream) > 0 {
		useStream = stream[0]
	}
	defer func() {
		if recover() != nil {
			common.SysError(fmt.Sprintf("fingerprint test panicked on channel %d", ch.Id))
			result = model.FingerprintResult{Decision: "detector_error"}
		}
		result.TestedAt = common.GetTimestamp()
		result.Model = name
		if err := ch.FinishFingerprint(scheduled, result); err != nil {
			common.SysError(fmt.Sprintf("saving fingerprint for channel %d failed: %v", ch.Id, err))
		}
		if scheduled && result.Decision == "not_model" {
			message := fmt.Sprintf("渠道指纹不符：渠道 #%d %s，模型 %s 的定时检测结果为不符合模型回复特征。", ch.Id, ch.Name, result.Model)
			setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventFingerprintMismatch, message, "fingerprint mismatch notify")
		}
	}()
	if !supportsFingerprintModel(ch, name) {
		result.Decision = "invalid_model"
		return
	}
	// Keep all three samples on the same key without mutating cached channels.
	selected := *ch
	if ch.ChannelInfo.IsMultiKey {
		key, _, err := ch.GetNextEnabledKey()
		if err != nil {
			return
		}
		selected.Key = key
		selected.ChannelInfo = model.ChannelInfo{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), model.FingerprintTimeout)
	defer cancel()
	result = service.DetectChannelFingerprint(ctx, func(ctx context.Context, prompt string) (string, error) {
		return fingerprintSample(ctx, &selected, name, prompt, useStream)
	})
}

func testDueFingerprints() {
	ids, err := model.DueFingerprintChannelIDs(common.GetTimestamp())
	if err != nil {
		common.SysError("listing due channel fingerprints failed: " + err.Error())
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
				claimed, err = ch.ClaimFingerprint(true, common.GetTimestamp())
				if claimed {
					runChannelFingerprint(ch, ch.Fingerprint.Model, true, ch.Fingerprint.IsStream())
				}
			}
			if err != nil {
				common.SysError(fmt.Sprintf("scheduling fingerprint for channel %d failed: %v", id, err))
			}
		})
	}
	wg.Wait()
}

var fingerprintTaskOnce sync.Once

func StartChannelFingerprintTask() {
	if !common.IsMasterNode {
		return
	}
	fingerprintTaskOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				testDueFingerprints()
				<-ticker.C
			}
		}()
	})
}
