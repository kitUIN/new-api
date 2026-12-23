package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// Only expiration times leave the service. An omitted balance means unknown.
type OpenAIResetCards struct {
	Available int     `json:"available_count"`
	Expires   []int64 `json:"expires_at"`
	Targeted  bool    `json:"targeted"`
	firstID   string
}

type OpenAIQuota struct {
	Cards   *OpenAIResetCards `json:"rate_limit_reset_credits,omitempty"`
	Balance *string           `json:"balance,omitempty"`
}

func resetCount(data gjson.Result) (int, bool) {
	for _, key := range []string{"available_count", "availableCount"} {
		if n, err := strconv.Atoi(strings.TrimSpace(data.Get(key).String())); err == nil && n >= 0 {
			return n, true
		}
	}
	return 0, false
}

func parseResetCards(data gjson.Result, now int64) *OpenAIResetCards {
	count, known := resetCount(data)
	list := data
	if !list.IsArray() {
		for _, key := range []string{"credits", "rate_limit_reset_credits", "items", "data"} {
			if v := data.Get(key); v.IsArray() {
				list = v
				break
			}
		}
	}
	if !list.IsArray() && !known {
		return nil
	}
	cards := &OpenAIResetCards{Expires: []int64{}}
	var candidates, expired int
	var earliest int64
	complete := list.IsArray()
	if list.IsArray() {
		for _, item := range list.Array() {
			if !item.IsObject() {
				continue
			}
			field := func(keys ...string) string {
				for _, key := range keys {
					if v := strings.TrimSpace(item.Get(key).Str); v != "" {
						return v
					}
				}
				return ""
			}
			if kind := field("reset_type", "resetType"); kind != "" && !strings.EqualFold(kind, "codex_rate_limits") {
				continue
			}
			if status := field("status"); status != "" && !strings.EqualFold(status, "available") {
				continue
			}
			expiry, err := time.Parse(time.RFC3339, field("expires_at", "expiresAt"))
			if err == nil && expiry.Unix() <= now {
				expired++
				continue
			}
			candidates++
			id := field("id", "credit_id", "creditId")
			if id == "" || err != nil {
				complete = false
			}
			if err != nil {
				continue
			}
			cards.Expires = append(cards.Expires, expiry.Unix())
			if earliest == 0 || expiry.Unix() < earliest {
				earliest, cards.firstID = expiry.Unix(), id
			}
		}
	}
	slices.Sort(cards.Expires)
	if !known || count == candidates+expired {
		count = candidates
	}
	cards.Available = count
	cards.Targeted = complete && count > 0 && candidates == count && cards.firstID != ""
	if !cards.Targeted {
		cards.firstID = ""
	}
	if count == 0 {
		cards.Expires = []int64{}
	}
	return cards
}

// All calls use the managed account's current OAuth token and selected proxy.
// The consume request is deliberately never retried on an ambiguous outcome.
func resetCardRequest(ctx context.Context, a *model.OpenAIAccount, key *openAICredential, consume bool, cardID string) ([]byte, error) {
	client, err := getCodexOAuthHTTPClient(key.Proxy)
	if err != nil {
		return nil, errors.New("无法初始化代理")
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	endpoint := constant.ChannelBaseURLs[constant.ChannelTypeCodex] + "/backend-api/wham/rate-limit-reset-credits"
	method := http.MethodGet
	var body io.Reader
	if consume {
		method = http.MethodPost
		endpoint += "/consume"
		input := map[string]string{"redeem_request_id": uuid.NewString()}
		if cardID != "" {
			input["credit_id"] = cardID
		}
		raw, err := common.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key.AccessToken)
	req.Header.Set("chatgpt-account-id", a.AccountID)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("originator", "codex_cli_rs")
	if consume {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, errors.New("重置卡请求失败")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || !gjson.ValidBytes(raw) {
		return nil, errors.New("无法解析重置卡响应")
	}
	return raw, nil
}

// The optional details endpoint can fail independently of the usage query.
func OpenAIAccountQuota(ctx context.Context, id int, usage []byte) OpenAIQuota {
	var quota OpenAIQuota
	data := gjson.ParseBytes(usage)
	if balance := data.Get("credits.balance"); balance.Type == gjson.String || balance.Type == gjson.Number {
		quota.Balance = common.GetPointer(balance.String())
	}
	a, key, err := currentOpenAIAccount(ctx, id)
	if err == nil {
		details, detailErr := resetCardRequest(ctx, a, key, false, "")
		if detailErr == nil {
			quota.Cards = parseResetCards(gjson.ParseBytes(details), time.Now().Unix())
		}
	}
	if quota.Cards == nil {
		if n, ok := resetCount(data.Get("rate_limit_reset_credits")); ok {
			quota.Cards = &OpenAIResetCards{Available: n, Expires: []int64{}}
		}
	}
	if cards := quota.Cards; err == nil && cards != nil && cards.Available == len(cards.Expires) {
		if model.SaveOpenAICardSnapshot(id, a.Reset.Version, model.OpenAICardSnapshot{
			Expires: cards.Expires, Balance: quota.Balance, FetchedAt: time.Now().Unix(),
		}) != nil {
			common.SysError("保存 OpenAI 重置卡快照失败")
		}
	}
	return quota
}
