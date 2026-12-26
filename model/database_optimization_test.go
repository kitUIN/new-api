package model

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func testDatabaseOptimization(t *testing.T) {
	ctx := t.Context()
	require.NoError(t, migrateChannelTables(DB))
	require.NoError(t, DB.AutoMigrate(&SchemaMigration{}, &RequestDetail{}))
	require.NoError(t, migrateLogTable(DB))
	tag := "opt-old"
	ch := Channel{Group: "audit", Models: "one,two", Name: "opt-check", Status: 1, Tag: &tag}
	require.NoError(t, ch.Insert())
	previous := common.BatchUpdateEnabled
	common.BatchUpdateEnabled = true
	t.Cleanup(func() { common.BatchUpdateEnabled = previous })
	for range 2 {
		require.NoError(t, applyChannelDelta(DB, ch.Id, 10))
	}
	for range 2 {
		require.NoError(t, flushChannelRuntime(ctx))
	}
	var result Channel
	require.NoError(t, DB.First(&result, ch.Id).Error)
	require.EqualValues(t, 20, result.UsedQuota)
	common.BatchUpdateEnabled = previous
	next := "opt-new"
	require.NoError(t, BatchSetChannelTag([]int{ch.Id}, &next))
	var a Ability
	require.NoError(t, DB.Where("channel_id = ?", ch.Id).Take(&a).Error)
	require.Equal(t, next, *a.Tag)
	require.NoError(t, DisableChannelByTag(next))
	var n int64
	require.NoError(t, DB.Model(&Ability{}).Where("channel_id = ? AND enabled = ?", ch.Id, true).Count(&n).Error)
	require.Zero(t, n)
	page, err := ListProviderPage(ctx, ProviderFilter{Search: true, Keyword: "opt-check", Group: "audit", Model: "two", Status: -1, Type: -1, Limit: 1})
	require.NoError(t, err)
	require.NotEmpty(t, page.Channels)
	require.Empty(t, page.Channels[0].Key)
	require.NoError(t, ch.Delete())
	require.NoError(t, DB.Model(&ChannelGroup{}).Where("channel_id = ?", ch.Id).Count(&n).Error)
	require.Zero(t, n)

	sample := Log{CreatedAt: 80}
	require.NoError(t, DB.Create(&sample).Error)
	count, err := DeleteOldLog(ctx, 81, 1)
	require.NoError(t, err)
	require.Positive(t, count)
	if DB.Dialector.Name() == "postgres" {
		require.NoError(t, DB.Exec("ALTER TABLE logs ADD CONSTRAINT test_lifecycle_unique UNIQUE (lifecycle_id)").Error)
		require.NoError(t, DB.Migrator().DropIndex(&Log{}, "uidx_log_lifecycle"))
		require.NoError(t, migrateLogTable(DB))
		require.False(t, DB.Migrator().HasIndex(&Log{}, "uidx_log_lifecycle"))
		require.NoError(t, DB.Exec("ALTER TABLE logs DROP CONSTRAINT test_lifecycle_unique").Error)
		require.NoError(t, migrateLogTable(DB))
	}
}

func TestBillingOperationRollbackAndReplay(t *testing.T) {
	truncateTables(t)
	u := User{Username: "receipt", Quota: 1000, DividendQuota: 20}
	require.NoError(t, DB.Create(&u).Error)
	token := Token{UserId: u.Id, Key: GenerateTaskID(), RemainQuota: 1000}
	require.NoError(t, DB.Create(&token).Error)
	charge := RelayCharge{UserID: u.Id, TokenID: token.Id, RequestID: "failure"}
	require.NoError(t, charge.Apply(50, true, false))
	stale := charge
	sample := QuotaData{UserID: u.Id, Username: u.Username, CreatedAt: 3600, Quota: 70, Count: 1}
	require.NoError(t, DB.Exec("CREATE TRIGGER reject_usage BEFORE INSERT ON usage_journals BEGIN SELECT RAISE(ABORT, 'injected'); END").Error)
	t.Cleanup(func() { DB.Exec("DROP TRIGGER IF EXISTS reject_usage") })
	require.Error(t, charge.ApplyUsage(20, false, false, &sample))
	require.NoError(t, DB.First(&u, u.Id).Error)
	require.EqualValues(t, 970, u.Quota)
	require.NoError(t, DB.First(&token, token.Id).Error)
	require.EqualValues(t, 950, token.RemainQuota)
	require.NoError(t, DB.Exec("DROP TRIGGER reject_usage").Error)
	require.NoError(t, charge.ApplyUsage(20, false, false, &sample))
	require.Error(t, stale.ApplyUsage(20, false, false, &sample))
	require.NoError(t, DB.First(&u, u.Id).Error)
	require.EqualValues(t, 950, u.Quota)
	require.NoError(t, FlushUsage(t.Context()))
	var q QuotaData
	require.NoError(t, DB.Where("user_id = ?", u.Id).First(&q).Error)
	require.EqualValues(t, 70, q.Quota)
	require.EqualValues(t, 20, q.DividendQuota)
	require.Equal(t, 1, q.Count)
}

func TestTaskAuditTracksNetCharge(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&TaskSubmission{}, &TaskSettlement{}))
	for i, amount := range []money.USD{0, 150} {
		u := User{Username: GenerateTaskID()[5:18], AffCode: GenerateTaskID()[5:17], Quota: 1000, DividendQuota: 10}
		require.NoError(t, DB.Create(&u).Error)
		job := Task{UserId: u.Id, TaskID: GenerateTaskID(), Quota: 100, Status: TaskStatusSubmitted, SubmitTime: 3700}
		_, err := ReserveTask(t.Context(), &job, "wallet_only", false)
		require.NoError(t, err)
		require.NoError(t, StartTaskAttempt(t.Context(), &job))
		job.PrivateData.UpstreamTaskID = "remote"
		require.NoError(t, AcceptTask(t.Context(), &job))
		saved, err := FinalizeSubmission(t.Context(), job.TaskID, false)
		require.NoError(t, err)
		require.NoError(t, FlushUsage(t.Context()))
		saved.Status = TaskStatusSuccess
		if i == 0 {
			saved.Status = TaskStatusFailure
		}
		won, err := QueueTaskSettlement(t.Context(), saved, TaskStatusSubmitted, amount, "test")
		require.NoError(t, err)
		require.True(t, won)
		for range 2 {
			_, _, err = ApplyTaskSettlement(t.Context(), saved.ID)
			require.NoError(t, err)
		}
		require.NoError(t, FlushUsage(t.Context()))
		var q QuotaData
		require.NoError(t, DB.Where("user_id = ?", u.Id).First(&q).Error)
		require.Equal(t, amount, q.Quota)
		require.Equal(t, min(amount, 10), q.DividendQuota)
		require.Equal(t, 1, q.Count)
		require.NoError(t, DB.First(&u, u.Id).Error)
		require.Equal(t, 1, u.RequestCount)
		require.Equal(t, amount, u.UsedQuota)
	}
}

func TestChannelProjectionRollbackAndPureReads(t *testing.T) {
	truncateTables(t)
	ch := Channel{Name: "before", Group: "vip", Models: "m", Key: "test"}
	require.NoError(t, ch.Insert())
	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", ch.Id).Update("name", "edited").Error)
	ch.Setting = common.GetPointer("{")
	ch.OtherSettings = "{"
	_ = ch.GetSetting()
	_ = ch.GetOtherSettings()
	require.Equal(t, "{", ch.OtherSettings)
	require.NoError(t, DB.Exec("CREATE TRIGGER reject_routes BEFORE DELETE ON abilities BEGIN SELECT RAISE(ABORT, 'injected'); END").Error)
	t.Cleanup(func() { DB.Exec("DROP TRIGGER IF EXISTS reject_routes") })
	require.Error(t, UpdateChannelModels(ch.Id, "{} ", common.GetPointer("other")))
	var got Channel
	require.NoError(t, DB.First(&got, ch.Id).Error)
	require.Equal(t, "edited", got.Name)
	require.Equal(t, "m", got.Models)
}

func TestPollLeaseAndFairness(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()
	tasks := []Task{{Platform: "suno", Status: TaskStatusSubmitted, Progress: "0%"}, {Platform: "suno", Status: TaskStatusSubmitted, Progress: "0%"}}
	require.NoError(t, DB.Create(&tasks).Error)
	rows, err := DuePollTasks(t.Context(), now, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	ids := []int64{rows[0].ID}
	claimed, err := ClaimPollTasks(t.Context(), ids, now)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	again, err := ClaimPollTasks(t.Context(), ids, now)
	require.NoError(t, err)
	require.Empty(t, again)
	rows, err = DuePollTasks(t.Context(), now, 1)
	require.NoError(t, err)
	require.Equal(t, tasks[1].ID, rows[0].ID)
	replacement, err := ClaimPollTasks(t.Context(), ids, now+181)
	require.NoError(t, err)
	require.Len(t, replacement, 1)
	claimed[0].Status = TaskStatusFailure
	won, err := QueueTaskSettlement(t.Context(), claimed[0], TaskStatusSubmitted, 0, "")
	require.NoError(t, err)
	require.False(t, won)
	require.NoError(t, replacement[0].ReleasePoll(t.Context(), true))
}

func TestPrivatePayloadBackfillAndCleanup(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&RequestDetail{}, &DrawingMessage{}, &DrawingSession{}))
	t.Setenv("PRIVATE_BLOB_DIR", t.TempDir())
	d := RequestDetail{RequestBody: strings.Repeat("q", 1<<17), ResponseBody: "answer", CreatedAt: 1, UserId: 75}
	require.NoError(t, DB.Create(&d).Error)
	msg := DrawingMessage{SessionID: "backfill", UserId: 75, ImageUrls: []byte(`["data:test"]`)}
	require.NoError(t, DB.Create(&msg).Error)
	for range 2 {
		require.NoError(t, moveLegacyPayloads(t.Context()))
	}
	var row RequestDetail
	require.NoError(t, DB.First(&row, d.Id).Error)
	require.Empty(t, row.RequestBody)
	require.NotEmpty(t, row.BodyBlob)
	_, err := GetUserRequestDetailById(76, d.Id)
	require.Error(t, err)
	stored, err := GetUserRequestDetailById(75, d.Id)
	require.NoError(t, err)
	require.Equal(t, d.RequestBody, stored.RequestBody)
	require.Equal(t, d.ResponseBody, stored.ResponseBody)
	loaded, err := GetLatestDrawingMessage("backfill", 75)
	require.NoError(t, err)
	require.Equal(t, msg.ImageUrls, loaded.ImageUrls)
	require.NotEmpty(t, loaded.InputBlob)
	list, err := GetDrawingMessagesBySessionId("backfill", 75)
	require.NoError(t, err)
	require.Empty(t, list[0].ImageUrls)
	require.NoError(t, DeleteDrawingSession("backfill", 75))
	_, err = blobStore().Get(75, loaded.InputBlob, loaded.InputBytes)
	require.Error(t, err)
	_, err = DeleteRequestDetailsBefore(t.Context(), 2, 100)
	require.NoError(t, err)
	_, err = blobStore().Get(75, row.BodyBlob, row.BodyBytes+8)
	require.Error(t, err)
}

func TestBoundedHistoryDeletion(t *testing.T) {
	truncateTables(t)
	rows := make([]Log, 237)
	for i := range rows {
		rows[i].CreatedAt = 30
	}
	require.NoError(t, DB.CreateInBatches(rows, 25).Error)
	var sizes []int64
	require.NoError(t, DB.Callback().Delete().After("gorm:delete").Register("test:batch", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" {
			sizes = append(sizes, tx.RowsAffected)
		}
	}))
	t.Cleanup(func() { DB.Callback().Delete().Remove("test:batch") })
	n, err := DeleteOldLog(t.Context(), 31, 100)
	require.NoError(t, err)
	require.EqualValues(t, 237, n)
	require.Equal(t, []int64{100, 100, 37}, sizes)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = DeleteOldLog(ctx, 31, 1)
	require.ErrorIs(t, err, context.Canceled)
	_, err = DeleteOldLog(t.Context(), 31, 0)
	require.Error(t, err)
}

func TestMigrationResume(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&SchemaMigration{}))
	v := "test-" + GenerateTaskID()
	require.Error(t, runMigration(DB, v, "a", func(int) error { return errors.New("fail") }))
	runs := 0
	for range 2 {
		require.NoError(t, runMigration(DB, v, "a", func(int) error { runs++; return nil }))
	}
	require.Equal(t, 1, runs)
	require.Error(t, runMigration(DB, v, "b", func(int) error { return nil }))
}

func TestPrivatePayloadBudget(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RequestDetail{}))
	require.NoError(t, DB.Exec("DELETE FROM request_details").Error)
	t.Cleanup(func() { DB.Exec("DELETE FROM request_details") })
	rows := []RequestDetail{{RequestBody: "older"}, {ResponseBody: "newest"}}
	require.NoError(t, DB.Create(&rows).Error)
	require.NoError(t, trimDetailBudget(t.Context(), 6))
	var result []RequestDetail
	require.NoError(t, DB.Find(&result).Error)
	require.Len(t, result, 1)
	require.Equal(t, "newest", result[0].ResponseBody)
}
func TestPartialChannelCacheChangesMembership(t *testing.T) {
	truncateTables(t)
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = prev; InitChannelCache() })
	c := Channel{Group: "a", Models: "m", Status: 1}
	require.NoError(t, c.Insert())
	InitChannelCache()
	c.Group = "b"
	require.NoError(t, c.Update())
	require.NoError(t, ReloadChannelCache(t.Context(), c.Id))
	ch, err := GetRandomSatisfiedChannel("a", "m", 0)
	require.NoError(t, err)
	require.Nil(t, ch)
	ch, err = GetRandomSatisfiedChannel("b", "m", 0)
	require.NoError(t, err)
	require.NotNil(t, ch)
	require.NoError(t, c.Delete())
	require.NoError(t, ReloadChannelCache(t.Context(), c.Id))
	ch, err = GetRandomSatisfiedChannel("b", "m", 0)
	require.NoError(t, err)
	require.Nil(t, ch)
}

func TestSchemaUpgradeTwice(t *testing.T) {
	old, logs := DB, LOG_DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	DB, LOG_DB = db, nil
	defer func() { DB, LOG_DB = old, logs; pool.Close() }()
	for range 2 {
		require.NoError(t, migrateDB())
	}
	var n int64
	require.NoError(t, db.Model(&SchemaMigration{}).Where("status = ?", "done").Count(&n).Error)
	require.EqualValues(t, 5, n)
}
