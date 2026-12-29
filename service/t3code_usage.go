package service

import (
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// T3 Code HTTP quota source v1 uses percentages in [0,100], not fractions.
type T3CodeWindow struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    string  `json:"resetsAt,omitempty"`
}

type T3CodeAccount struct {
	ID                 string         `json:"id"`
	Label              string         `json:"label"`
	ProviderInstanceID string         `json:"providerInstanceId,omitempty"`
	Windows            []T3CodeWindow `json:"windows"`
}

// Read only the snapshots already shared with regular users. The stats
// enrichment used by the dashboard would scan logs on every T3 Code poll.
func T3CodeUpstreamAccounts(userGroup, group, instanceID string) ([]T3CodeAccount, error) {
	providers, err := ListBoundUpstreamUsage(common.RoleCommonUser)
	if err != nil {
		return nil, err
	}
	allowed := GetUserUsableGroups(userGroup)
	var accounts []T3CodeAccount
	now := time.Now()
	for _, provider := range providers {
		for _, account := range provider.Accounts {
			if !account.Available || account.Usage == nil {
				continue
			}
			var groups []string
			for _, g := range account.Groups {
				if _, ok := allowed[g]; ok && g != "" && (group == "" || group == g) {
					groups = append(groups, g)
				}
			}
			if len(groups) == 0 {
				continue
			}
			// BoundOpenAIUsage uses negative local IDs. Remote account IDs
			// are only unique within an upstream, so use the local row ID.
			id := "upstream-" + strconv.Itoa(account.ID)
			if account.ID < 0 {
				id = "openai-" + strconv.Itoa(-account.ID)
			}
			name := strings.TrimSpace(account.DisplayName())
			if name == "" {
				name = id
			}
			row := T3CodeAccount{
				ID: id, Label: strings.Join(groups, ", ") + " · " + name,
				ProviderInstanceID: instanceID,
			}
			row.addWindow("5h", "session", account.Usage.FiveHour, account.FetchedAt, now)
			row.addWindow("7d", "weekly", account.Usage.SevenDay, account.FetchedAt, now)
			if len(row.Windows) > 0 {
				accounts = append(accounts, row)
			}
		}
	}
	return accounts, nil
}

func (a *T3CodeAccount) addWindow(id, kind string, window *UpstreamUsageWindow, fetchedAt int64, now time.Time) {
	if !validUpstreamUsageWindow(window) || window.UtilizationUnknown {
		return
	}
	reset, err := time.Parse(time.RFC3339, window.ResetsAt)
	if err != nil && window.RemainingSeconds > 0 && fetchedAt > 0 {
		reset = time.Unix(fetchedAt+window.RemainingSeconds, 0)
	}
	w := T3CodeWindow{ID: id, Kind: kind, Label: id, UsedPercent: *window.Utilization}
	if !reset.IsZero() {
		if !reset.After(now) || reset.Year() > 9999 {
			return
		}
		w.ResetsAt = reset.UTC().Format(time.RFC3339)
	}
	a.Windows = append(a.Windows, w)
}
