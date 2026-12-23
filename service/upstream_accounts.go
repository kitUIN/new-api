package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

// Only decode fields used by the admin page. The response can contain tokens,
// proxy details and large model mappings that must never be stored or returned.
type upstreamAccountItem struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Credentials struct {
		Email                 string `json:"email"`
		PlanType              string `json:"plan_type"`
		SubscriptionExpiresAt string `json:"subscription_expires_at"`
	} `json:"credentials"`
	Extra struct {
		Email string `json:"email"`
	} `json:"extra"`
}

type upstreamAccountPage struct {
	Code *int `json:"code"`
	Data struct {
		Items []upstreamAccountItem `json:"items"`
		Total *int                  `json:"total"`
		Page  int                   `json:"page"`
		Pages int                   `json:"pages"`
	} `json:"data"`
}

func fetchUpstreamAccounts(ctx context.Context, p *model.UpstreamUsageProvider, canRefresh *bool) ([]model.UpstreamUsageAccount, error) {
	const path = "/api/v1/admin/accounts?page=%d&page_size=20&platform=&status=&type=&privacy_mode=&group=&search=&lite=1&include_scheduler_score=0&sort_by=name&sort_order=asc&timezone=Asia%%2FHong_Kong"
	var accounts []model.UpstreamUsageAccount
	seen := map[int64]bool{}
	total := -1
	for page := 1; ; page++ {
		var response upstreamAccountPage
		if err := upstreamUsageGet(ctx, p, fmt.Sprintf(path, page), &response, canRefresh); err != nil {
			return nil, err
		}
		data := response.Data
		if response.Code == nil || *response.Code != 0 || data.Items == nil || data.Total == nil || *data.Total < 0 {
			return nil, errors.New("invalid upstream account list")
		}
		if page == 1 {
			total = *data.Total
		}
		// A partial or changing inventory must not remove accounts and their bindings.
		if *data.Total != total || (data.Page != 0 && data.Page != page) || len(accounts)+len(data.Items) > total {
			return nil, errors.New("inconsistent upstream account pagination")
		}
		for _, item := range data.Items {
			if item.ID <= 0 || seen[item.ID] {
				return nil, errors.New("invalid or duplicate upstream account id")
			}
			seen[item.ID] = true
			email := strings.TrimSpace(item.Credentials.Email)
			if email == "" {
				email = strings.TrimSpace(item.Extra.Email)
			}
			accounts = append(accounts, model.UpstreamUsageAccount{
				AccountID: item.ID, Name: strings.TrimSpace(item.Name), Email: email, Status: strings.TrimSpace(item.Status),
				SubscriptionTier:      strings.TrimSpace(item.Credentials.PlanType),
				SubscriptionExpiresAt: strings.TrimSpace(item.Credentials.SubscriptionExpiresAt),
			})
		}
		if len(accounts) == total && (data.Pages == 0 || data.Pages == page) {
			return accounts, nil
		}
		if len(accounts) == total || len(data.Items) == 0 || (data.Pages > 0 && page >= data.Pages) {
			return nil, errors.New("incomplete upstream account list")
		}
	}
}

func SetUpstreamAccountGroups(providerID, id int, groups []string) error {
	seen := map[string]bool{}
	bindings := []string{}
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" || len(group) > 128 {
			return errors.New("invalid group name")
		}
		if !seen[group] {
			bindings = append(bindings, group)
			seen[group] = true
		}
	}
	if providerID == 0 {
		return model.SetOpenAIUsageGroups(id, bindings)
	}
	return model.SetUpstreamAccountGroups(providerID, id, bindings)
}
