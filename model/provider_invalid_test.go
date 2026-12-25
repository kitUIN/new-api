package model

import (
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestProviderInvalidSettingsReadIsPure(t *testing.T) {
	const raw = `{"balance_query":`
	p := ChannelProvider{Name: "corrupt", BaseURL: "https://invalid.local", Settings: raw}
	require.NoError(t, DB.Create(&p).Error)
	t.Cleanup(func() { DB.Delete(&p) })
	_ = p.GetOtherSettings()
	require.Equal(t, raw, p.Settings)
	require.NoError(t, DB.First(&p, p.Id).Error)
	require.Equal(t, raw, p.Settings)
}

func TestProviderInterleavedQueriesAndAdmin(t *testing.T) {
	for _, first := range []ProviderQueryField{ProviderBalance, ProviderGroups} {
		p := ChannelProvider{Name: "test", BaseURL: "https://" + GenerateTaskID() + ".local"}
		conf := dto.ChannelProviderSettings{QueryProxy: "one", BalanceQuery: dto.BalanceQuery{Enabled: true}, GroupQuery: dto.GroupQuery{Enabled: true}}
		p.SetOtherSettings(conf)
		require.NoError(t, DB.Create(&p).Error)
		t.Cleanup(func() { DB.Delete(&p) })
		a, b, admin := p, p, p
		balance, groups := conf, conf
		balance.BalanceQuery.LastResult = &dto.BalanceQueryResult{IsValid: true, Remaining: 12}
		groups.GroupQuery.LastResult = map[string]dto.GroupQueryItem{"a": {Ratio: 3}}
		saveBalance := func() { require.NoError(t, SaveProviderQuery(t.Context(), &a, ProviderBalance, balance)) }
		saveGroups := func() { require.NoError(t, SaveProviderQuery(t.Context(), &b, ProviderGroups, groups)) }
		if first == ProviderBalance {
			saveBalance()
			saveGroups()
		} else {
			saveGroups()
			saveBalance()
		}
		stale, err := GetChannelProviderByID(p.Id)
		require.NoError(t, err)
		conf.QueryProxy = "two"
		conf.GroupQuery.Enabled = false
		conf.BalanceQuery.AccessToken = "new"
		admin.SetOtherSettings(conf)
		require.NoError(t, UpdateChannelProvider(&admin))
		require.ErrorIs(t, SaveProviderQuery(t.Context(), stale, ProviderBalance, balance), ErrProviderChanged)
		latest, err := GetChannelProviderByID(p.Id)
		require.NoError(t, err)
		got, err := latest.QuerySettings()
		require.NoError(t, err)
		require.Equal(t, "two", got.QueryProxy)
		require.Equal(t, "new", got.BalanceQuery.AccessToken)
		require.False(t, got.GroupQuery.Enabled)
		require.Equal(t, groups.GroupQuery.LastResult, got.GroupQuery.LastResult)
		require.Equal(t, balance.BalanceQuery.LastResult, got.BalanceQuery.LastResult)
		require.EqualValues(t, 3, latest.SettingsRevision)
	}
}
