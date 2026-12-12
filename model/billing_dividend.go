package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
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

// Independent grants can share a consumption window, but retries of the
// same confirmed preview must never credit a second time.
type TemporaryDistribution struct {
	RequestKey string `gorm:"primaryKey;size:48"`
	Snapshot   []byte `gorm:"not null"`
	CreatedBy  int
	CreatedAt  int64
}

// DividendLogReceipt makes delivery to a separate log database idempotent.
type DividendLogReceipt struct {
	Month string `gorm:"primaryKey;size:7"`
}

type DividendFilters struct {
	ExcludedGroups []string `json:"excluded_groups"`
	ExcludedModels []string `json:"excluded_models"`
	ExcludedUsers  []int    `json:"excluded_users"`
	AmountUSD      string   `json:"amount_usd"`
	Description    string   `json:"description"`
	ValidDays      int      `json:"valid_days"`
	RequestKey     string   `json:"request_key"`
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
	StartTime   int64           `json:"start_time"`
	EndTime     int64           `json:"end_time"`
	Unit        decimal.Decimal `json:"quota_per_unit"`
	Profit      decimal.Decimal `json:"profit_usd"`
	Eligible    int64           `json:"eligible"`
	Distributed int64           `json:"distributed"`
	Recipients  int             `json:"recipients"`
	Groups      []string        `json:"groups"`
	Models      []string        `json:"models"`
	Users       []DividendUser  `json:"users"`
	PreviewID   string          `json:"preview_id"`
	LogsPending bool            `json:"logs_pending,omitempty"`
	PaidAt      int64           `json:"paid_at"`
}

var ErrDividendChanged = errors.New("临时额度预览已变化，请重新确认")
var ErrNoDividend = errors.New("没有可发放的临时额度")
var distributionAmount = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,8})?$`)
var distributionKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,48}$`)

func buildDividendPlan(tx *gorm.DB, month string, start, end int64, filters DividendFilters) (*DividendPlan, error) {
	if common.QuotaPerUnit <= 0 {
		return nil, errors.New("invalid quota per unit")
	}
	if start <= 0 || end <= start {
		return nil, errors.New("请选择有效的消费时间范围")
	}
	var auditExcluded []string
	var pool decimal.Decimal
	var err error
	filters.Description = strings.TrimSpace(filters.Description)
	if month != "" {
		auditExcluded, err = getBillingAuditExcludedGroups(tx, month)
		if err != nil {
			return nil, err
		}
		filters.AmountUSD, filters.RequestKey = "", ""
		if filters.Description == "" {
			filters.Description = "分红"
		}
	} else {
		if !distributionAmount.MatchString(filters.AmountUSD) || !distributionKey.MatchString(filters.RequestKey) {
			return nil, errors.New("临时额度金额或请求标识无效")
		}
		amount, err := decimal.NewFromString(filters.AmountUSD)
		if err != nil || !amount.IsPositive() {
			return nil, ErrNoDividend
		}
		pool = amount.Mul(decimal.NewFromFloat(common.QuotaPerUnit))
		if pool.Floor().IsZero() {
			return nil, ErrNoDividend
		}
	}
	if err := validateTemporaryQuota(filters.Description, filters.ValidDays); err != nil {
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
	if filters.ExcludedModels == nil {
		filters.ExcludedModels = []string{}
	}
	slices.Sort(filters.ExcludedModels)
	filters.ExcludedModels = slices.Compact(filters.ExcludedModels)
	plan := &DividendPlan{Month: month, StartTime: start, EndTime: end, DividendFilters: filters, Unit: decimal.NewFromFloat(common.QuotaPerUnit), Groups: []string{}, Models: []string{}, Users: []DividendUser{}}
	var rows []struct {
		UserID    int
		Username  string
		Group     string
		ModelName string
		Quota     int64
	}
	groupCol := clause.Column{Table: "quota_data", Name: "group"}
	// Include historical consumption of deleted users in profit, while only
	// accounts that still exist can receive a credit.
	err = tx.Table("quota_data").Joins("LEFT JOIN users ON users.id = quota_data.user_id AND users.deleted_at IS NULL").
		Select("quota_data.user_id, COALESCE(users.username, '') AS username, ?, quota_data.model_name, "+billingUsageSum+" AS quota", groupCol).
		Where("quota_data.created_at >= ? AND quota_data.created_at < ?", start, end).
		Clauses(clause.GroupBy{Columns: []clause.Column{groupCol, {Table: "quota_data", Name: "model_name"}, {Table: "quota_data", Name: "user_id"}, {Table: "users", Name: "username"}}}).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	groups := map[string]bool{}
	models := map[string]bool{}
	users := map[int]*DividendUser{}
	revenue := decimal.Zero
	for _, row := range rows {
		groups[row.Group] = true
		models[row.ModelName] = true
		if month != "" && !slices.Contains(auditExcluded, row.Group) {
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
		_, skipModel := slices.BinarySearch(filters.ExcludedModels, row.ModelName)
		if !skipGroup && !skipModel && !skipUser {
			user.Eligible += row.Quota
		}
	}
	for group := range groups {
		plan.Groups = append(plan.Groups, group)
	}
	slices.Sort(plan.Groups)
	for name := range models {
		plan.Models = append(plan.Models, name)
	}
	slices.Sort(plan.Models)
	for _, user := range users {
		user.Eligible = max(0, user.Eligible)
		plan.Users = append(plan.Users, *user)
		plan.Eligible += user.Eligible
	}
	slices.SortFunc(plan.Users, func(a, b DividendUser) int { return a.UserID - b.UserID })
	if month != "" {
		costs, err := getBillingCosts(tx, month)
		if err != nil {
			return nil, err
		}
		pool = revenue
		for _, cost := range costs {
			pool = pool.Sub(decimal.NewFromInt(cost.AmountCents).Shift(-2).Mul(plan.Unit))
		}
		plan.Profit = pool.Div(plan.Unit)
		plan.AmountUSD = plan.Profit.String()
	}
	if pool.IsPositive() && plan.Eligible > 0 {
		if !pool.Floor().BigInt().IsInt64() {
			return nil, errors.New("临时额度超出钱包上限")
		}
		plan.allocate(pool.Floor().IntPart())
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
	if month == "" {
		return nil, errors.New("missing billing month")
	}
	return DistributeTemporaryQuota(month, start, end, filters, previewID, actor)
}

func DistributeTemporaryQuota(month string, start, end int64, filters DividendFilters, previewID string, actor int) (*DividendPlan, error) {
	var plan *DividendPlan
	var posted, pending bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		if month != "" {
			var batch BillingDividend
			err = tx.Where("month = ?", month).Take(&batch).Error
			if err == nil {
				pending = batch.LogsPending
				if err := common.Unmarshal(batch.Snapshot, &plan); err != nil {
					return err
				}
				if plan.StartTime == 0 { // Snapshot created before expiring quota.
					plan.StartTime, plan.EndTime = start, end
					plan.Description, plan.AmountUSD = "分红", plan.Profit.String()
					plan.ExcludedModels, plan.Models = []string{}, []string{}
				}
				return nil
			}
		} else {
			var batch TemporaryDistribution
			err = tx.Where("request_key = ?", filters.RequestKey).Take(&batch).Error
			if err == nil {
				if err := common.Unmarshal(batch.Snapshot, &plan); err != nil {
					return err
				}
				if batch.CreatedBy != actor || (previewID != "" && previewID != plan.PreviewID) {
					return ErrDividendChanged
				}
				return nil
			}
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
		if month != "" {
			pending = LOG_DB != DB
			batch := BillingDividend{Month: month, Snapshot: snapshot, CreatedAt: plan.PaidAt, CreatedBy: actor, LogsPending: pending}
			if err := tx.Create(&batch).Error; err != nil {
				return err
			}
		} else {
			batch := TemporaryDistribution{RequestKey: plan.RequestKey, Snapshot: snapshot, CreatedAt: plan.PaidAt, CreatedBy: actor}
			if err := tx.Create(&batch).Error; err != nil {
				return err
			}
		}
		for _, u := range plan.Users {
			if u.Dividend == 0 {
				continue
			}
			user, err := lockedWallet(tx, u.UserID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDividendChanged
			}
			if err != nil {
				return err
			}
			lot := types.TemporaryLot{Quota: int(u.Dividend), Description: plan.Description, ExpiresAt: temporaryExpiry(plan.PaidAt, plan.ValidDays)}
			if month == "" {
				err = creditTemporaryQuota(tx, user, lot, plan.PaidAt, actor, "quota-"+plan.RequestKey)
			} else {
				err = addTemporaryQuota(tx, user, lot, plan.PaidAt)
			}
			if err != nil {
				return err
			}
		}
		posted = true
		if pending || month == "" {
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
				clearWalletCache(u.UserID)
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
			content := fmt.Sprintf("%s %s：临时额度 +%s USD", p.Month, p.Description, decimal.NewFromInt(u.Dividend).Div(p.Unit))
			if p.ValidDays > 0 {
				content += fmt.Sprintf("，有效期 %d 天", p.ValidDays)
			}
			logs = append(logs, Log{UserId: u.UserID, Username: u.Username, Type: LogTypeTemporaryQuota, Quota: int(u.Dividend), CreatedAt: p.PaidAt,
				RequestId: "dividend-" + p.Month, Content: content})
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
