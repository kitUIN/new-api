package model

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// When logs live in another database, persist the event with the balance
// change. The log's unique lifecycle ID makes delivery safe to retry.
type TemporaryQuotaOutbox struct {
	ID      string `gorm:"primaryKey;size:32"`
	Payload []byte `gorm:"not null"`
}

func temporaryQuotaLog(user *User, lot types.TemporaryLot, now int64, actor int, requestID string) Log {
	amount := decimal.NewFromInt(int64(lot.Quota)).Div(decimal.NewFromFloat(common.QuotaPerUnit))
	content := fmt.Sprintf("%s：临时额度 +%s USD", lot.Description, amount)
	if lot.Quota < 0 {
		content = fmt.Sprintf("%s：临时额度过期 %s USD", lot.Description, amount)
	} else if lot.ExpiresAt > 0 {
		content += "，到期时间 " + time.Unix(lot.ExpiresAt, 0).Format(time.RFC3339)
	}
	log := Log{UserId: user.Id, Username: user.Username, CreatedAt: now, Type: LogTypeTemporaryQuota, Quota: lot.Quota, Content: content, RequestId: requestID}
	if actor > 0 {
		log.Other = common.MapToJsonStr(map[string]any{"admin_info": map[string]any{"admin_id": actor}})
	}
	return log
}

func recordTemporaryQuota(tx *gorm.DB, log Log) error {
	if LOG_DB == DB {
		return tx.Create(&log).Error
	}
	payload, err := common.Marshal(log)
	if err != nil {
		return err
	}
	return tx.Create(&TemporaryQuotaOutbox{ID: common.GetUUID(), Payload: payload}).Error
}

func deliverTemporaryQuotaLogs() error {
	for {
		var events []TemporaryQuotaOutbox
		if err := DB.Order("id").Limit(100).Find(&events).Error; err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		logs := make([]Log, len(events))
		for i, event := range events {
			if err := common.Unmarshal(event.Payload, &logs[i]); err != nil {
				return err
			}
			id := "temporary-quota-" + event.ID
			logs[i].LifecycleID = &id
		}
		if err := LOG_DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "lifecycle_id"}}, DoNothing: true}).CreateInBatches(&logs, 25).Error; err != nil {
			return err
		}
		if err := DB.Delete(&events).Error; err != nil {
			return err
		}
	}
}

func (user *User) quotaDue(now int64) bool {
	return user.NextQuotaExpiry > 0 && user.NextQuotaExpiry <= now
}

func lockedWallet(tx *gorm.DB, id int) (*User, error) {
	var user User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "username", "quota", "dividend_quota", "temporary_lots", "next_quota_expiry", "allow_negative_balance", "negative_balance_limit").
		First(&user, id).Error
	return &user, err
}

func (user *User) addLot(lot types.TemporaryLot) {
	if lot.ExpiresAt == 0 {
		return
	}
	for i, active := range user.TemporaryLots {
		if active.ExpiresAt == lot.ExpiresAt && active.Description == lot.Description {
			user.TemporaryLots[i].Quota += lot.Quota
			return
		}
	}
	user.TemporaryLots = append(user.TemporaryLots, lot)
	slices.SortStableFunc(user.TemporaryLots, func(a, b types.TemporaryLot) int { return cmp.Compare(a.ExpiresAt, b.ExpiresAt) })
}

func (user *User) expireLots(tx *gorm.DB, now int64) error {
	if common.QuotaPerUnit <= 0 && user.quotaDue(now) {
		return errors.New("invalid quota per unit")
	}
	for len(user.TemporaryLots) > 0 && user.TemporaryLots[0].ExpiresAt <= now {
		lot := user.TemporaryLots[0]
		user.TemporaryLots = user.TemporaryLots[1:]
		user.DividendQuota -= lot.Quota
		lot.Quota = -lot.Quota
		if err := recordTemporaryQuota(tx, temporaryQuotaLog(user, lot, now, 0, "")); err != nil {
			return err
		}
	}
	return nil
}

func (user *User) saveWallet(tx *gorm.DB, ordinaryCharge int) error {
	user.NextQuotaExpiry = 0
	if len(user.TemporaryLots) > 0 {
		user.NextQuotaExpiry = user.TemporaryLots[0].ExpiresAt
	}
	updates := map[string]any{"dividend_quota": user.DividendQuota, "next_quota_expiry": user.NextQuotaExpiry, "temporary_lots": user.TemporaryLots}
	if ordinaryCharge != 0 {
		updates["quota"] = gorm.Expr("quota - ?", ordinaryCharge)
	}
	return tx.Model(user).UpdateColumns(updates).Error
}

func refreshTemporaryQuota(user *User) error {
	var wallet *User
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		wallet, err = lockedWallet(tx, user.Id)
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		if !wallet.quotaDue(now) {
			return nil
		}
		if err := wallet.expireLots(tx, now); err != nil {
			return err
		}
		return wallet.saveWallet(tx, 0)
	})
	if err != nil {
		return err
	}
	user.Quota, user.DividendQuota = wallet.Quota, wallet.DividendQuota
	user.TemporaryLots, user.NextQuotaExpiry = wallet.TemporaryLots, wallet.NextQuotaExpiry
	clearWalletCache(user.Id)
	return nil
}

func clearWalletCache(id int) {
	if err := invalidateUserCache(id); err != nil {
		common.SysLog("failed to invalidate wallet cache: " + err.Error())
	}
}

func validateTemporaryQuota(description string, days int) error {
	if common.QuotaPerUnit <= 0 || strings.TrimSpace(description) == "" || utf8.RuneCountInString(description) > 120 || days < 0 || days > 36500 {
		return errors.New("额度说明须为 1 至 120 个字符，有效期须为 0 至 36500 天")
	}
	return nil
}

func temporaryExpiry(now int64, days int) int64 {
	if days == 0 {
		return 0
	}
	return now + int64(days)*86400
}

// The caller either owns a new user or holds the wallet row lock.
func creditTemporaryQuota(tx *gorm.DB, user *User, lot types.TemporaryLot, now int64, actor int, requestID string) error {
	if err := addTemporaryQuota(tx, user, lot, now); err != nil {
		return err
	}
	return recordTemporaryQuota(tx, temporaryQuotaLog(user, lot, now, actor, requestID))
}

func addTemporaryQuota(tx *gorm.DB, user *User, lot types.TemporaryLot, now int64) error {
	if err := user.expireLots(tx, now); err != nil {
		return err
	}
	if lot.Quota <= 0 || user.DividendQuota > math.MaxInt-lot.Quota || common.QuotaPerUnit <= 0 {
		return errors.New("临时额度无效")
	}
	user.DividendQuota += lot.Quota
	user.addLot(lot)
	return user.saveWallet(tx, 0)
}

func GrantTemporaryQuota(id, amount int, description string, days, actor int) error {
	description = strings.TrimSpace(description)
	if err := validateTemporaryQuota(description, days); err != nil {
		return err
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		user, err := lockedWallet(tx, id)
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		return creditTemporaryQuota(tx, user, types.TemporaryLot{Quota: amount, Description: description, ExpiresAt: temporaryExpiry(now, days)}, now, actor, "")
	})
	if err == nil {
		clearWalletCache(id)
	}
	return err
}

func expireTemporaryQuotas() error {
	now := common.GetTimestamp()
	var users []User
	return DB.Model(&User{}).Select("id").Where("next_quota_expiry > 0 AND next_quota_expiry <= ?", now).FindInBatches(&users, 100, func(_ *gorm.DB, _ int) error {
		for _, user := range users {
			if err := refreshTemporaryQuota(&user); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		return nil
	}).Error
}

func RunTemporaryQuotaMaintenance() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for ; ; <-ticker.C {
		if err := expireTemporaryQuotas(); err != nil {
			common.SysLog("temporary quota expiry: " + err.Error())
		}
		if LOG_DB != DB {
			if err := deliverTemporaryQuotaLogs(); err != nil {
				common.SysLog("temporary quota logs: " + err.Error())
			}
		}
	}
}
