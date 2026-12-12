package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type UpstreamWindowStat struct {
	model.UpstreamWindowTotals
	ProviderName   string               `json:"provider_name,omitempty"`
	LocalAccountID int                  `json:"local_account_id,omitempty"`
	AccountName    string               `json:"account_name,omitempty"`
	Email          string               `json:"email,omitempty"`
	Status         string               `json:"status"`
	FetchedAt      int64                `json:"fetched_at,omitempty"`
	Snapshot       *UpstreamUsageWindow `json:"snapshot,omitempty"`
}

func GetUpstreamWindowStats(start, end int64, username string) ([]UpstreamWindowStat, error) {
	totals, err := model.GetUpstreamWindowTotals(start, end, username)
	if err != nil || len(totals) == 0 {
		return []UpstreamWindowStat{}, err
	}
	keys := make([]string, len(totals))
	for i, row := range totals {
		keys[i] = row.WindowKey
	}
	snapshots, err := model.LoadUpstreamWindowSnapshots(keys)
	if err != nil {
		return nil, err
	}
	providers, err := ListUpstreamUsage()
	if err != nil {
		return nil, err
	}
	type accountKey struct {
		baseURL   string
		accountID int64
	}
	accounts := make(map[accountKey]UpstreamUsageAccountView)
	names := make(map[string]string)
	for _, provider := range providers {
		base := model.UpstreamWindowBaseURL(provider.BaseURL)
		names[base] = provider.Name
		for _, account := range provider.Accounts {
			key := accountKey{base, account.AccountID}
			if previous, ok := accounts[key]; !ok || previous.FetchedAt < account.FetchedAt {
				accounts[key] = account
			}
		}
	}
	result := make([]UpstreamWindowStat, 0, len(totals))
	for _, row := range totals {
		account := accounts[accountKey{row.BaseURL, row.AccountID}]
		stat := UpstreamWindowStat{UpstreamWindowTotals: row, ProviderName: names[row.BaseURL],
			LocalAccountID: account.ID, AccountName: account.DisplayName(), Email: account.Email, Status: "unmatched"}
		var current *UpstreamUsageWindow
		if account.Usage != nil {
			current = account.Usage.SevenDay
		}
		if current != nil && current.WindowID == row.WindowID {
			stat.Snapshot, stat.FetchedAt, stat.Status = current, account.FetchedAt, "stale"
			if account.Available {
				stat.Status = "current"
			}
		} else if saved, ok := snapshots[row.WindowKey]; ok {
			var usage UpstreamUsageData
			if err := common.UnmarshalJsonStr(saved.UsageJSON, &usage); err != nil {
				return nil, err
			}
			stat.Snapshot, stat.FetchedAt, stat.Status = usage.SevenDay, saved.FetchedAt, "stale"
			if current != nil && current.WindowID != "" && account.Available {
				stat.Status = "historical"
			}
			if stat.LocalAccountID == 0 {
				stat.LocalAccountID = saved.LocalAccountID
			}
		}
		result = append(result, stat)
	}
	return result, nil
}
