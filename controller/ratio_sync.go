package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"

	"github.com/gin-gonic/gin"
)

const (
	defaultTimeoutSeconds      = 10
	defaultEndpoint            = "/api/ratio_config"
	maxConcurrentFetches       = 8
	maxRatioConfigBytes        = 10 << 20 // 10MB
	floatEpsilon               = 1e-9
	officialRatioPresetID      = -100
	officialRatioPresetName    = "官方价格预设"
	officialRatioPresetBaseURL = "https://basellm.github.io"
	modelsDevPresetID          = -101
	modelsDevPresetName        = "models.dev 价格预设"
	modelsDevPresetBaseURL     = "https://models.dev"
	modelsDevHost              = "models.dev"
	modelsDevPath              = "/api.json"
)

func nearlyEqual(a, b float64) bool {
	if a > b {
		return a-b < floatEpsilon
	}
	return b-a < floatEpsilon
}

type priceSheet map[string]map[string]float64

func (s priceSheet) put(field, name string, value *float64) {
	if value == nil || *value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0) || strings.TrimSpace(name) == "" {
		return
	}
	if s[field] == nil {
		s[field] = make(map[string]float64)
	}
	s[field][name] = *value
}

func (s priceSheet) add(name string, p types.TokenPrices) {
	s.put("input_price", name, &p.Input)
	s.put("output_price", name, &p.Output)
	s.put("cache_read_price", name, p.CacheRead)
	s.put("cache_write_price", name, p.CacheWrite)
	s.put("cache_write_1h_price", name, p.CacheWrite1h)
	s.put("image_price", name, p.Image)
	s.put("audio_input_price", name, p.AudioInput)
	s.put("audio_output_price", name, p.AudioOutput)
}

func catalogSheet(prices ratio_setting.TokenCatalog, fixed map[string]float64) priceSheet {
	sheet := priceSheet{}
	for name, p := range prices {
		if _, perCall := fixed[name]; !perCall {
			sheet.add(name, p)
		}
	}
	for name, price := range fixed {
		sheet.put("model_price", name, &price)
	}
	return sheet
}

type upstreamResult struct {
	Name string     `json:"name"`
	Data priceSheet `json:"data,omitempty"`
	Err  string     `json:"err,omitempty"`
}

func FetchUpstreamRatios(c *gin.Context) {
	var req dto.UpstreamRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.SysError("failed to bind upstream request: " + err.Error())
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数格式错误"})
		return
	}

	if req.Timeout <= 0 {
		req.Timeout = defaultTimeoutSeconds
	}

	var upstreams []dto.UpstreamDTO

	if len(req.Upstreams) > 0 {
		for _, u := range req.Upstreams {
			if strings.HasPrefix(u.BaseURL, "http") {
				if u.Endpoint == "" {
					u.Endpoint = defaultEndpoint
				}
				u.BaseURL = strings.TrimRight(u.BaseURL, "/")
				upstreams = append(upstreams, u)
			}
		}
	} else if len(req.ChannelIDs) > 0 {
		intIds := make([]int, 0, len(req.ChannelIDs))
		for _, id64 := range req.ChannelIDs {
			intIds = append(intIds, int(id64))
		}
		dbChannels, err := model.GetChannelsByIds(intIds)
		if err != nil {
			logger.LogError(c.Request.Context(), "failed to query channels: "+err.Error())
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "查询渠道失败"})
			return
		}
		for _, ch := range dbChannels {
			if base := ch.GetBaseURL(); strings.HasPrefix(base, "http") {
				upstreams = append(upstreams, dto.UpstreamDTO{
					ID:       ch.Id,
					Name:     ch.Name,
					BaseURL:  strings.TrimRight(base, "/"),
					Endpoint: "",
				})
			}
		}
	}

	if len(upstreams) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无有效上游渠道"})
		return
	}

	var wg sync.WaitGroup
	ch := make(chan upstreamResult, len(upstreams))

	sem := make(chan struct{}, maxConcurrentFetches)

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ExpectContinueTimeout: 1 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	if common.TLSInsecureSkipVerify {
		transport.TLSClientConfig = common.InsecureTLSConfig
	}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
		// 对 github.io 优先尝试 IPv4，失败则回退 IPv6
		if strings.HasSuffix(host, "github.io") {
			if conn, err := dialer.DialContext(ctx, "tcp4", addr); err == nil {
				return conn, nil
			}
			return dialer.DialContext(ctx, "tcp6", addr)
		}
		return dialer.DialContext(ctx, network, addr)
	}
	client := &http.Client{Transport: transport}

	for _, chn := range upstreams {
		wg.Add(1)
		go func(chItem dto.UpstreamDTO) {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			isOpenRouter := chItem.Endpoint == "openrouter"

			endpoint := chItem.Endpoint
			var fullURL string
			if isOpenRouter {
				fullURL = chItem.BaseURL + "/v1/models"
			} else if strings.HasPrefix(endpoint, "http://") || strings.HasPrefix(endpoint, "https://") {
				fullURL = endpoint
			} else {
				if endpoint == "" {
					endpoint = defaultEndpoint
				} else if !strings.HasPrefix(endpoint, "/") {
					endpoint = "/" + endpoint
				}
				fullURL = chItem.BaseURL + endpoint
			}
			isModelsDev := isModelsDevAPIEndpoint(fullURL)

			uniqueName := chItem.Name
			if chItem.ID != 0 {
				uniqueName = fmt.Sprintf("%s(%d)", chItem.Name, chItem.ID)
			}

			ctx, cancel := context.WithTimeout(c.Request.Context(), time.Duration(req.Timeout)*time.Second)
			defer cancel()

			httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
			if err != nil {
				logger.LogWarn(c.Request.Context(), "build request failed: "+err.Error())
				ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
				return
			}

			// OpenRouter requires Bearer token auth
			if isOpenRouter && chItem.ID != 0 {
				dbCh, err := model.GetChannelById(chItem.ID, true)
				if err != nil {
					ch <- upstreamResult{Name: uniqueName, Err: "failed to get channel key: " + err.Error()}
					return
				}
				key, _, apiErr := dbCh.GetNextEnabledKey()
				if apiErr != nil {
					ch <- upstreamResult{Name: uniqueName, Err: "failed to get enabled channel key: " + apiErr.Error()}
					return
				}
				if strings.TrimSpace(key) == "" {
					ch <- upstreamResult{Name: uniqueName, Err: "no API key configured for this channel"}
					return
				}
				httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(key))
			} else if isOpenRouter {
				ch <- upstreamResult{Name: uniqueName, Err: "OpenRouter requires a valid channel with API key"}
				return
			}

			// 简单重试：最多 3 次，指数退避
			var resp *http.Response
			var lastErr error
			for attempt := 0; attempt < 3; attempt++ {
				resp, lastErr = client.Do(httpReq)
				if lastErr == nil {
					break
				}
				time.Sleep(time.Duration(200*(1<<attempt)) * time.Millisecond)
			}
			if lastErr != nil {
				logger.LogWarn(c.Request.Context(), "http error on "+chItem.Name+": "+lastErr.Error())
				ch <- upstreamResult{Name: uniqueName, Err: lastErr.Error()}
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				logger.LogWarn(c.Request.Context(), "non-200 from "+chItem.Name+": "+resp.Status)
				ch <- upstreamResult{Name: uniqueName, Err: resp.Status}
				return
			}

			// Content-Type 和响应体大小校验
			if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "application/json") {
				logger.LogWarn(c.Request.Context(), "unexpected content-type from "+chItem.Name+": "+ct)
			}
			limited := io.LimitReader(resp.Body, maxRatioConfigBytes)
			bodyBytes, err := io.ReadAll(limited)
			if err != nil {
				logger.LogWarn(c.Request.Context(), "read response failed from "+chItem.Name+": "+err.Error())
				ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
				return
			}

			// type3: OpenRouter /v1/models -> convert per-token pricing to USD per million
			if isOpenRouter {
				converted, err := openRouterPrices(bytes.NewReader(bodyBytes))
				if err != nil {
					logger.LogWarn(c.Request.Context(), "OpenRouter parse failed from "+chItem.Name+": "+err.Error())
					ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
					return
				}
				ch <- upstreamResult{Name: uniqueName, Data: converted}
				return
			}

			// type4: models.dev /api.json -> convert provider model pricing to USD per million
			if isModelsDev {
				converted, err := modelsDevPrices(bytes.NewReader(bodyBytes))
				if err != nil {
					logger.LogWarn(c.Request.Context(), "models.dev parse failed from "+chItem.Name+": "+err.Error())
					ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
					return
				}
				ch <- upstreamResult{Name: uniqueName, Data: converted}
				return
			}

			// 兼容两种上游接口格式：
			//  type1: /api/ratio_config -> data 为 map[string]any，包含 token_prices 和 model_price
			//  type2: /api/pricing      -> data 为 []Pricing 列表，需要转换为与 type1 相同的 map 格式
			var body struct {
				Success bool            `json:"success"`
				Data    json.RawMessage `json:"data"`
				Message string          `json:"message"`
			}

			if err := common.DecodeJson(bytes.NewReader(bodyBytes), &body); err != nil {
				logger.LogWarn(c.Request.Context(), "json decode failed from "+chItem.Name+": "+err.Error())
				ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
				return
			}

			if !body.Success {
				ch <- upstreamResult{Name: uniqueName, Err: body.Message}
				return
			}

			converted, err := gatewayPrices(body.Data)
			if err != nil {
				ch <- upstreamResult{Name: uniqueName, Err: err.Error()}
				return
			}
			ch <- upstreamResult{Name: uniqueName, Data: converted}
		}(chn)
	}

	wg.Wait()
	close(ch)

	book := ratio_setting.CurrentPrices()
	localData := catalogSheet(book.Tokens, book.Fixed)
	var testResults []dto.TestResult
	var successfulChannels []upstreamResult

	for r := range ch {
		if r.Err != "" {
			testResults = append(testResults, dto.TestResult{
				Name:   r.Name,
				Status: "error",
				Error:  r.Err,
			})
		} else {
			testResults = append(testResults, dto.TestResult{
				Name:   r.Name,
				Status: "success",
			})
			successfulChannels = append(successfulChannels, r)
		}
	}

	differences := buildDifferences(localData, successfulChannels)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"differences":  differences,
			"test_results": testResults,
		},
	})
}

// Import both gateway endpoints. Legacy ratios are decoded only at this boundary.
func gatewayPrices(data []byte) (priceSheet, error) {
	var config struct {
		Prices  json.RawMessage    `json:"token_prices"`
		Fixed   map[string]float64 `json:"model_price"`
		Ratios  json.RawMessage    `json:"model_ratio"`
		Outputs json.RawMessage    `json:"completion_ratio"`
		Reads   json.RawMessage    `json:"cache_ratio"`
		Writes  json.RawMessage    `json:"create_cache_ratio"`
		Unit    float64            `json:"quota_per_unit"`
	}
	if err := common.Unmarshal(data, &config); err == nil {
		var catalog ratio_setting.TokenCatalog
		var err error
		if len(config.Prices) > 0 {
			catalog, err = ratio_setting.ParseTokenPrices(string(config.Prices))
		} else if len(config.Ratios) > 0 {
			options := map[string]string{"ModelRatio": string(config.Ratios)}
			for key, raw := range map[string]json.RawMessage{"CompletionRatio": config.Outputs, "CacheRatio": config.Reads, "CreateCacheRatio": config.Writes} {
				if len(raw) > 0 {
					options[key] = string(raw)
				}
			}
			catalog, err = ratio_setting.ImportLegacyPrices(options, ratio_setting.LegacyUnit(config.Unit))
		} else if config.Fixed == nil {
			return nil, fmt.Errorf("missing model prices")
		}
		if err != nil {
			return nil, err
		}
		return catalogSheet(catalog, config.Fixed), nil
	}
	var rows []struct {
		Name         string        `json:"model_name"`
		Mode         string        `json:"billing_mode"`
		Kind         int           `json:"quota_type"`
		Fixed        *float64      `json:"model_price"`
		Prices       *upstreamCost `json:"token_prices"`
		InputFactor  *float64      `json:"model_ratio"`
		OutputFactor *float64      `json:"completion_ratio"`
		ReadFactor   *float64      `json:"cache_ratio"`
		WriteFactor  *float64      `json:"create_cache_ratio"`
		Unit         float64       `json:"quota_per_unit"`
	}
	if err := common.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	sheet := priceSheet{}
	for _, row := range rows {
		if row.Mode == "tiered_expr" {
			continue
		}
		if row.Kind == 1 {
			sheet.put("model_price", row.Name, row.Fixed)
			continue
		}
		if row.Prices != nil {
			row.Prices.addTo(sheet, row.Name)
			continue
		}
		if row.InputFactor != nil && row.OutputFactor != nil {
			input := decimal.NewFromFloat(*row.InputFactor).Shift(6).Div(ratio_setting.LegacyUnit(row.Unit))
			mul := func(v *float64) *float64 {
				if v == nil {
					return nil
				}
				return common.GetPointer(input.Mul(decimal.NewFromFloat(*v)).InexactFloat64())
			}
			sheet.add(row.Name, types.TokenPrices{Input: input.InexactFloat64(), Output: *mul(row.OutputFactor), CacheRead: mul(row.ReadFactor), CacheWrite: mul(row.WriteFactor)})
		}
	}
	return sheet, nil
}

// Missing values are not free. Only report differences supplied by a source.
func buildDifferences(local priceSheet, channels []upstreamResult) map[string]map[string]dto.DifferenceItem {
	diffs := map[string]map[string]dto.DifferenceItem{}
	for _, source := range channels {
		for field, prices := range source.Data {
			for name, price := range prices {
				if _, done := diffs[name][field]; done {
					continue
				}
				current, exists := local[field][name]
				if exists && nearlyEqual(current, price) {
					continue
				}
				item := dto.DifferenceItem{Upstreams: map[string]any{}, Confidence: map[string]bool{}}
				if exists {
					item.Current = current
				}
				for _, channel := range channels {
					v, ok := channel.Data[field][name]
					switch {
					case !ok:
						item.Upstreams[channel.Name] = nil
					case exists && nearlyEqual(current, v):
						item.Upstreams[channel.Name] = "same"
					default:
						item.Upstreams[channel.Name] = v
					}
					input, hasInput := channel.Data["input_price"][name]
					item.Confidence[channel.Name] = !hasInput || input != 75 || channel.Data["output_price"][name] != 75
				}
				if diffs[name] == nil {
					diffs[name] = map[string]dto.DifferenceItem{}
				}
				diffs[name][field] = item
			}
		}
	}
	return diffs
}

func isModelsDevAPIEndpoint(rawURL string) bool {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if strings.ToLower(parsedURL.Hostname()) != modelsDevHost {
		return false
	}
	path := strings.TrimSuffix(parsedURL.Path, "/")
	if path == "" {
		path = "/"
	}
	return path == modelsDevPath
}

type upstreamCost struct {
	Input        *float64 `json:"input"`
	Output       *float64 `json:"output"`
	CacheRead    *float64 `json:"cache_read"`
	CacheWrite   *float64 `json:"cache_write"`
	CacheWrite1h *float64 `json:"cache_write_1h"`
	Image        *float64 `json:"image"`
	AudioInput   *float64 `json:"audio_input"`
	AudioOutput  *float64 `json:"audio_output"`
}

func (p upstreamCost) valid() bool {
	return p.Input != nil && *p.Input >= 0 && p.Output != nil && *p.Output >= 0
}

func (p upstreamCost) addTo(sheet priceSheet, name string) {
	if p.valid() {
		sheet.add(name, types.TokenPrices{Input: *p.Input, Output: *p.Output, CacheRead: p.CacheRead, CacheWrite: p.CacheWrite, CacheWrite1h: p.CacheWrite1h, Image: p.Image, AudioInput: p.AudioInput, AudioOutput: p.AudioOutput})
	}
}

func openRouterPrices(reader io.Reader) (priceSheet, error) {
	var response struct {
		Data []struct {
			ID      string            `json:"id"`
			Pricing map[string]string `json:"pricing"`
		} `json:"data"`
	}
	if err := common.DecodeJson(reader, &response); err != nil {
		return nil, err
	}
	sheet := priceSheet{}
	for _, m := range response.Data {
		perMillion := func(key string) *float64 {
			v, err := decimal.NewFromString(m.Pricing[key])
			if err != nil || v.IsNegative() || v.Exponent() < -100 || v.Exponent() > 100 {
				return nil
			}
			return common.GetPointer(v.Shift(6).InexactFloat64())
		}
		cost := upstreamCost{Input: perMillion("prompt"), Output: perMillion("completion"), CacheRead: perMillion("input_cache_read"), CacheWrite: perMillion("input_cache_write")}
		cost.addTo(sheet, m.ID)
	}
	return sheet, nil
}

// models.dev already quotes USD per million. Resolve duplicate names using
// the lowest positive input cost, then provider name as a stable tie-break.
func modelsDevPrices(reader io.Reader) (priceSheet, error) {
	var providers map[string]struct {
		Models map[string]struct {
			Cost upstreamCost `json:"cost"`
		} `json:"models"`
	}
	if err := common.DecodeJson(reader, &providers); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	chosen := map[string]upstreamCost{}
	for _, provider := range names {
		for name, m := range providers[provider].Models {
			p := m.Cost
			if !p.valid() {
				continue
			}
			current, exists := chosen[name]
			if !exists || (*p.Input > 0 && (*current.Input == 0 || *p.Input < *current.Input)) {
				chosen[name] = p
			}
		}
	}
	if len(chosen) == 0 {
		return nil, fmt.Errorf("no valid models.dev pricing entries found")
	}
	sheet := priceSheet{}
	for name, cost := range chosen {
		cost.addTo(sheet, name)
	}
	return sheet, nil
}

func GetSyncableChannels(c *gin.Context) {
	channels, err := model.GetAllChannels(0, 0, true, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	var syncableChannels []dto.SyncableChannel
	for _, channel := range channels {
		if channel.GetBaseURL() != "" {
			syncableChannels = append(syncableChannels, dto.SyncableChannel{
				ID:      channel.Id,
				Name:    channel.Name,
				BaseURL: channel.GetBaseURL(),
				Status:  channel.Status,
				Type:    channel.Type,
			})
		}
	}

	syncableChannels = append(syncableChannels, dto.SyncableChannel{
		ID:      officialRatioPresetID,
		Name:    officialRatioPresetName,
		BaseURL: officialRatioPresetBaseURL,
		Status:  1,
	})

	syncableChannels = append(syncableChannels, dto.SyncableChannel{
		ID:      modelsDevPresetID,
		Name:    modelsDevPresetName,
		BaseURL: modelsDevPresetBaseURL,
		Status:  1,
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    syncableChannels,
	})
}
