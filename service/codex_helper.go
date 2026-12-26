package service

import (
	"context"
	"net"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/model"
)

type helperStore struct {
	model.HelperStore
	ip       string
	revision int64
}

func (s helperStore) Current(ctx context.Context) (h.Settings, error) {
	cfg, err := s.HelperStore.Current(ctx)
	if err == nil && s.revision != cfg.Revision {
		return h.Settings{}, h.ErrChanged
	}
	return cfg, err
}

func (s helperStore) Credential(ctx context.Context, user, tokenID int, name string, now int64) (string, error) {
	token, group, err := model.HelperToken(ctx, user, tokenID, now)
	if err != nil {
		return "", err
	}
	if ips := token.GetIpLimits(); len(ips) > 0 && !common.IsIpInCIDRList(net.ParseIP(s.ip), ips) {
		return "", h.ErrDenied
	}
	if token.ModelLimitsEnabled && !token.GetModelLimitsMap()[name] {
		return "", h.ErrDenied
	}
	if err := checkHelperModel(&token, group, name); err != nil {
		return "", err
	}
	return token.Key, nil
}

func checkHelperModel(token *model.Token, group, name string) error {
	route, err := TokenRouteEntry(token, group, false)
	if err != nil {
		return h.ErrDenied
	}
	if token.ModelGroupCombinationEnabled {
		members, err := getTokenModelGroupCombinationMembers(token)
		if err == nil {
			for _, member := range modelGroupCombinationCandidates(members, name) {
				if slices.Contains(GetUserGroupModels(group, member.Group), name) {
					return nil
				}
			}
		}
	} else if slices.Contains(GetUserGroupModels(group, route), name) {
		return nil
	}
	return h.ErrDenied
}

func (s helperStore) PrepareKey(ctx context.Context, user int, cfg h.Settings) (h.GrantWriter, error) {
	group, err := model.HelperUserGroup(ctx, user)
	if err != nil {
		return nil, err
	}
	q := cfg.KeyDefaults()
	token := model.Token{
		UserId: user, Name: q.Name, Group: q.Group, Status: common.TokenStatusEnabled,
		ExpiredTime: -1, UnlimitedQuota: q.QuotaUSD == nil, CrossGroupRetry: q.Group == "auto",
	}
	if q.QuotaUSD != nil {
		token.RemainQuota = *q.QuotaUSD
	}
	if err := NormalizeTokenRuleAutoGroup(&token, group); err != nil {
		return nil, h.ErrDenied
	}
	if err := checkHelperModel(&token, group, cfg.Model); err != nil {
		return nil, err
	}
	return model.HelperKey{Token: token, UserGroup: group, Revision: cfg.Revision}, nil
}

func CodexHelper(ctx context.Context, ip string) (h.Service, error) {
	release, revision, err := model.HelperRelease(ctx)
	if err != nil {
		return h.Service{}, err
	}
	return h.Service{Store: helperStore{ip: ip, revision: revision}, Publisher: release, Keys: release.Keys, Clock: time.Now, Version: release.Version}, nil
}

func PrepareCodexHelper(ctx context.Context) {
	cfg, err := (model.HelperStore{}).Current(ctx)
	if err != nil || !cfg.Enabled {
		return
	}
	release, _, err := model.HelperRelease(ctx)
	if err == nil {
		err = release.Prepare(ctx)
	}
	if err != nil {
		common.SysError("ChatGPT helper Release preparation failed: " + err.Error())
	}
}

// Called with OptionMapRWMutex held by the status handler.
func CodexHelperPreview(raw string) any {
	var s model.HelperSettings
	if common.UnmarshalJsonStr(raw, &s) != nil || !s.Enabled || s.PublicKey == "" || s.Settings.Validate(s.Deployment.TrustedURLs()) != nil {
		return nil
	}
	return map[string]any{"url": s.URL, "model": s.Model, "grant_ttl_seconds": s.TTL, "full_access": s.FullAccess, "quick_setup": s.KeyDefaults().Enabled}
}
