package model

import (
	"errors"

	"github.com/QuantumNous/new-api/pkg/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrUsagePrecision = errors.New("所选时段缺少完整的秒级消费明细，请按整小时选择，开始时间设为 HH:00:00，结束时间设为 HH:59:59")

type dividendUsageRow struct {
	UserID    int
	Username  string
	Group     string
	ModelName string
	Quota     money.USD
	Count     int64
	Included  *money.USD
}

// Keep deleted users' historical spending in the monthly profit calculation.
func hourlyDividendUsage(tx *gorm.DB) *gorm.DB {
	group := clause.Column{Table: "quota_data", Name: "group"}
	return tx.Table("quota_data").Joins("LEFT JOIN users ON users.id = quota_data.user_id AND users.deleted_at IS NULL").
		Select("quota_data.user_id, COALESCE(users.username, '') AS username, ?, quota_data.model_name, "+billingUsageSum+" AS quota, SUM(quota_data.count) AS count", group).
		Clauses(clause.GroupBy{Columns: []clause.Column{group, {Table: "quota_data", Name: "model_name"}, {Table: "quota_data", Name: "user_id"}, {Table: "users", Name: "username"}}})
}

// Use the existing hourly rollup for all complete hours. A range contained
// in one hour must read that hour only once, even if both ends cut through it.
func dividendUsage(tx *gorm.DB, start, end int64) ([]dividendUsageRow, error) {
	var rows []dividendUsageRow
	query := hourlyDividendUsage(tx).Where("quota_data.created_at >= ? AND quota_data.created_at < ?", start, end)
	var partial []int64
	if start%3600 != 0 {
		partial = append(partial, start-start%3600)
	}
	if end%3600 != 0 {
		hour := end - end%3600
		query = query.Where("quota_data.created_at <> ?", hour)
		if len(partial) == 0 || partial[0] != hour {
			partial = append(partial, hour)
		}
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, hour := range partial {
		detail, err := partialDividendUsage(tx, hour, start, end)
		if err != nil {
			return nil, err
		}
		rows = append(rows, detail...)
	}
	return rows, nil
}

func partialDividendUsage(tx *gorm.DB, hour, start, end int64) ([]dividendUsageRow, error) {
	var hourly []dividendUsageRow
	if err := hourlyDividendUsage(tx).Where("quota_data.created_at = ?", hour).Scan(&hourly).Error; err != nil || len(hourly) == 0 {
		return nil, err
	}
	// Never interpret a legacy rollup as spending at HH:00:00. Check the
	// entire hour, including any adjustments and events from older nodes.
	var seconds []dividendUsageRow
	group := clause.Column{Name: "group"}
	err := tx.Model(&usageSecond{}).
		Select("user_id, model_name, ?, SUM(quota) AS quota, SUM(count) AS count, SUM(CASE WHEN created_at >= ? AND created_at < ? THEN quota END) AS included", group, start, end).
		Where("created_at >= ? AND created_at < ?", hour, hour+3600).
		Clauses(clause.GroupBy{Columns: []clause.Column{group, {Name: "model_name"}, {Name: "user_id"}}}).
		Scan(&seconds).Error
	if err != nil {
		return nil, err
	}
	if len(seconds) != len(hourly) {
		return nil, ErrUsagePrecision
	}
	key := func(row dividendUsageRow) usageBucket {
		return usageBucket{UserID: row.UserID, Group: row.Group, ModelName: row.ModelName}
	}
	details := make(map[usageBucket]dividendUsageRow, len(seconds))
	for _, row := range seconds {
		details[key(row)] = row
	}
	rows := make([]dividendUsageRow, 0, len(hourly))
	for _, row := range hourly {
		detail, ok := details[key(row)]
		if !ok || detail.Count != row.Count || detail.Quota != row.Quota {
			return nil, ErrUsagePrecision
		}
		if detail.Included != nil {
			row.Quota = *detail.Included
			rows = append(rows, row)
		}
	}
	return rows, nil
}
