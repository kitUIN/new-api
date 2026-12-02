package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The monthly primary key and the frozen payout snapshot commit in the same
// transaction as every recipient's wallet credit.
type BillingDividend struct {
	Month       string `gorm:"primaryKey;size:7"`
	Snapshot    []byte `gorm:"not null"`
	CreatedBy   int
	CreatedAt   int64
	LogsPending bool
}

// DividendLogReceipt makes delivery to a separate log database idempotent.
type DividendLogReceipt struct {
	Month string `gorm:"primaryKey;size:7"`
}

type DividendFilters struct {
	ExcludedGroups []string `json:"excluded_groups"`
	ExcludedUsers  []int    `json:"excluded_users"`
}

type DividendUser struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	Usage    int64  `json:"usage"`
	Eligible int64  `json:"eligible"`
	Dividend int64  `json:"dividend"`
}

type DividendPlan struct {
	DividendFilters
	Month       string          `json:"month"`
	Unit        decimal.Decimal `json:"quota_per_unit"`
	Profit      decimal.Decimal `json:"profit_usd"`
	Eligible    int64           `json:"eligible"`
	Distributed int64           `json:"distributed"`
	Recipients  int             `json:"recipients"`
	Groups      []string        `json:"groups"`
	Users       []DividendUser  `json:"users"`
	PreviewID   string          `json:"preview_id"`
	LogsPending bool            `json:"logs_pending,omitempty"`
	PaidAt      int64           `json:"paid_at"`
}

var ErrDividendChanged = errors.New("dividend preview changed")
var ErrNoDividend = errors.New("no distributable dividend")

func buildDividendPlan(tx *gorm.DB, month string, start, end int64, filters DividendFilters) (*DividendPlan, error) {
	if common.QuotaPerUnit <= 0 {
		return nil, errors.New("invalid quota per unit")
	}
	auditExcluded, err := getBillingAuditExcludedGroups(tx, month)
	if err != nil {
		return nil, err
	}
	if filters.ExcludedGroups == nil {
		filters.ExcludedGroups = slices.Clone(auditExcluded)
	}
	slices.Sort(filters.ExcludedGroups)
	filters.ExcludedGroups = slices.Compact(filters.ExcludedGroups)
	if filters.ExcludedGroups == nil {
		filters.ExcludedGroups = []string{}
	}
	if filters.ExcludedUsers == nil {
		filters.ExcludedUsers = []int{}
	}
	slices.Sort(filters.ExcludedUsers)
	filters.ExcludedUsers = slices.Compact(filters.ExcludedUsers)
	plan := &DividendPlan{Month: month, DividendFilters: filters, Unit: decimal.NewFromFloat(common.QuotaPerUnit), Groups: []string{}, Users: []DividendUser{}}
	var rows []struct {
		UserID   int
		Username string
		Group    string
		Quota    int64
	}
	groupCol := clause.Column{Table: "quota_data", Name: "group"}
	// Include historical consumption of deleted users in profit, while only
	// accounts that still exist can receive a credit.
	err = tx.Table("quota_data").Joins("LEFT JOIN users ON users.id = quota_data.user_id AND users.deleted_at IS NULL").
		Select("quota_data.user_id, COALESCE(users.username, '') AS username, ?, "+billingUsageSum+" AS quota", groupCol).
		Where("quota_data.created_at >= ? AND quota_data.created_at < ?", start, end).
		Clauses(clause.GroupBy{Columns: []clause.Column{groupCol, {Table: "quota_data", Name: "user_id"}, {Table: "users", Name: "username"}}}).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	groups := map[string]bool{}
	users := map[int]*DividendUser{}
	revenue := decimal.Zero
	for _, row := range rows {
		groups[row.Group] = true
		if !slices.Contains(auditExcluded, row.Group) {
			revenue = revenue.Add(decimal.NewFromInt(row.Quota))
		}
		if row.Username == "" {
			continue
		}
		user := users[row.UserID]
		if user == nil {
			user = &DividendUser{UserID: row.UserID, Username: row.Username}
			users[row.UserID] = user
		}
		user.Usage += row.Quota
		_, skipGroup := slices.BinarySearch(filters.ExcludedGroups, row.Group)
		_, skipUser := slices.BinarySearch(filters.ExcludedUsers, row.UserID)
		if !skipGroup && !skipUser {
			user.Eligible += row.Quota
		}
	}
	for group := range groups {
		plan.Groups = append(plan.Groups, group)
	}
	slices.Sort(plan.Groups)
	for _, user := range users {
		user.Eligible = max(0, user.Eligible)
		plan.Users = append(plan.Users, *user)
		plan.Eligible += user.Eligible
	}
	slices.SortFunc(plan.Users, func(a, b DividendUser) int { return a.UserID - b.UserID })
	costs, err := getBillingCosts(tx, month)
	if err != nil {
		return nil, err
	}
	profitQuota := revenue
	for _, cost := range costs {
		profitQuota = profitQuota.Sub(decimal.NewFromInt(cost.AmountCents).Shift(-2).Mul(plan.Unit))
	}
	plan.Profit = profitQuota.Div(plan.Unit)
	if profitQuota.IsPositive() && plan.Eligible > 0 {
		if !profitQuota.Floor().BigInt().IsInt64() {
			return nil, errors.New("dividend exceeds wallet limit")
		}
		plan.allocate(profitQuota.Floor().IntPart())
	}
	encoded, err := common.Marshal(plan)
	if err != nil {
		return nil, err
	}
	plan.PreviewID = fmt.Sprintf("%x", sha256.Sum256(encoded))
	return plan, nil
}

// Largest remainders conserve the full pool in integer quota units. The
// stable sort breaks equal remainders by ascending user ID.
func (p *DividendPlan) allocate(pool int64) {
	type fraction struct {
		index     int
		remainder decimal.Decimal
	}
	fractions := make([]fraction, 0, len(p.Users))
	left := pool
	for i := range p.Users {
		u := &p.Users[i]
		if u.Eligible == 0 {
			continue
		}
		share, rem := decimal.NewFromInt(pool).Mul(decimal.NewFromInt(u.Eligible)).QuoRem(decimal.NewFromInt(p.Eligible), 0)
		u.Dividend = share.IntPart()
		left -= u.Dividend
		fractions = append(fractions, fraction{i, rem})
	}
	sort.SliceStable(fractions, func(i, j int) bool { return fractions[i].remainder.GreaterThan(fractions[j].remainder) })
	for _, f := range fractions[:left] {
		p.Users[f.index].Dividend++
	}
	for _, u := range p.Users {
		if u.Dividend > 0 {
			p.Recipients++
		}
	}
	p.Distributed = pool
}

func MonthlyDividend(month string, start, end int64, filters DividendFilters, previewID string, actor int) (*DividendPlan, error) {
	var plan *DividendPlan
	var posted, pending bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		var batch BillingDividend
		err := tx.Where("month = ?", month).Take(&batch).Error
		if err == nil {
			pending = batch.LogsPending
			return common.Unmarshal(batch.Snapshot, &plan)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		plan, err = buildDividendPlan(tx, month, start, end, filters)
		if err != nil || previewID == "" {
			return err
		}
		if plan.PreviewID != previewID {
			return ErrDividendChanged
		}
		if plan.Distributed <= 0 {
			return ErrNoDividend
		}
		plan.PaidAt = time.Now().Unix()
		snapshot, err := common.Marshal(plan)
		if err != nil {
			return err
		}
		pending = LOG_DB != DB
		batch = BillingDividend{Month: month, Snapshot: snapshot, CreatedAt: plan.PaidAt, CreatedBy: actor, LogsPending: pending}
		if err := tx.Create(&batch).Error; err != nil {
			return err
		}
		for _, u := range plan.Users {
			if u.Dividend == 0 {
				continue
			}
			result := tx.Model(&User{}).Where("id = ?", u.UserID).UpdateColumn("dividend_quota", gorm.Expr("dividend_quota + ?", u.Dividend))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrDividendChanged
			}
		}
		posted = true
		if pending {
			return nil
		}
		return writeDividendLogs(tx, plan)
	})
	if err != nil {
		return nil, err
	}
	if posted {
		for _, u := range plan.Users {
			if u.Dividend > 0 {
				if err := invalidateUserCache(u.UserID); err != nil {
					common.SysLog("failed to invalidate dividend wallet: " + err.Error())
				}
			}
		}
	}
	if pending {
		if err := syncDividendLogs(plan); err != nil {
			plan.LogsPending = true
			common.SysLog("dividend credited; log delivery pending: " + err.Error())
		}
	}
	return plan, nil
}

func writeDividendLogs(db *gorm.DB, p *DividendPlan) error {
	logs := make([]Log, 0, p.Recipients)
	for _, u := range p.Users {
		if u.Dividend > 0 {
			logs = append(logs, Log{UserId: u.UserID, Username: u.Username, Type: LogTypeDividend, Quota: int(u.Dividend), CreatedAt: p.PaidAt,
				RequestId: "dividend-" + p.Month, Content: fmt.Sprintf("%s 分红 +%s USD", p.Month, decimal.NewFromInt(u.Dividend).Div(p.Unit))})
		}
	}
	return db.CreateInBatches(&logs, 25).Error
}

// With separate databases a retry can finish copying the immutable ledger
// after a crash, without replaying either the wallet credit or the log batch.
func syncDividendLogs(plan *DividendPlan) error {
	err := LOG_DB.Transaction(func(tx *gorm.DB) error {
		// A marker and its logs are committed together. A unique key prevents
		// simultaneous retries from writing a second set of logs.
		var receipt DividendLogReceipt
		err := tx.Where("month = ?", plan.Month).Take(&receipt).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&DividendLogReceipt{Month: plan.Month}).Error; err != nil {
			return err
		}
		return writeDividendLogs(tx, plan)
	})
	if err != nil {
		return err
	}
	return DB.Model(&BillingDividend{}).Where("month = ?", plan.Month).Update("logs_pending", false).Error
}
