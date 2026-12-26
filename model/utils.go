package model

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/pkg/money"
	"sync"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// Only derived counters are buffered. Wallet and token balances must be
// committed before their callers see a successful settlement or refund.
type usageCounter struct {
	quota    money.USD
	requests int
}
type counterKey struct {
	channel bool
	id      int
}

var counterMu sync.Mutex
var counters = make(map[counterKey]usageCounter)

func addCounter(key counterKey, delta usageCounter) {
	counterMu.Lock()
	old := counters[key]
	counters[key] = usageCounter{old.quota + delta.quota, old.requests + delta.requests}
	counterMu.Unlock()
}

func FlushCounters(ctx context.Context) error {
	counterMu.Lock()
	pending := counters
	counters = make(map[counterKey]usageCounter)
	counterMu.Unlock()
	var first error
	for key, delta := range pending {
		db := DB.WithContext(ctx)
		var err error
		if key.channel {
			err = db.Model(&Channel{}).Where("id = ?", key.id).Update("used_quota", gorm.Expr("used_quota + ?", delta.quota)).Error
		} else {
			err = db.Model(&User{}).Where("id = ?", key.id).Updates(map[string]any{
				"used_quota": gorm.Expr("used_quota + ?", delta.quota), "request_count": gorm.Expr("request_count + ?", delta.requests),
			}).Error
		}
		if err != nil {
			addCounter(key, delta)
			if first == nil {
				first = err
			}
		}
	}
	if common.BatchUpdateEnabled {
		return errors.Join(first, flushChannelRuntime(ctx))
	}
	return first
}

func RecordExist(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return false, err
}

func shouldUpdateRedis(fromDB bool, err error) bool {
	return common.RedisEnabled && fromDB && err == nil
}
