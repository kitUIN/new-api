package model

import (
	"slices"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
)

// LogUpstreamAccount is an admin-only projection. The raw base URL and window
// identifiers stay private even when the log is serialized for an admin.
type LogUpstreamAccount struct {
	ID        int    `json:"id,omitempty"`
	AccountID int64  `json:"account_id"`
	Name      string `json:"name,omitempty"`
}

func (log *Log) setUpstreamAccount(info *relaycommon.RelayInfo) {
	log.UpstreamWindow = nil
	if info == nil || info.ChannelMeta == nil || (log.ChannelId != 0 && log.ChannelId != info.ChannelId) {
		return
	}
	windows := info.UpstreamWindows()
	if info.OpenAIAccountID > 0 {
		if windows.AccountID != int64(info.OpenAIAccountID) {
			windows = localOpenAIWindows(info.OpenAIAccountID)
		}
		log.UpstreamWindow = LocalOpenAIWindow(info.OpenAIAccountID, windows.SevenDay)
		log.UpstreamWindow.FiveHourKey = LocalOpenAIFiveHourKey(info.OpenAIAccountID, windows.FiveHour)
		if log.Type == LogTypeConsume {
			cost, surcharge := log.openAIWindowCosts()
			log.UpstreamWindow.StandardCost = &cost
			log.UpstreamWindow.ContextSurcharge = &surcharge
		}
		return
	}
	log.UpstreamWindow = NewUpstreamWindow(info.ChannelBaseUrl, windows.AccountID, windows.SevenDay)
}

// Resolve the current nickname in batches on the primary DB, including for
// historical logs collected before names were synced. Never join across LOG_DB.
func fillLogUpstreamAccounts(logs []*Log) error {
	type accountKey struct {
		baseURL string
		id      int64
	}
	ids := types.NewSet[int64]()
	var localIDs []int64
	accounts := make(map[accountKey]*LogUpstreamAccount)
	for _, log := range logs {
		ref := log.UpstreamWindow
		if ref == nil || ref.AccountID <= 0 {
			continue
		}
		key := accountKey{ref.BaseURL, ref.AccountID}
		if accounts[key] == nil {
			if ref.BaseURL == LocalOpenAIProvider {
				localIDs = append(localIDs, ref.AccountID)
			} else {
				ids.Add(ref.AccountID)
			}
			accounts[key] = &LogUpstreamAccount{AccountID: ref.AccountID}
		}
		log.UpstreamAccount = accounts[key]
	}
	locals, err := OpenAIWindowAccounts(localIDs)
	if err != nil {
		return err
	}
	for _, a := range locals {
		item := accounts[accountKey{LocalOpenAIProvider, a.AccountID}]
		item.Name = a.DisplayName()
		item.ID = a.ID
	}
	for batch := range slices.Chunk(ids.Items(), 500) {
		var rows []struct {
			UpstreamUsageAccount
			BaseURL string
		}
		// As in 7d analytics, prefer the freshest sync for duplicate providers.
		err := DB.Table("upstream_usage_accounts AS a").
			Select("a.id, a.account_id, a.name, p.base_url").
			Joins("JOIN upstream_usage_providers AS p ON p.id = a.provider_id").
			Where("a.account_id IN ?", batch).
			Order("a.fetched_at DESC, p.id ASC").Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			key := accountKey{UpstreamWindowBaseURL(row.BaseURL), row.AccountID}
			if account := accounts[key]; account != nil && account.ID == 0 {
				account.ID, account.Name = row.ID, row.DisplayName()
			}
		}
	}
	return nil
}
