package model

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The marker and converted data commit together. Widening a legacy integer
// column is idempotent and is done first, since MySQL DDL commits implicitly.
type usdMigration struct {
	Scope      string `gorm:"primaryKey;size:16"`
	LegacyUnit string `gorm:"size:50;not null"`
}

var legacyUnit = decimal.NewFromInt(500000)

func oldDollarUnit(db *gorm.DB) (decimal.Decimal, error) {
	unit := decimal.NewFromInt(500000)
	if !db.Migrator().HasTable(&Option{}) {
		return unit, nil
	}
	var option Option
	result := db.Where(&Option{Key: "QuotaPerUnit"}).Limit(1).Find(&option)
	if result.Error != nil {
		return unit, result.Error
	}
	if result.RowsAffected > 0 {
		v, err := decimal.NewFromString(option.Value)
		if err != nil || !v.IsPositive() || v.Exponent() < -18 || v.Exponent() > 18 {
			return unit, errors.New("invalid legacy QuotaPerUnit")
		}
		unit = v
	}
	return unit, nil
}

type usdColumns struct {
	table string
	names []string
}

func prepareUSDColumns(db *gorm.DB, models []any) ([]usdColumns, error) {
	var tables []usdColumns
	for _, src := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(src); err != nil {
			return nil, err
		}
		m := db.Migrator()
		if !m.HasTable(src) {
			continue
		}
		columns, err := m.ColumnTypes(src)
		if err != nil {
			return nil, err
		}
		t := usdColumns{table: stmt.Schema.Table}
		for _, col := range columns {
			field := stmt.Schema.FieldsByDBName[col.Name()]
			if field == nil || field.FieldType != reflect.TypeOf(money.USD(0)) {
				continue
			}
			if db.Dialector.Name() != "sqlite" && strings.Contains(strings.ToLower(col.DatabaseTypeName()), "int") {
				if err := m.AlterColumn(src, field.Name); err != nil {
					return nil, err
				}
			}
			t.names = append(t.names, col.Name())
		}
		if len(t.names) > 0 {
			tables = append(tables, t)
		}
	}
	return tables, nil
}

func migrateUSD(db *gorm.DB, logs bool) error {
	scope := "primary"
	models := []any{&User{}, &Token{}, &Channel{}, &Task{}, &Midjourney{}, &UserSubscription{}, &SubscriptionPlan{}, &SubscriptionPreConsumeRecord{}, &Checkin{}, &Redemption{}, &TopUp{}, &PaymentEvent{}, &WalletRefund{}, &QuotaData{}}
	if logs {
		scope = "logs"
		models = []any{&Log{}}
	}
	if err := db.AutoMigrate(&usdMigration{}); err != nil {
		return err
	}
	var marker usdMigration
	r := db.Where("scope = ?", scope).Limit(1).Find(&marker)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected > 0 {
		v, err := decimal.NewFromString(marker.LegacyUnit)
		if err != nil || !v.IsPositive() {
			return errors.New("invalid USD migration version")
		}
		if !logs {
			legacyUnit = v
		}
		return nil
	}
	unit := legacyUnit
	if !logs {
		var err error
		unit, err = oldDollarUnit(db)
		if err != nil {
			return err
		}
	}
	tables, err := prepareUSDColumns(db, models)
	if err != nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		// The primary key also serializes competing migrations.
		if err := tx.Create(&usdMigration{Scope: scope, LegacyUnit: unit.String()}).Error; err != nil {
			return err
		}
		for _, t := range tables {
			for _, name := range t.names {
				col := clause.Column{Name: name}
				query := tx.Table(t.table).Where("? IS NOT NULL AND ? <> 0", col, col)
				if t.table == "top_ups" && name == "amount" {
					// All other providers already store dollar amounts in this column.
					query = query.Where("payment_method = ?", PaymentMethodCreem)
				}
				// SQLite supports fractional values on legacy integer-affinity columns.
				// Add a decimal column for old tables without ALTER COLUMN.
				if tx.Dialector.Name() == "sqlite" {
					if err := sqliteDollarColumn(tx, t.table, name, unit); err != nil {
						return err
					}
					continue
				}
				expr := gorm.Expr("ROUND(? / CAST(? AS DECIMAL(38,18)),9)", col, unit.String())
				if err := query.UpdateColumn(name, expr).Error; err != nil {
					return fmt.Errorf("convert %s.%s: %w", t.table, name, err)
				}
			}
		}
		if !logs {
			if err := convertUSDOptions(tx, unit); err != nil {
				return err
			}
		}
		return migrateDollarJSON(tx, unit, logs)
	})
	if err == nil && !logs {
		legacyUnit = unit
	}
	return err
}

// Table and column names are from the model schema. SQLite DDL is transactional.
func sqliteDollarColumn(tx *gorm.DB, table, name string, unit decimal.Decimal) error {
	m := tx.Migrator()
	restoreIndex := table == "logs" && name == "quota" && m.HasIndex(&Log{}, "idx_logs_window_totals")
	if restoreIndex {
		if err := m.DropIndex(&Log{}, "idx_logs_window_totals"); err != nil {
			return err
		}
	}
	q := func(x string) string { return (&gorm.Statement{DB: tx}).Quote(x) }
	tmp := q(name + "_usd_new")
	sql := "ALTER TABLE " + q(table) + " ADD COLUMN " + tmp + " numeric NOT NULL DEFAULT 0"
	if err := tx.Exec(sql).Error; err != nil {
		return err
	}
	expr := "ROUND(COALESCE(" + q(name) + ",0) * 1.0 / ?,9)"
	if table == "top_ups" && name == "amount" {
		expr = "CASE WHEN payment_method = 'creem' THEN " + expr + " ELSE COALESCE(amount,0) END"
	}
	if err := tx.Exec("UPDATE "+q(table)+" SET "+tmp+" = "+expr, unit.InexactFloat64()).Error; err != nil {
		return err
	}
	if err := tx.Exec("ALTER TABLE " + q(table) + " DROP COLUMN " + q(name)).Error; err != nil {
		return err
	}
	if err := tx.Exec("ALTER TABLE " + q(table) + " RENAME COLUMN " + tmp + " TO " + q(name)).Error; err != nil {
		return err
	}
	if restoreIndex {
		return m.CreateIndex(&Log{}, "idx_logs_window_totals")
	}
	return nil
}

func convertUSDOptions(tx *gorm.DB, unit decimal.Decimal) error {
	if !tx.Migrator().HasTable(&Option{}) {
		return nil
	}
	var options []Option
	if err := tx.Find(&options).Error; err != nil {
		return err
	}
	legacy := map[string]string{}
	hasCatalog := false
	for _, row := range options {
		if row.Key == ratio_setting.TokenPricesKey {
			hasCatalog = true
		}
		if ratio_setting.IsLegacyPriceOption(row.Key) {
			legacy[row.Key] = row.Value
		}
	}
	if !hasCatalog && len(legacy) > 0 {
		prices, err := ratio_setting.ImportLegacyPrices(legacy, unit)
		if err != nil {
			return err
		}
		b, err := common.Marshal(prices)
		if err != nil {
			return err
		}
		if _, err = ratio_setting.ParseTokenPrices(string(b)); err != nil {
			return err
		}
		if err = tx.Create(&Option{Key: ratio_setting.TokenPricesKey, Value: string(b)}).Error; err != nil {
			return err
		}
	}
	for _, row := range options {
		val := row.Value
		switch row.Key {
		case "QuotaForNewUser", "QuotaForInvitee", "QuotaForInviter", "QuotaRemindThreshold", "checkin_setting.min_quota", "checkin_setting.max_quota":
			n, err := decimal.NewFromString(val)
			if err != nil {
				return err
			}
			usd, err := money.FromDecimal(n.DivRound(unit, 9))
			if err != nil {
				return err
			}
			val = usd.String()
		case "CreemProducts":
			if strings.TrimSpace(val) == "" {
				continue
			}
			s, err := convertDollarJSON(val, unit, "products")
			if err != nil {
				return err
			}
			val = s
		case "general_setting.quota_display_type":
			if val == "TOKENS" {
				val = "USD"
			}
		case "QuotaPerUnit":
			if err := tx.Delete(&row).Error; err != nil {
				return err
			}
			continue
		default:
			continue
		}
		if val != row.Value {
			if err := tx.Model(&row).UpdateColumn("value", val).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// Only alter known billing fields. Preserve arbitrary provider JSON and
// identifiers without decoding them through float64.
func convertDollarJSON(raw string, unit decimal.Decimal, kind string) (string, error) {
	if raw == "" || raw == "null" {
		return raw, nil
	}
	if !gjson.Valid(raw) {
		return raw, fmt.Errorf("invalid %s JSON during USD migration", kind)
	}
	var paths []string
	array := func(prefix string, keys ...string) {
		items := gjson.Parse(raw)
		if prefix != "" {
			items = items.Get(prefix)
			prefix += "."
		}
		for i := range items.Array() {
			for _, k := range keys {
				paths = append(paths, fmt.Sprintf("%s%d.%s", prefix, i, k))
			}
		}
	}
	switch kind {
	case "products", "lots":
		array("", "quota")
	case "task":
		paths = []string{"dividend_charged", "billing_context.traffic_fee_quota"}
		array("temporary_debits", "quota")
		if v := gjson.Get(raw, "billing_context.model_ratio"); v.Exists() && !gjson.Get(raw, "billing_context.token_prices").Exists() && !gjson.Get(raw, "billing_context.per_call_billing").Bool() && v.Float() >= 0 {
			price := decimal.NewFromFloat(v.Float()).Shift(6).Div(unit)
			var err error
			raw, err = sjson.SetRaw(raw, "billing_context.token_prices", `{"input":`+price.String()+`,"output":`+price.String()+"}")
			if err != nil {
				return raw, err
			}
		}
	case "setting":
		paths = []string{"quota_warning_threshold"}
	case "journal", "outbox":
		paths = []string{"quota", "dividend_quota"}
	case "dividend":
		var err error
		if v := gjson.Get(raw, "quota_per_unit"); v.Exists() {
			unit, err = decimal.NewFromString(v.String())
			if err != nil || !unit.IsPositive() {
				return raw, errors.New("invalid dividend unit")
			}
		}
		raw, err = sjson.Delete(raw, "quota_per_unit")
		if err != nil {
			return raw, err
		}
		paths = []string{"eligible", "distributed"}
		array("users", "usage", "eligible", "dividend")
	case "other":
		var err error
		raw, err = migrateLogPrices(raw, unit)
		if err != nil {
			return raw, err
		}
		paths = []string{"temporary_quota_used", "fee_quota", "traffic_fee.quota", "pre_consumed_quota", "actual_quota", "subscription_used", "subscription_total", "subscription_remain", "subscription_post_delta", "subscription_pre_consumed", "subscription_consumed", "wallet_quota_deducted", "estimated_quota_before_group", "estimated_quota_after_group", "tiered_actual_quota_before_group", "tiered_actual_quota_after_group"}
	}
	for _, path := range paths {
		v := gjson.Get(raw, path)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		n, err := decimal.NewFromString(v.String())
		if err != nil {
			return raw, err
		}
		usd, err := money.FromDecimal(n.DivRound(unit, 9))
		if err != nil {
			return raw, err
		}
		raw, err = sjson.SetRaw(raw, path, usd.String())
		if err != nil {
			return raw, err
		}
	}
	return raw, nil
}

func migrateDollarJSON(tx *gorm.DB, unit decimal.Decimal, logs bool) error {
	type source struct {
		model        any
		column, kind string
		blob         bool
	}
	sources := []source{{&User{}, "temporary_lots", "lots", false}, {&User{}, "setting", "setting", false}, {&Midjourney{}, "temporary_debits", "lots", false}, {&Task{}, "private_data", "task", false}, {&UsageJournal{}, "payload", "journal", false}, {&TemporaryQuotaOutbox{}, "payload", "outbox", true}, {&BillingDividend{}, "snapshot", "dividend", true}, {&TemporaryDistribution{}, "snapshot", "dividend", true}}
	if logs {
		sources = []source{{&Log{}, "other", "other", false}}
	}
	for _, src := range sources {
		stmt := &gorm.Statement{DB: tx}
		if err := stmt.Parse(src.model); err != nil {
			return err
		}
		if !tx.Migrator().HasTable(src.model) || !tx.Migrator().HasColumn(src.model, src.column) {
			continue
		}
		key := stmt.Schema.PrioritizedPrimaryField.DBName
		var last string
		for {
			var rows []struct {
				PK      string
				Payload string
			}
			q := tx.Table(stmt.Schema.Table).Select(stmt.Quote(key) + " AS pk, " + stmt.Quote(src.column) + " AS payload").Where(stmt.Quote(src.column) + " IS NOT NULL")
			if last != "" {
				q = q.Where(stmt.Quote(key)+" > ?", last)
			}
			if err := q.Order(stmt.Quote(key)).Limit(500).Scan(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				last = row.PK
				if row.Payload == "" || ((src.kind == "other" || src.kind == "setting") && !gjson.Valid(row.Payload)) {
					continue
				}
				value, err := convertDollarJSON(row.Payload, unit, src.kind)
				if err != nil {
					return fmt.Errorf("%s.%s %s: %w", stmt.Schema.Table, src.column, last, err)
				}
				if value == row.Payload {
					continue
				}
				var data any = value
				if src.blob {
					data = []byte(value)
				}
				if err := tx.Table(stmt.Schema.Table).Where(stmt.Quote(key)+" = ?", last).UpdateColumn(src.column, data).Error; err != nil {
					return err
				}
			}
			if len(rows) < 500 {
				break
			}
		}
	}
	return nil
}

// Convert the prices actually recorded at request time, even if today's
// catalog no longer contains this model. Leave unrelated metadata intact.
func migrateLogPrices(raw string, unit decimal.Decimal) (string, error) {
	data := gjson.Parse(raw)
	if data.Get("token_prices").Exists() || data.Get("billing_mode").String() == "tiered_expr" {
		return raw, nil
	}
	if p := data.Get("model_price"); p.Exists() && p.Float() >= 0 {
		return raw, nil
	}
	factor := data.Get("model_ratio")
	if factor.Type != gjson.Number || factor.Float() < 0 {
		return raw, nil
	}
	base := decimal.NewFromFloat(factor.Float()).Shift(6).Div(unit)
	prices := map[string]float64{"input": base.InexactFloat64()}
	for key, field := range map[string]string{"completion_ratio": "output", "cache_ratio": "cache_read", "cache_creation_ratio": "cache_write", "cache_creation_ratio_1h": "cache_write_1h", "image_ratio": "image", "audio_ratio": "audio_input", "audio_completion_ratio": "audio_output"} {
		v := data.Get(key)
		if v.Type != gjson.Number {
			continue
		}
		price := base.Mul(decimal.NewFromFloat(v.Float()))
		if field == "audio_output" && data.Get("audio_ratio").Exists() {
			price = price.Mul(decimal.NewFromFloat(data.Get("audio_ratio").Float()))
		}
		prices[field] = price.InexactFloat64()
	}
	if _, ok := prices["output"]; !ok {
		prices["output"] = prices["input"]
	}
	encoded, err := common.Marshal(prices)
	if err != nil {
		return raw, err
	}
	return sjson.SetRaw(raw, "token_prices", string(encoded))
}
