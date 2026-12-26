package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OpenAIAccount is local. Remote inventory reconciliation must never touch it.
type OpenAIAccount struct {
	ID                    int                    `json:"id"`
	Identity              string                 `json:"-" gorm:"size:64;uniqueIndex;not null"`
	Name                  string                 `json:"name" gorm:"size:128"`
	AccountID             string                 `json:"account_id" gorm:"size:255"`
	UserID                string                 `json:"user_id" gorm:"size:255"`
	Email                 string                 `json:"email" gorm:"size:320"`
	PlanType              string                 `json:"plan_type" gorm:"size:128"`
	SubscriptionExpiresAt string                 `json:"subscription_expires_at" gorm:"size:64"`
	ExpiresAt             int64                  `json:"expires_at" gorm:"index"`
	HasProxy              bool                   `json:"has_proxy"`
	ProxyID               int                    `json:"proxy_id" gorm:"index;default:0"`
	ConcurrencyLimit      *int                   `json:"concurrency_limit"`
	LimitedUntil          int64                  `json:"limited_until" gorm:"not null;default:0"`
	PolicyUntil           int64                  `json:"-" gorm:"not null;default:0"`
	Reset                 OpenAIReset            `json:"reset" gorm:"embedded;embeddedPrefix:reset_"`
	WindowPendingUntil    int64                  `json:"-" gorm:"not null;default:0"`
	GroupsJSON            string                 `json:"-" gorm:"type:text"`
	Groups                []string               `json:"groups" gorm:"-"`
	WindowID              string                 `json:"-" gorm:"size:64"`
	WindowEnd             int64                  `json:"-" gorm:"not null;default:0"`
	UsageJSON             string                 `json:"-" gorm:"type:text"`
	Usage                 *UpstreamUsageData     `json:"usage,omitempty" gorm:"-"`
	FetchedAt             int64                  `json:"fetched_at" gorm:"not null;default:0"`
	RefreshFailed         bool                   `json:"refresh_failed"`
	RetryAfter            int64                  `json:"retry_after" gorm:"not null;default:0"`
	ReauthRequired        bool                   `json:"reauth_required" gorm:"not null;default:false"`
	DisableTraining       bool                   `json:"disable_training" gorm:"not null;default:false"`
	PrivacyMode           string                 `json:"privacy_mode" gorm:"size:32"`
	UpdatedAt             int64                  `json:"updated_at"`
	Credential            string                 `json:"-" gorm:"type:text;not null"`
	Revision              int64                  `json:"-"`
	RefreshUntil          int64                  `json:"-"`
	Channels              []OpenAIChannelSummary `json:"channels" gorm:"-"`

	QuotaPercent            int   `json:"quota_percent" gorm:"not null;default:100"`
	NewSessionPercent       int   `json:"new_session_percent" gorm:"not null;default:0"`
	QuotaRetryUntil         int64 `json:"-" gorm:"not null;default:0"`
	UsageProbeAfter         int64 `json:"-" gorm:"not null;default:0"`
	NewSessionsBlockedUntil int64 `json:"new_sessions_blocked_until" gorm:"-"`
}

type OpenAIChannelSummary struct {
	ID                  int    `json:"id"`
	Name                string `json:"name"`
	AccountID           int    `json:"-" gorm:"column:openai_account_id"`
	Status              int    `json:"status" gorm:"column:status"`
	RawConcurrencyLimit *int   `json:"-" gorm:"column:concurrency_limit"`
	ConcurrencyLimit    int    `json:"concurrency_limit" gorm:"-"`
	ConcurrencyUsed     *int64 `json:"concurrency_used" gorm:"-"`
}

func (a *OpenAIAccount) Available() bool {
	return !a.ReauthRequired && a.RetryAfter == 0 && a.ExpiresAt > time.Now().Unix()
}

// The account, including every channel bound to it, shares one cooldown.
// A late 401 must never invalidate a concurrent token rotation.
func RejectOpenAICredential(a *OpenAIAccount, revoked bool) error {
	now := time.Now().Unix()
	return DB.Model(&OpenAIAccount{}).
		Where("id = ? AND revision = ? AND refresh_until <= ? AND reauth_required = ?", a.ID, a.Revision, now, false).
		Updates(map[string]any{"retry_after": now + 600, "reauth_required": revoked, "revision": a.Revision + 1}).Error
}

func OpenAIAccountBlocked(id int) bool {
	blocked, _ := OpenAIAccountRestriction(id, true)
	return blocked
}

func UpdateOpenAIAccountDetails(a *OpenAIAccount) error {
	return DB.Model(&OpenAIAccount{}).Where("id = ? AND revision = ?", a.ID, a.Revision).
		UpdateColumns(map[string]any{"disable_training": a.DisableTraining, "privacy_mode": a.PrivacyMode, "plan_type": a.PlanType, "subscription_expires_at": a.SubscriptionExpiresAt}).Error
}

func ListOpenAIAccounts() ([]OpenAIAccount, error) {
	accounts := []OpenAIAccount{}
	if err := DB.Omit("credential").Order("id DESC").Find(&accounts).Error; err != nil {
		return nil, err
	}
	var channels []OpenAIChannelSummary
	if err := DB.Model(&Channel{}).Select("id", "name", "status", "concurrency_limit", "openai_account_id").Where("openai_account_id > 0").Order("id").Scan(&channels).Error; err != nil {
		return nil, err
	}
	occupancy := make(map[int]int64, len(channels))
	for _, ch := range channels {
		occupancy[ch.ID] = 0
	}
	occupancyErr := readChannelOccupancy(occupancy)
	if occupancyErr != nil {
		common.SysError("failed to read OpenAI channel occupancy: " + occupancyErr.Error())
	}
	links := make(map[int][]OpenAIChannelSummary)
	for _, ch := range channels {
		_, _, inherited := setting.RelayConcurrencyLimits("", 0, ch.ID)
		ch.ConcurrencyLimit = resolveChannelLimit(ch.ID, inherited, ch.RawConcurrencyLimit)
		if occupancyErr == nil {
			used := occupancy[ch.ID]
			ch.ConcurrencyUsed = &used
		}
		links[ch.AccountID] = append(links[ch.AccountID], ch)
	}
	for i := range accounts {
		accounts[i].Channels = links[accounts[i].ID]
		accounts[i].Usage = accounts[i].usageSnapshot()
		accounts[i].applyQuotaStatus(time.Now().Unix())
		if raw := accounts[i].Reset.SnapshotJSON; raw != "" {
			var snapshot OpenAICardSnapshot
			if common.UnmarshalJsonStr(raw, &snapshot) == nil && snapshot.Expires != nil {
				accounts[i].Reset.Snapshot = &snapshot
			}
		}
		accounts[i].Groups = []string{}
		if accounts[i].GroupsJSON != "" {
			_ = common.UnmarshalJsonStr(accounts[i].GroupsJSON, &accounts[i].Groups)
		}
	}
	return accounts, nil
}

func GetOpenAIAccount(id int) (*OpenAIAccount, error) {
	var a OpenAIAccount
	err := DB.First(&a, "id = ?", id).Error
	return &a, err
}

var ErrAccountBusy = errors.New("账号正在刷新或已更新，请稍后重试")

// Reauthorization preserves the local ID and every channel binding.
func SaveOpenAIAccount(a *OpenAIAccount) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockUpstreamProxyForBinding(tx, a.ProxyID); err != nil {
			return err
		}
		var old OpenAIAccount
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(&OpenAIAccount{Identity: a.Identity}).Take(&old).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if a.ID != 0 {
				return gorm.ErrRecordNotFound
			}
			a.Revision = 1
			if a.Name == "" && len(a.Email) <= 128 {
				a.Name = a.Email
			}
			if a.Name == "" {
				a.Name = "OpenAI " + a.Identity[:min(8, len(a.Identity))]
			}
			return tx.Create(a).Error
		}
		if err != nil {
			return err
		}
		if a.ID == 0 {
			return errors.New("该账号已添加，请从原账号卡片重新授权")
		}
		if old.ID != a.ID || old.Revision != a.Revision {
			return ErrAccountBusy
		}
		if old.RefreshUntil > time.Now().Unix() {
			return ErrAccountBusy
		}
		if a.Name == "" {
			a.Name = old.Name
		}
		a.ID, a.Revision = old.ID, old.Revision+1
		// Scheduling and window data may have changed during code exchange.
		a.LimitedUntil, a.UsageJSON, a.FetchedAt = old.LimitedUntil, old.UsageJSON, old.FetchedAt
		a.ConcurrencyLimit, a.WindowID, a.WindowEnd = old.ConcurrencyLimit, old.WindowID, old.WindowEnd
		a.QuotaPercent, a.NewSessionPercent = old.QuotaPercent, old.NewSessionPercent
		result := tx.Model(&OpenAIAccount{}).Where("id = ? AND revision = ?", old.ID, old.Revision).
			Select("name", "account_id", "user_id", "email", "plan_type", "subscription_expires_at", "expires_at",
				"has_proxy", "proxy_id", "refresh_failed", "retry_after", "reauth_required", "disable_training",
				"privacy_mode", "updated_at", "credential", "revision", "refresh_until").Updates(a)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAccountBusy
		}
		return nil
	})
}

// An expiring lease serializes rotating refresh tokens across nodes without
// holding a database transaction open during the upstream call.
func ClaimOpenAIRefresh(a *OpenAIAccount) error {
	now := time.Now().Unix()
	result := DB.Model(&OpenAIAccount{}).Where("id = ? AND revision = ? AND refresh_until <= ?", a.ID, a.Revision, now).
		Updates(map[string]any{"refresh_until": now + 60, "revision": a.Revision + 1})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAccountBusy
	}
	a.Revision++
	return nil
}

func FinishOpenAIRefresh(a *OpenAIAccount, success bool) error {
	updates := map[string]any{"refresh_until": 0, "refresh_failed": !success, "revision": a.Revision + 1}
	if !success && a.ReauthRequired {
		updates["reauth_required"] = true
	}
	if success {
		updates["retry_after"], updates["reauth_required"] = 0, false
		updates["credential"], updates["expires_at"] = a.Credential, a.ExpiresAt
		updates["email"], updates["plan_type"], updates["subscription_expires_at"] = a.Email, a.PlanType, a.SubscriptionExpiresAt
	}
	result := DB.Model(a).Where("revision = ?", a.Revision).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrAccountBusy
	}
	return nil
}

func DueOpenAIAccountIDs(before int64) ([]int, error) {
	var ids []int
	now := time.Now().Unix()
	err := DB.Model(&OpenAIAccount{}).Where("(expires_at <= ? OR retry_after > 0) AND retry_after <= ? AND refresh_until <= ? AND reauth_required = ?", before, now, now, false).Order("expires_at").Pluck("id", &ids).Error
	return ids, err
}

func DeleteOpenAIAccount(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var a OpenAIAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "id = ?", id).Error; err != nil {
			return err
		}
		if a.RefreshUntil > time.Now().Unix() || a.Reset.BusyUntil > time.Now().Unix() {
			return ErrAccountBusy
		}
		var count int64
		if err := tx.Model(&Channel{}).Where("openai_account_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("请先删除已绑定的渠道")
		}
		return tx.Delete(&a).Error
	})
}

func checkOpenAIChannel(tx *gorm.DB, ch *Channel) error {
	var a OpenAIAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Omit("credential").First(&a, "id = ?", ch.OpenAIAccountID).Error; err != nil {
		return err
	}
	if !a.Available() {
		return errors.New("账号凭证已过期，请先刷新或重新授权")
	}
	if !ch.ValidOpenAIAccountChannel() {
		return errors.New("OpenAI 账号仅支持绑定对应的官方单账号渠道")
	}
	return nil
}

func (ch *Channel) ValidOpenAIAccountChannel() bool {
	return ch.Type == constant.ChannelTypeCodex && ch.GetBaseURL() == constant.ChannelBaseURLs[constant.ChannelTypeCodex] && ch.Key == "" && !ch.ChannelInfo.IsMultiKey
}
