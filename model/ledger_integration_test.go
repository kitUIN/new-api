package model

import (
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Only use isolated test databases. No production DSNs are read.
func TestLedgerDialects(t *testing.T) {
	for _, name := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(name, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			switch name {
			case "mysql":
				if os.Getenv("PLAN_TEST_MYSQL") == "" {
					t.Skip("no test MySQL")
				}
				driver = mysql.Open(os.Getenv("PLAN_TEST_MYSQL"))
			case "postgres":
				if os.Getenv("PLAN_TEST_POSTGRES") == "" {
					t.Skip("no test PostgreSQL")
				}
				driver = postgres.Open(os.Getenv("PLAN_TEST_POSTGRES"))
			}
			orig, origLog := DB, LOG_DB
			oldLite, oldMy, oldPG := common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL
			defer func() {
				DB, LOG_DB = orig, origLog
				common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = oldLite, oldMy, oldPG
				initCol()
			}()
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			if name == "mysql" {
				// MySQL 5.7 defaults to latin1. Whichever subtest creates logs
				// first must allow Chinese payment messages.
				db = db.Set("gorm:table_options", "CHARACTER SET utf8mb4").Session(&gorm.Session{})
			}
			DB, LOG_DB = db, db
			common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = name == "sqlite", name == "mysql", name == "postgres"
			initCol()
			sqlDB, err := db.DB()
			require.NoError(t, err)
			defer sqlDB.Close()
			// SQLite :memory: is per connection. Server databases must exercise
			// overlapping transactions rather than serialize at the pool.
			if name == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			} else {
				sqlDB.SetMaxOpenConns(2)
				first, err := sqlDB.Conn(t.Context())
				require.NoError(t, err)
				second, err := sqlDB.Conn(t.Context())
				require.NoError(t, first.Close())
				require.NoError(t, err)
				require.NoError(t, second.Close())
			}
			var version string
			query := "SELECT version()"
			if name == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Log(version)
			require.NoError(t, db.AutoMigrate(&User{}, &ChannelRuntime{}, &BillingOperation{}, &UsageJournal{}, &Token{}, &Task{}, &ChannelProvider{}, &DrawingDispatch{}, &DrawingMessage{}, &UserSubscription{}, &SubscriptionPlan{}, &SubscriptionPreConsumeRecord{}))
			for range 2 {
				require.NoError(t, db.AutoMigrate(&TaskSubmission{}, &TaskSettlement{}, &ChannelProvider{}))
			}
			id := GenerateTaskID()
			u := User{Username: id[5:20], AffCode: id[5:21], Quota: 4000000000, DividendQuota: 100000000}
			require.NoError(t, db.Create(&u).Error)
			token := Token{UserId: u.Id, Name: "token", Key: id, RemainQuota: 5000000000}
			require.NoError(t, db.Create(&token).Error)
			ctx := t.Context()
			// A zero submit time lets GORM date the hourly usage row at flush time.
			const submittedAt int64 = 1_700_000_000
			task := Task{TaskID: id, UserId: u.Id, SubmitTime: submittedAt, Status: TaskStatusSubmitted, Quota: 1000000001, PrivateData: TaskPrivateData{TokenId: token.Id}}
			_, err = ReserveTask(ctx, &task, "wallet_only", false)
			require.NoError(t, err)
			_, err = ReserveTask(ctx, &task, "wallet_only", false)
			require.Error(t, err)
			require.NoError(t, StartTaskAttempt(ctx, &task))
			task.PrivateData.UpstreamTaskID = "private"
			task.Quota += 99
			require.NoError(t, AcceptTask(ctx, &task))
			saved, err := FinalizeSubmission(ctx, id, false)
			require.NoError(t, err)
			_, err = FinalizeSubmission(ctx, id, false)
			require.ErrorIs(t, err, ErrSubmissionState)
			require.NoError(t, db.First(&u, u.Id).Error)
			require.EqualValues(t, 3099999900, u.Quota)
			require.NoError(t, db.First(&token, token.Id).Error)
			require.EqualValues(t, 3999999900, token.RemainQuota)
			saved.Status = TaskStatusFailure
			won, err := QueueTaskSettlement(ctx, saved, TaskStatusSubmitted, 0, "failed")
			require.NoError(t, err)
			require.True(t, won)
			applied := [2]bool{}
			results := contend(func(i int) error {
				task, _, err := ApplyTaskSettlement(ctx, saved.ID)
				applied[i] = task != nil
				return err
			})
			require.NoError(t, results[0])
			require.NoError(t, results[1])
			require.NotEqual(t, applied[0], applied[1])
			require.NoError(t, db.First(&u, u.Id).Error)
			require.EqualValues(t, 4000000000, u.Quota)
			require.EqualValues(t, 100000000, u.DividendQuota)
			require.NoError(t, db.First(&token, token.Id).Error)
			require.EqualValues(t, 5000000000, token.RemainQuota)
			plan := SubscriptionPlan{Title: "ledger"}
			require.NoError(t, db.Create(&plan).Error)
			sub := UserSubscription{UserId: u.Id, PlanId: plan.Id, AmountTotal: 10000000000, EndTime: time.Now().Unix() + 3600, Status: "active"}
			require.NoError(t, db.Create(&sub).Error)
			job := Task{TaskID: GenerateTaskID(), UserId: u.Id, Quota: 300000000, PrivateData: TaskPrivateData{TokenId: token.Id}}
			receipt, err := ReserveTask(ctx, &job, "subscription_only", false)
			require.NoError(t, err)
			require.Equal(t, sub.Id, receipt.UserSubscriptionId)
			require.NoError(t, db.First(&sub, sub.Id).Error)
			require.EqualValues(t, job.Quota, sub.AmountUsed)
			_, err = FinalizeSubmission(ctx, job.TaskID, true)
			require.NoError(t, err)
			require.NoError(t, db.First(&sub, sub.Id).Error)
			require.Zero(t, sub.AmountUsed)
			require.NoError(t, db.First(&token, token.Id).Error)
			require.EqualValues(t, 5000000000, token.RemainQuota)
			drawing := Task{TaskID: GenerateTaskID(), UserId: u.Id, Platform: constant.TaskPlatformImage, Status: TaskStatusSubmitted}
			msg := DrawingMessage{UserId: u.Id, TaskID: drawing.TaskID, Status: "pending"}
			require.NoError(t, CreateDrawingTask(ctx, &msg, &drawing))
			owners := [2]string{"first", "second"}
			winner := singleWinner(t, contend(func(i int) error {
				return ClaimDrawing(ctx, drawing.TaskID, owners[i])
			}), ErrSubmissionState)
			require.ErrorIs(t, StartDrawing(ctx, drawing.TaskID, owners[1-winner]), ErrSubmissionState)
			require.NoError(t, StartDrawing(ctx, drawing.TaskID, owners[winner]))
			require.NoError(t, StageDrawing(ctx, drawing.TaskID, owners[winner], []byte(`[{"url":"result"}]`), ""))
			require.NoError(t, FinishDrawing(ctx, drawing.TaskID))
			require.NoError(t, db.First(&msg, msg.ID).Error)
			require.Contains(t, string(msg.ResultData), "result")
			p := ChannelProvider{Name: "provider", BaseURL: "https://" + id + ".test"}
			require.NoError(t, db.Create(&p).Error)
			q := p
			require.NoError(t, SaveProviderQuery(ctx, &p, ProviderBalance, dto.ChannelProviderSettings{BalanceQuery: dto.BalanceQuery{LastResult: &dto.BalanceQueryResult{Remaining: 2, IsValid: true}}}))
			require.NoError(t, SaveProviderQuery(ctx, &q, ProviderGroups, dto.ChannelProviderSettings{GroupQuery: dto.GroupQuery{LastCheckTime: 100}}))
			require.EqualValues(t, 2, q.Balance)
			require.NotNil(t, q.GetOtherSettings().BalanceQuery.LastResult)
			t.Run("last_use", func(t *testing.T) {
				require.NoError(t, db.AutoMigrate(&QuotaData{}))
				require.NoError(t, migrateUsageJournal(db))
				const at = submittedAt + 1
				require.NoError(t, appendUsage(db, QuotaData{UserID: u.Id, CreatedAt: at, Count: 1}))
				require.NoError(t, refreshUserLastUsed(t.Context()))
				require.NoError(t, db.First(&u, u.Id).Error)
				require.Equal(t, at, u.LastUsedAt)
			})
			t.Run("optimization", testDatabaseOptimization)
			t.Run("funding", testConcurrentFunding)
			t.Run("payment", testConcurrentPayment)
		})
	}
}
