package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

func TestUSDMigrationAndLedger(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	prev, oldUnit := DB, legacyUnit
	DB = db
	t.Cleanup(func() { DB = prev; legacyUnit = oldUnit; pool.Close() })
	for _, sql := range []string{
		"CREATE TABLE options (key text PRIMARY KEY,value text)",
		"INSERT INTO options VALUES ('QuotaPerUnit','100'),('QuotaForNewUser','10')",
		`INSERT INTO options VALUES ('ModelRatio','{"gpt-5.4":0.0002,"custom":0.0003}'),('CompletionRatio','{"gpt-5.4":1,"custom":0}'),('CacheRatio','{"custom":0.25}')`,
		"CREATE TABLE users (id integer PRIMARY KEY,quota integer,dividend_quota integer,temporary_lots text,used_quota integer)",
		`INSERT INTO users VALUES (1, 925, 35, '[{"quota":35,"expires_at":4300000000,"description":"credits"}]', 601)`,
		"CREATE TABLE user_subscriptions (id integer PRIMARY KEY,amount_total bigint,amount_used bigint)",
		"INSERT INTO user_subscriptions VALUES(1,1000,125)",
		"CREATE TABLE logs (id integer PRIMARY KEY,quota integer,other text)",
		`INSERT INTO logs VALUES (1,29,'{"temporary_quota_used":11,"traffic_fee":{"quota":5},"id":9007199254740993}')`,
		`INSERT INTO logs VALUES (2, 1, '{"model_ratio":0.0003,"completion_ratio":0,"cache_ratio":0.25,"audio_ratio":2,"audio_completion_ratio":4}')`,
		"CREATE TABLE top_ups (id integer PRIMARY KEY,amount integer,payment_method text,credited_quota bigint)",
		"INSERT INTO top_ups VALUES (1,550,'creem',0),(2,10,'xunzhong',1000)",
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	for range 2 {
		require.NoError(t, migrateUSD(db, false))
		require.NoError(t, migrateUSD(db, true))
	}
	var opt Option
	require.NoError(t, db.Where(&Option{Key: ratio_setting.TokenPricesKey}).First(&opt).Error)
	catalog, err := ratio_setting.ParseTokenPrices(opt.Value)
	require.NoError(t, err)
	require.Equal(t, 2.0, catalog["gpt-5.4"].Input)
	require.Equal(t, 12.0, catalog["gpt-5.4"].Output)
	require.Equal(t, 3.0, catalog["custom"].Input)
	require.Zero(t, catalog["custom"].Output)
	require.Equal(t, 0.75, *catalog["custom"].CacheRead)
	var history Log
	require.NoError(t, db.First(&history, 2).Error)
	require.JSONEq(t, `{"input":3,"output":0,"cache_read":0.75,"audio_input":6,"audio_output":24}`, gjson.Get(history.Other, "token_prices").Raw)
	var usd string
	require.NoError(t, db.Raw("SELECT quota FROM users WHERE id=1").Scan(&usd).Error)
	require.Equal(t, "9.25", usd)
	var topups []TopUp
	require.NoError(t, db.Order("id").Find(&topups).Error)
	require.Equal(t, "5.5", topups[0].Amount.String())
	require.Equal(t, "10", topups[1].Amount.String())
	require.Equal(t, "10", topups[1].CreditedQuota.String())
	var sub UserSubscription
	require.NoError(t, db.First(&sub).Error)
	require.Equal(t, "1.25", sub.AmountUsed.String())
	var l Log
	require.NoError(t, db.First(&l).Error)
	require.Equal(t, "0.29", l.Quota.String())
	require.JSONEq(t, `{"temporary_quota_used":0.11,"traffic_fee":{"quota":0.05},"id":9007199254740993}`, l.Other)
	for range 2 {
		require.NoError(t, db.AutoMigrate(&Token{}))
	}
	for _, sql := range []string{"ALTER TABLE users ADD COLUMN next_quota_expiry integer DEFAULT 0", "ALTER TABLE users ADD COLUMN username text DEFAULT 'test'", "ALTER TABLE users ADD COLUMN negative_balance_limit numeric DEFAULT 0", "ALTER TABLE users ADD COLUMN allow_negative_balance numeric DEFAULT 0", "ALTER TABLE users ADD COLUMN deleted_at datetime", "ALTER TABLE user_subscriptions ADD COLUMN updated_at integer"} {
		require.NoError(t, db.Exec(sql).Error)
	}
	require.NoError(t, db.AutoMigrate(&UserSubscription{}))
	var u User
	require.NoError(t, db.First(&u).Error)
	require.Equal(t, "0.35", u.TemporaryLots[0].Quota.String())
	require.Equal(t, "6.01", u.UsedQuota.String())
	spent := money.Dollar / 2
	split, err := PreConsumeWalletQuota(1, spent, nil)
	require.NoError(t, err)
	require.Equal(t, "0.35", split.String())
	balance, err := GetUserQuota(1, true)
	require.NoError(t, err)
	require.Equal(t, "9.1", balance.String())
	require.NoError(t, PostConsumeUserSubscriptionDelta(1, money.Dollar/10))
	require.NoError(t, db.First(&sub).Error)
	require.Equal(t, "1.35", sub.AmountUsed.String())
}

func TestPriceOptionsSwitchModeAtomically(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	oldDB, oldOptions, oldPrices := DB, common.OptionMap, ratio_setting.CurrentPrices()
	DB = db
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() {
		DB = oldDB
		common.OptionMap = oldOptions
		ratio_setting.PublishPrices(oldPrices)
		pool.Close()
	})
	require.NoError(t, db.AutoMigrate(&Option{}))
	for _, k := range []string{"QuotaPerUnit", "ModelRatio", "CompletionRatio", "AudioCompletionRatio", "CacheRatio"} {
		require.Error(t, UpdateOption(k, `{}`))
	}
	save := func(tokens, fixed string) error {
		raw, err := common.Marshal(map[string]string{"ModelTokenPrices": tokens, "ModelPrice": fixed})
		require.NoError(t, err)
		return UpdateOption("ModelPricing", string(raw))
	}
	require.NoError(t, save(`{}`, `{"m":0.15}`))
	require.Error(t, save(`{"m":{"input":1}}`, `{}`))
	require.NoError(t, db.Exec("CREATE TRIGGER fail_fixed BEFORE INSERT ON options WHEN NEW.key='ModelPrice' BEGIN SELECT RAISE(ABORT, 'failed'); END").Error)
	const tokens = `{"m":{"input":0,"output":9}}`
	require.Error(t, save(tokens, `{}`))
	var option Option
	require.NoError(t, db.First(&option, &Option{Key: ratio_setting.TokenPricesKey}).Error)
	require.JSONEq(t, "{}", option.Value)
	book := ratio_setting.CurrentPrices()
	require.Equal(t, 0.15, book.Fixed["m"])
	require.Empty(t, book.Tokens)
	require.NoError(t, db.Exec("DROP TRIGGER fail_fixed").Error)
	require.NoError(t, save(tokens, `{}`))
	require.Equal(t, 0.15, book.Fixed["m"])
	require.Empty(t, ratio_setting.CurrentPrices().Fixed)
	require.Equal(t, 9.0, ratio_setting.CurrentPrices().Tokens["m"].Output)
	require.Equal(t, tokens, common.OptionMap[ratio_setting.TokenPricesKey])
	require.NoError(t, db.Create(&Option{Key: "CompletionRatio", Value: `{"m":50}`}).Error)
	require.NoError(t, loadOptionsFromDatabase())
	require.NotContains(t, common.OptionMap, "CompletionRatio")
	require.Equal(t, 9.0, ratio_setting.CurrentPrices().Tokens["m"].Output)
}
