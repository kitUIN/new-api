package model

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Credentials are write-only in the admin API.
type UpstreamUsageProvider struct {
	ID              int                    `json:"id"`
	Name            string                 `json:"name" gorm:"size:128"`
	BaseURL         string                 `json:"base_url" gorm:"type:text"`
	AccessToken     string                 `json:"-" gorm:"type:text"`
	RefreshToken    string                 `json:"-" gorm:"type:text"`
	IntervalMinutes int                    `json:"interval_minutes"`
	LastPolledAt    int64                  `json:"last_polled_at"`
	LastSyncError   string                 `json:"last_sync_error" gorm:"type:text"`
	Accounts        []UpstreamUsageAccount `json:"accounts" gorm:"foreignKey:ProviderID"`
}

type UpstreamUsageAccount struct {
	ID                    int    `json:"id"` // Stable local key; AccountID is only unique within a provider.
	ProviderID            int    `json:"-" gorm:"uniqueIndex:idx_upstream_usage_account"`
	AccountID             int64  `json:"account_id" gorm:"uniqueIndex:idx_upstream_usage_account;index"`
	Name                  string `json:"name" gorm:"type:text"`
	Email                 string `json:"email" gorm:"type:text"`
	SubscriptionTier      string `json:"subscription_tier" gorm:"type:text"`
	SubscriptionExpiresAt string `json:"subscription_expires_at" gorm:"type:text"`
	Status                string `json:"status" gorm:"type:text"`
	GroupsJSON            string `json:"-" gorm:"type:text"`
	UsageJSON             string `json:"-" gorm:"type:text"`
	FetchedAt             int64  `json:"fetched_at"`
	LastError             string `json:"last_error" gorm:"type:text"`
	QuotaPercent          int    `json:"-" gorm:"-"` // From the local OAuth account, never part of the usage snapshot.
}

// Local OAuth and remote accounts store the same usage snapshot.
type UpstreamUsageStats struct {
	Requests               *int64   `json:"requests,omitempty"`
	Tokens                 int64    `json:"tokens"`
	Cost                   float64  `json:"cost"`
	StandardCost           float64  `json:"standard_cost"`
	CostWithoutLongContext *float64 `json:"cost_without_long_context,omitempty"`
}

type UpstreamUsageWindow struct {
	WindowID           string              `json:"window_id,omitempty"`
	UtilizationUnknown bool                `json:"utilization_unknown,omitempty"`
	Utilization        *float64            `json:"utilization"`
	StartedAt          string              `json:"started_at,omitempty"`
	ResetsAt           string              `json:"resets_at"`
	RemainingSeconds   int64               `json:"remaining_seconds"`
	WindowStats        *UpstreamUsageStats `json:"window_stats"`
}

type UpstreamUsageData struct {
	UpdatedAt string               `json:"updated_at"`
	FiveHour  *UpstreamUsageWindow `json:"five_hour"`
	SevenDay  *UpstreamUsageWindow `json:"seven_day"`
}

// Keep a short prefix so accounts at the same domain remain distinguishable.
func MaskedUpstreamEmail(email string) string {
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

// Some upstreams use the login email as the account name. Only the admin
// inventory may expose that address unmasked.
func (a UpstreamUsageAccount) DisplayName() string {
	if strings.Contains(a.Name, "@") {
		return MaskedUpstreamEmail(a.Name)
	}
	return a.Name
}

type UpstreamUsageProviderInput struct {
	Name            string `json:"name"`
	BaseURL         string `json:"base_url"`
	AccessToken     string `json:"access_token"`
	RefreshToken    string `json:"refresh_token"`
	IntervalMinutes int    `json:"interval_minutes"`
}

func (input *UpstreamUsageProviderInput) Validate() error {
	input.Name = strings.TrimSpace(input.Name)
	if len([]rune(input.Name)) > 128 {
		return errors.New("upstream name is too long")
	}
	input.BaseURL = strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	u, err := url.Parse(input.BaseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("base_url must be an HTTP(S) URL without credentials, query or fragment")
	}
	if input.IntervalMinutes < 1 || input.IntervalMinutes > 1440 {
		return errors.New("interval_minutes must be between 1 and 1440")
	}
	input.AccessToken = strings.TrimSpace(input.AccessToken)
	input.RefreshToken = strings.TrimSpace(input.RefreshToken)
	if strings.ContainsAny(input.AccessToken+input.RefreshToken, "\r\n") {
		return errors.New("invalid token")
	}
	return nil
}

func ListUpstreamUsageProviders() ([]UpstreamUsageProvider, error) {
	providers := []UpstreamUsageProvider{}
	err := DB.Omit("access_token", "refresh_token").Preload("Accounts", func(db *gorm.DB) *gorm.DB { return db.Order("account_id") }).Order("id").Find(&providers).Error
	return providers, err
}

func ListBoundUpstreamUsageProviders(viewRole int) ([]UpstreamUsageProvider, error) {
	columns := []string{"id", "provider_id", "account_id", "groups_json", "usage_json", "fetched_at", "last_error"}
	if viewRole >= common.RoleCommonUser {
		columns = append(columns, "name", "subscription_tier")
	}
	if viewRole >= common.RoleAdminUser {
		columns = append(columns, "email", "subscription_expires_at", "status")
	}
	var providers []UpstreamUsageProvider
	err := DB.Select("id", "interval_minutes", "last_sync_error").Preload("Accounts", func(db *gorm.DB) *gorm.DB {
		return db.Select(columns).
			Where("groups_json <> ? AND groups_json <> ?", "[]", "").Order("account_id")
	}).Order("id").Find(&providers).Error
	return providers, err
}

func ListUpstreamUsageSchedules() ([]UpstreamUsageProvider, error) {
	var providers []UpstreamUsageProvider
	err := DB.Select("id", "interval_minutes", "last_polled_at").Order("last_polled_at, id").Find(&providers).Error
	return providers, err
}

func GetUpstreamUsageProvider(id int) (*UpstreamUsageProvider, error) {
	var provider UpstreamUsageProvider
	err := DB.First(&provider, id).Error
	return &provider, err
}

func SaveUpstreamUsageProvider(id int, input UpstreamUsageProviderInput) (int, error) {
	if err := input.Validate(); err != nil {
		return 0, err
	}
	var provider UpstreamUsageProvider
	err := DB.Transaction(func(tx *gorm.DB) error {
		if id > 0 {
			if err := tx.First(&provider, id).Error; err != nil {
				return err
			}
		}
		baseChanged := provider.BaseURL != input.BaseURL
		if baseChanged && (input.AccessToken == "" || input.RefreshToken == "") {
			return errors.New("access_token and refresh_token are required for a new base_url")
		}
		if id > 0 && baseChanged {
			if err := tx.Where("provider_id = ?", id).Delete(&UpstreamWindowSnapshot{}).Error; err != nil {
				return err
			}
			// Remote IDs and their bindings must not carry over to another server.
			if err := tx.Where("provider_id = ?", id).Delete(&UpstreamUsageAccount{}).Error; err != nil {
				return err
			}
		}
		provider.Name = input.Name
		provider.BaseURL = input.BaseURL
		provider.IntervalMinutes = input.IntervalMinutes
		provider.LastPolledAt = 0
		provider.LastSyncError = ""
		if input.AccessToken != "" {
			provider.AccessToken = input.AccessToken
		}
		if input.RefreshToken != "" {
			provider.RefreshToken = input.RefreshToken
		}
		return tx.Omit("Accounts").Save(&provider).Error
	})
	return provider.ID, err
}

// Reconcile only a complete remote inventory. Never overwrite local bindings or
// the last successful usage snapshot when updating upstream-owned fields.
func SyncUpstreamUsageAccounts(providerID int, accounts []UpstreamUsageAccount) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var previous []UpstreamUsageAccount
		if err := tx.Where("provider_id = ?", providerID).Omit("groups_json", "usage_json", "fetched_at", "last_error").Find(&previous).Error; err != nil {
			return err
		}
		existing := make(map[int64]UpstreamUsageAccount, len(previous))
		for _, a := range previous {
			existing[a.AccountID] = a
		}
		for i := range accounts {
			a := &accounts[i]
			a.ProviderID = providerID
			old, found := existing[a.AccountID]
			if !found {
				a.GroupsJSON = "[]"
				if err := tx.Create(a).Error; err != nil {
					return err
				}
				continue
			}
			delete(existing, a.AccountID)
			a.ID = old.ID
			if old.Name != a.Name || old.Email != a.Email || old.SubscriptionTier != a.SubscriptionTier || old.SubscriptionExpiresAt != a.SubscriptionExpiresAt || old.Status != a.Status {
				if err := tx.Model(a).Select("name", "email", "subscription_tier", "subscription_expires_at", "status").Updates(a).Error; err != nil {
					return err
				}
			}
		}
		removed := make([]int, 0, len(existing))
		for _, a := range existing {
			removed = append(removed, a.ID)
		}
		for ids := range slices.Chunk(removed, 500) {
			if err := tx.Where("provider_id = ? AND id IN ?", providerID, ids).Delete(&UpstreamUsageAccount{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func SetUpstreamAccountGroups(providerID, id int, groups []string) error {
	var account UpstreamUsageAccount
	if err := DB.Select("id").Where("provider_id = ?", providerID).First(&account, id).Error; err != nil {
		return err
	}
	encoded, err := common.Marshal(groups)
	if err != nil {
		return err
	}
	return DB.Model(&account).Update("groups_json", string(encoded)).Error
}

func DeleteUpstreamUsageProvider(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("provider_id = ?", id).Delete(&UpstreamWindowSnapshot{}).Error; err != nil {
			return err
		}
		if err := tx.Where("provider_id = ?", id).Delete(&UpstreamUsageAccount{}).Error; err != nil {
			return err
		}
		return tx.Delete(&UpstreamUsageProvider{}, id).Error
	})
}

func UpdateUpstreamUsageTokens(id int, access, refresh string) error {
	return DB.Model(&UpstreamUsageProvider{}).Where("id = ?", id).Updates(map[string]interface{}{"access_token": access, "refresh_token": refresh}).Error
}

func MarkUpstreamUsagePolled(id int, timestamp int64, message string) error {
	return DB.Model(&UpstreamUsageProvider{}).Where("id = ?", id).Updates(map[string]interface{}{"last_polled_at": timestamp, "last_sync_error": message}).Error
}

func SaveUpstreamUsageResult(id int, usage string, fetchedAt int64, message string, window *UpstreamWindowSnapshot) error {
	values := map[string]interface{}{"last_error": message}
	if message == "" {
		values["usage_json"] = usage
		values["fetched_at"] = fetchedAt
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&UpstreamUsageAccount{}).Where("id = ?", id).Updates(values).Error; err != nil {
			return err
		}
		if message == "" && window != nil {
			window.LocalAccountID, window.FetchedAt, window.UsageJSON = id, fetchedAt, usage
			return window.save(tx)
		}
		return nil
	})
}
