package model

import (
	"context"
	"fmt"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UsageJournal is on the primary database. Log retention and Redis stream
// delivery are independent of the amounts used for audits and dividends.
type UsageJournal struct {
	ID      string `gorm:"primaryKey;size:36"`
	Payload string `gorm:"type:text;not null"`
}

// Keep CreatedAt hourly for existing consumers. Older journal entries have
// no OccurredAt and must not be attributed to the first second of the hour.
type usageSample struct {
	QuotaData
	OccurredAt int64 `json:"occurred_at"`
}

// Partial hours of a custom grant and last-use times need this finer breakdown.
// Quota is net of temporary credits, including signed task adjustments.
type usageSecond struct {
	CreatedAt int64  `gorm:"primaryKey;autoIncrement:false;index:idx_usage_user_time,priority:2"`
	UserID    int    `gorm:"primaryKey;autoIncrement:false;index:idx_usage_user_time,priority:1"`
	ModelName string `gorm:"primaryKey;size:64"`
	Group     string `gorm:"primaryKey;size:64"`
	Quota     money.USD
	Count     int
}

// Separate index description so AutoMigrate can upgrade legacy tables with
// duplicate buckets before enforcing uniqueness.
type usageBucket struct {
	UserID    int    `gorm:"uniqueIndex:uidx_quota_bucket"`
	CreatedAt int64  `gorm:"uniqueIndex:uidx_quota_bucket"`
	Username  string `gorm:"uniqueIndex:uidx_quota_bucket"`
	ModelName string `gorm:"uniqueIndex:uidx_quota_bucket"`
	Group     string `gorm:"uniqueIndex:uidx_quota_bucket"`
}

func (usageBucket) TableName() string { return "quota_data" }

var usageColumns = []string{"count", "quota", "dividend_quota", "token_used", "prompt_tokens", "completion_tokens", "cache_read_tokens", "cache_write_tokens"}

func migrateUsageJournal(db *gorm.DB) error {
	if err := db.AutoMigrate(&UsageJournal{}, &usageSecond{}); err != nil {
		return err
	}
	const index = "uidx_quota_bucket"
	if db.Migrator().HasIndex(&usageBucket{}, index) {
		return nil
	}
	// The master runs migrations before accepting requests. Keep the oldest
	// row ID and every monetary/token column. Re-running is safe after a crash.
	fields := "user_id, created_at, username, model_name, " + commonGroupCol
	if err := db.Transaction(func(tx *gorm.DB) error {
		// Old installations can have NULLs from columns added after the
		// original records. SQL unique indexes allow multiple NULL values.
		for _, col := range []string{"username", "model_name", "group"} {
			if err := tx.Model(&QuotaData{}).Where(clause.Eq{Column: clause.Column{Name: col}, Value: nil}).UpdateColumn(col, "").Error; err != nil {
				return err
			}
		}
		var duplicates []usageBucket
		if err := tx.Model(&QuotaData{}).Select(fields).Group(fields).Having("COUNT(*) > 1").Find(&duplicates).Error; err != nil {
			return err
		}
		for _, key := range duplicates {
			match := func() *gorm.DB {
				return tx.Model(&QuotaData{}).Where("user_id = ? AND created_at = ? AND username = ? AND model_name = ? AND "+commonGroupCol+" = ?", key.UserID, key.CreatedAt, key.Username, key.ModelName, key.Group)
			}
			selectTotals := "MIN(id) AS id"
			for _, col := range usageColumns {
				selectTotals += ", COALESCE(SUM(" + col + "),0) AS " + col
			}
			var totals QuotaData
			if err := match().Select(selectTotals).Scan(&totals).Error; err != nil {
				return err
			}
			if totals.Id <= 0 {
				return fmt.Errorf("invalid quota bucket for user %d", key.UserID)
			}
			if err := tx.Model(&totals).Select(usageColumns).Updates(&totals).Error; err != nil {
				return err
			}
			if err := match().Where("id <> ?", totals.Id).Delete(&QuotaData{}).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return db.Migrator().CreateIndex(&usageBucket{}, index)
}

var failedUsage struct {
	sync.Mutex
	rows []UsageJournal
}
var usageFlushMu sync.Mutex

func newUsageJournal(sample QuotaData) (UsageJournal, error) {
	at := sample.CreatedAt
	sample.CreatedAt -= sample.CreatedAt % 3600
	data, err := common.Marshal(usageSample{QuotaData: sample, OccurredAt: at})
	if err != nil {
		return UsageJournal{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return UsageJournal{}, err
	}
	return UsageJournal{ID: id.String(), Payload: string(data)}, nil
}

func appendUsage(tx *gorm.DB, sample QuotaData) error {
	event, err := newUsageJournal(sample)
	if err != nil {
		return err
	}
	return tx.Create(&event).Error
}

func recordQuotaData(sample QuotaData) {
	sample.Count = 1
	event, err := newUsageJournal(sample)
	if err != nil {
		common.SysError("create usage event: " + err.Error())
		return
	}
	// One atomic append. Only failed appends need a memory buffer.
	if err := DB.Session(&gorm.Session{SkipDefaultTransaction: true}).Create(&event).Error; err != nil {
		failedUsage.Lock()
		failedUsage.rows = append(failedUsage.rows, event)
		failedUsage.Unlock()
		common.SysError("usage journal append deferred: " + err.Error())
	}
}

func retryUsageAppends(db *gorm.DB) error {
	failedUsage.Lock()
	rows := failedUsage.rows
	failedUsage.rows = nil
	failedUsage.Unlock()
	if len(rows) == 0 {
		return nil
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 100).Error; err != nil {
		failedUsage.Lock()
		failedUsage.rows = append(failedUsage.rows, rows...)
		failedUsage.Unlock()
		return err
	}
	return nil
}

func usageUpsert(db *gorm.DB) clause.OnConflict {
	return usageIncrements(db, []string{"user_id", "created_at", "username", "model_name", "group"}, usageColumns)
}

func usageSecondUpsert(db *gorm.DB) clause.OnConflict {
	return usageIncrements(db, []string{"created_at", "user_id", "model_name", "group"}, []string{"quota", "count"})
}

func usageIncrements(db *gorm.DB, dimensions, amounts []string) clause.OnConflict {
	c := clause.OnConflict{}
	for _, col := range dimensions {
		c.Columns = append(c.Columns, clause.Column{Name: col})
	}
	for _, col := range amounts {
		dest := clause.Column{Name: col}
		existing := clause.Column{Table: clause.CurrentTable, Name: col}
		expr := gorm.Expr("COALESCE(?,0) + ?", existing, clause.Column{Table: "excluded", Name: col})
		if db.Dialector.Name() == "mysql" {
			expr = gorm.Expr("COALESCE(?,0) + VALUES(?)", dest, dest)
		}
		c.DoUpdates = append(c.DoUpdates, clause.Assignment{Column: dest, Value: expr})
	}
	return c
}

func applyUsageBatch(tx *gorm.DB, events []UsageJournal) error {
	buckets := make(map[usageBucket]int)
	rows := make([]QuotaData, 0, len(events))
	secondBuckets := make(map[usageBucket]int)
	seconds := make([]usageSecond, 0, len(events))
	ids := make([]string, 0, len(events))
	for _, event := range events {
		var sample usageSample
		if err := common.UnmarshalJsonStr(event.Payload, &sample); err != nil {
			return err
		}
		ids = append(ids, event.ID)
		if sample.OccurredAt > 0 {
			key := usageBucket{UserID: sample.UserID, CreatedAt: sample.OccurredAt, ModelName: sample.ModelName, Group: sample.Group}
			i, ok := secondBuckets[key]
			if !ok {
				i = len(seconds)
				secondBuckets[key] = i
				seconds = append(seconds, usageSecond{CreatedAt: key.CreatedAt, UserID: key.UserID, ModelName: key.ModelName, Group: key.Group})
			}
			seconds[i].Quota += sample.Quota - sample.DividendQuota
			seconds[i].Count += sample.Count
		}
		key := usageBucket{UserID: sample.UserID, CreatedAt: sample.CreatedAt, Username: sample.Username, ModelName: sample.ModelName, Group: sample.Group}
		i, ok := buckets[key]
		if !ok {
			buckets[key] = len(rows)
			sample.Id = 0
			rows = append(rows, sample.QuotaData)
			continue
		}
		row := &rows[i]
		row.Count += sample.Count
		row.Quota += sample.Quota
		row.DividendQuota += sample.DividendQuota
		row.TokenUsed += sample.TokenUsed
		row.PromptTokens += sample.PromptTokens
		row.CompletionTokens += sample.CompletionTokens
		row.CacheReadTokens += sample.CacheReadTokens
		row.CacheWriteTokens += sample.CacheWriteTokens
	}
	// Claim and add in one transaction. A competing consumer cannot replay
	// the increments, including on SQLite where FOR UPDATE is unavailable.
	result := tx.Where("id IN ?", ids).Delete(&UsageJournal{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(events)) {
		return fmt.Errorf("usage journal claim changed")
	}
	size := 100
	if tx.Dialector.Name() == "sqlite" {
		size = 40
	}
	if err := tx.Clauses(usageUpsert(tx)).CreateInBatches(&rows, size).Error; err != nil || len(seconds) == 0 {
		return err
	}
	return tx.Clauses(usageSecondUpsert(tx)).CreateInBatches(&seconds, size).Error
}

func FlushUsage(ctx context.Context) error {
	usageFlushMu.Lock()
	defer usageFlushMu.Unlock()
	db := DB.WithContext(ctx)
	if err := retryUsageAppends(db); err != nil {
		return err
	}
	// A finite high-water mark prevents hot producers from starving shutdown.
	var high []string
	if err := db.Model(&UsageJournal{}).Order("id DESC").Limit(1).Pluck("id", &high).Error; err != nil || len(high) == 0 {
		return err
	}
	const limit = 500
	for {
		var events []UsageJournal
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id <= ?", high[0]).Order("id").Limit(limit).Find(&events).Error; err != nil || len(events) == 0 {
				return err
			}
			return applyUsageBatch(tx, events)
		})
		if err != nil || len(events) < limit {
			return err
		}
	}
}

func SaveQuotaDataCache() {
	if err := FlushUsage(context.Background()); err != nil {
		common.SysError("usage journal flush: " + err.Error())
	}
}
