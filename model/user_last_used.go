package model

import (
	"context"

	"gorm.io/gorm"
)

// Read committed usage, including late settlements and requests made while
// logging was disabled. Only positive request counts represent new activity.
func refreshUserLastUsed(ctx context.Context) error {
	if err := FlushUsage(ctx); err != nil {
		return err
	}
	db := DB.WithContext(ctx)
	// Both tables have a (user_id, created_at) index. Look up just the newest
	// matching row per user. Older installations may only have hourly data.
	newest := func(source any) *gorm.DB {
		return db.Model(source).Select("created_at").
			Where("user_id = users.id AND created_at > users.last_used_at AND count > 0").
			Order("created_at DESC").Limit(1)
	}
	// A late settlement may add second-level detail for a request older
	// than the user's last legacy bucket. Keep the newer of the two.
	greatest := "GREATEST"
	if db.Dialector.Name() == "sqlite" {
		greatest = "MAX"
	}
	latest := gorm.Expr(greatest+"(COALESCE((?), users.last_used_at), COALESCE((?), users.last_used_at))",
		newest(&usageSecond{}), newest(&QuotaData{}))
	var changed []User
	return db.Unscoped().Select("id").Where("last_used_at < ?", latest).
		FindInBatches(&changed, 250, func(_ *gorm.DB, _ int) error {
			ids := make([]int, len(changed))
			for i, user := range changed {
				ids[i] = user.Id
			}
			// LastUsedAt is read-only on User. Recheck the timestamp in the
			// update so overlapping restarts cannot overwrite a newer value.
			return db.Table("users").Where("id IN ?", ids).UpdateColumn("last_used_at", latest).Error
		}).Error
}
