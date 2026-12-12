package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetUpstreamUsage(c *gin.Context) {
	data, err := service.ListUpstreamUsage()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// Both group views omit provider details and the account’s other bindings.
type groupUpstreamUsage struct {
	ID                    int                        `json:"id"`
	AccountID             int64                      `json:"account_id"`
	FetchedAt             int64                      `json:"fetched_at"`
	LastError             string                     `json:"last_error"`
	Groups                []string                   `json:"groups"`
	Usage                 *service.UpstreamUsageData `json:"usage"`
	Available             bool                       `json:"available"`
	Email                 string                     `json:"email,omitempty"`
	SubscriptionTier      string                     `json:"subscription_tier,omitempty"`
	SubscriptionExpiresAt string                     `json:"subscription_expires_at,omitempty"`
	Status                string                     `json:"status,omitempty"`
}

// Keep a short prefix so accounts at the same domain remain distinguishable.
func groupUsageEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return ""
	}
	prefix := []rune(local)
	if len(prefix) <= 2 {
		return string(prefix[:1]) + "***@" + domain
	}
	return string(prefix[:2]) + "***@" + domain
}

func GetGroupUpstreamUsage(c *gin.Context) {
	getGroupUpstreamUsage(c, false)
}

func GetAdminGroupUpstreamUsage(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	getGroupUpstreamUsage(c, true)
}

func getGroupUpstreamUsage(c *gin.Context, includeAccountDetails bool) {
	providers, err := service.ListBoundUpstreamUsage(includeAccountDetails)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	groups := map[string][]groupUpstreamUsage{}
	for _, provider := range providers {
		for _, account := range provider.Accounts {
			// Only the admin inventory and window analytics need the opaque IDs.
			if account.Usage != nil {
				for _, window := range []*service.UpstreamUsageWindow{account.Usage.FiveHour, account.Usage.SevenDay} {
					if window != nil {
						window.WindowID = ""
					}
				}
			}
			view := groupUpstreamUsage{
				ID: account.ID, AccountID: account.AccountID, FetchedAt: account.FetchedAt,
				LastError: account.LastError, Groups: []string{}, Usage: account.Usage, Available: account.Available,
			}
			if includeAccountDetails {
				view.Email = groupUsageEmail(account.Email)
				view.SubscriptionTier = account.SubscriptionTier
				view.SubscriptionExpiresAt = account.SubscriptionExpiresAt
				view.Status = account.Status
			}
			for _, group := range account.Groups {
				groups[group] = append(groups[group], view)
			}
		}
	}
	common.ApiSuccess(c, groups)
}

func SaveUpstreamUsage(c *gin.Context) {
	id := 0
	if c.Param("id") != "" {
		value, err := strconv.Atoi(c.Param("id"))
		if err != nil || value <= 0 {
			common.ApiErrorMsg(c, "invalid upstream id")
			return
		}
		id = value
	}
	var input model.UpstreamUsageProviderInput
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		common.ApiErrorMsg(c, "invalid request")
		return
	}
	savedID, err := service.SaveUpstreamUsage(id, input)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"id": savedID})
}

func SetUpstreamAccountGroups(c *gin.Context) {
	providerID, err := strconv.Atoi(c.Param("id"))
	if err != nil || providerID <= 0 {
		common.ApiErrorMsg(c, "invalid upstream id")
		return
	}
	id, err := strconv.Atoi(c.Param("accountId"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid local account id")
		return
	}
	var input struct {
		Groups []string `json:"groups"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil || input.Groups == nil {
		common.ApiErrorMsg(c, "invalid groups")
		return
	}
	if err := service.SetUpstreamAccountGroups(providerID, id, input.Groups); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func DeleteUpstreamUsage(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid upstream id")
		return
	}
	if err := service.DeleteUpstreamUsage(id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func RefreshUpstreamUsage(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid upstream id")
		return
	}
	if err := service.PollUpstreamUsage(c.Request.Context(), id, false); err != nil {
		common.ApiError(c, err)
		return
	}
	GetUpstreamUsage(c)
}

func GetUpstreamWindowStats(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	start, startErr := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if startErr != nil || endErr != nil || start < 0 || end < start {
		common.ApiErrorMsg(c, "invalid time range")
		return
	}
	rows, err := service.GetUpstreamWindowStats(start, end, c.Query("username"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for i := range rows {
		rows[i].Email = groupUsageEmail(rows[i].Email)
	}
	common.ApiSuccess(c, rows)
}
