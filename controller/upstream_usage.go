package controller

import (
	"strconv"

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

// All group views omit provider details and the account’s other bindings.
type groupUpstreamUsage struct {
	ID                    int                        `json:"id"`
	AccountID             int64                      `json:"account_id"`
	FetchedAt             int64                      `json:"fetched_at"`
	LastError             string                     `json:"last_error"`
	Groups                []string                   `json:"groups"`
	Usage                 *service.UpstreamUsageData `json:"usage"`
	Available             bool                       `json:"available"`
	QuotaPercent          int                        `json:"quota_percent,omitempty"`
	Name                  string                     `json:"name,omitempty"`
	Email                 string                     `json:"email,omitempty"`
	SubscriptionTier      string                     `json:"subscription_tier,omitempty"`
	SubscriptionExpiresAt string                     `json:"subscription_expires_at,omitempty"`
	Status                string                     `json:"status,omitempty"`
}

func GetGroupUpstreamUsage(c *gin.Context) {
	getGroupUpstreamUsage(c, common.RoleGuestUser)
}

func GetUserGroupUpstreamUsage(c *gin.Context) {
	getGroupUpstreamUsage(c, common.RoleCommonUser)
}

func GetAdminGroupUpstreamUsage(c *gin.Context) {
	getGroupUpstreamUsage(c, common.RoleAdminUser)
}

func getGroupUpstreamUsage(c *gin.Context, viewRole int) {
	if viewRole >= common.RoleCommonUser {
		c.Header("Cache-Control", "private, no-store")
	}
	providers, err := service.ListGroupUpstreamUsage(c.Request.Context(), viewRole)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	groups := map[string][]groupUpstreamUsage{}
	for _, provider := range providers {
		for _, account := range provider.Accounts {
			// Keep cycle identity and start times out of the group usage projection.
			if account.Usage != nil {
				for _, window := range []*service.UpstreamUsageWindow{account.Usage.FiveHour, account.Usage.SevenDay} {
					if window != nil {
						window.WindowID, window.StartedAt = "", ""
					}
				}
			}
			view := groupUpstreamUsage{
				ID: account.ID, AccountID: account.AccountID, FetchedAt: account.FetchedAt,
				LastError: account.LastError, Groups: []string{}, Usage: account.Usage, Available: account.Available,
			}
			if account.QuotaPercent > 0 && account.QuotaPercent < 100 {
				view.QuotaPercent = account.QuotaPercent
			}
			if viewRole >= common.RoleCommonUser {
				view.Name = account.DisplayName()
				view.SubscriptionTier = account.SubscriptionTier
			}
			if viewRole >= common.RoleAdminUser {
				view.Email = model.MaskedUpstreamEmail(account.Email)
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
	// Preserve the array response for clients predating server pagination.
	var page *common.PageInfo
	if c.Query("p") != "" || c.Query("page_size") != "" {
		page = common.GetPageQuery(c)
	}
	rows, err := service.QueryUpstreamWindowStats(c.Request.Context(), start, end, c.Query("username"), c.Query("keyword"), page)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if page != nil {
		page.SetItems(rows)
		common.ApiSuccess(c, page)
		return
	}
	common.ApiSuccess(c, rows)
}
