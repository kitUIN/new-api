package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/internal/upstream"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// One adapter per query. Never share mutable credential candidates or the
// selected proxy/channel between a balance query and a group query.
type providerAdapter struct {
	p           *model.ChannelProvider
	source      *model.Channel
	groupConfig dto.GroupQuery
}

func providerQueries(p *model.ChannelProvider, source *model.Channel) *upstream.Queries {
	a := &providerAdapter{p: p, source: source}
	return upstream.New(a, a, time.Now, a)
}
func (a *providerAdapter) Load() (upstream.Settings, error) { return a.p.QuerySettings() }
func (a *providerAdapter) SaveBalance(ctx context.Context, s upstream.Settings) error {
	return model.SaveProviderQuery(ctx, a.p, model.ProviderBalance, s)
}
func (a *providerAdapter) SaveGroups(ctx context.Context, s upstream.Settings) error {
	return model.SaveProviderQuery(ctx, a.p, model.ProviderGroups, s)
}

func (a *providerAdapter) selectSource(id int) error {
	if a.source != nil {
		return nil
	}
	ch, err := model.ProviderQuerySourceChannel(a.p, id)
	a.source = ch
	return err
}

func (a *providerAdapter) query(ctx context.Context, s *upstream.Settings, req dto.BalanceQueryRequestConfig, template, refresh string, replace func(string, sub2APIAuthTokens) string) ([]byte, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	send := func(tokens sub2APIAuthTokens) ([]byte, error) {
		url := replace(req.URL, tokens)
		if strings.TrimSpace(url) == "" {
			return nil, errors.New("查询请求地址不能为空")
		}
		headers := http.Header{}
		for k, v := range req.Headers {
			if strings.TrimSpace(k) != "" {
				headers.Set(k, replace(v, tokens))
			}
		}
		return queryHTTP(ctx, method, url, replace(req.Body, tokens), a.source, headers, s.QueryProxy)
	}
	body, err := send(sub2APIAuthTokens{})
	if err != nil && ctx.Err() == nil {
		candidate := *a.p
		body, *s, err = recoverSub2APIProviderQueryWithProxy(a.source, &candidate, *s, template, refresh, s.QueryProxy, err, send)
	}
	return body, err
}

func (a *providerAdapter) Balance(ctx context.Context, s *upstream.Settings) (dto.BalanceQueryResult, error) {
	if err := a.selectSource(s.BalanceQuery.SourceChannelID); err != nil {
		return dto.BalanceQueryResult{}, err
	}
	c := buildBalanceQueryConfig(a.source, s.BalanceQuery)
	body, err := a.query(ctx, s, c.Request, c.Template, c.RefreshToken, func(raw string, t sub2APIAuthTokens) string {
		if t.AccessToken != "" {
			c.AccessToken, c.RefreshToken = t.AccessToken, t.RefreshToken
		}
		return replaceBalanceQueryVars(raw, a.source, c)
	})
	if err != nil {
		return dto.BalanceQueryResult{}, err
	}
	return extractBalanceQueryResult(body, c.Extractor), nil
}

func (a *providerAdapter) Groups(ctx context.Context, s *upstream.Settings) (upstream.Groups, error) {
	if err := a.selectSource(s.GroupQuery.SourceChannelID); err != nil {
		return nil, err
	}
	c := buildGroupQueryConfig(a.source, s.GroupQuery)
	body, err := a.query(ctx, s, c.Request, c.Template, c.RefreshToken, func(raw string, t sub2APIAuthTokens) string {
		if t.AccessToken != "" {
			c.AccessToken, c.RefreshToken = t.AccessToken, t.RefreshToken
		}
		return replaceGroupQueryVars(raw, a.source, c)
	})
	if err != nil {
		return nil, err
	}
	a.groupConfig = c
	return extractGroupQueryResult(body, c.Extractor)
}
func (a *providerAdapter) GroupsSaved(s upstream.Settings) {
	syncUpstreamGroupRatioBindings(ratio_setting.UpstreamGroupRatioBindingSourceProvider, a.p.Id, s.GroupQuery.LastResult)
	if normalizeBalanceQueryTemplate(a.groupConfig.Template) == balanceQueryTemplateSub2API {
		if err := executeChannelAPIKeyGroupDetectionWithProxy(a.source, a.groupConfig, s.QueryProxy); err != nil {
			common.SysLog(fmt.Sprintf("provider %d channel %d apikey group detection failed: %v", a.p.Id, a.source.Id, err))
		}
	}
}
func (a *providerAdapter) GroupsChanged(previous, current upstream.Groups) {
	sendProviderGroupQueryChangedNotify(a.p, previous, current)
}
func (a *providerAdapter) BalanceChanged(oldResult, newResult *dto.BalanceQueryResult) {
	if isProviderBalanceLowChanged(oldResult, newResult) {
		sendProviderLowBalanceChangedNotify(providerBalanceLowBalanceChange{
			ProviderID: a.p.Id, Name: a.p.Name, OldBalance: oldResult.Remaining, NewBalance: newResult.Remaining,
			PlanName: balanceQueryDisplayPlanName(newResult), Unit: balanceQueryDisplayUnit(newResult),
		})
	}
}
