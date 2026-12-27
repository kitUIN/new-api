package model

import (
	"context"
	"errors"
	"time"
)

const MaxLogRefreshIDs = 1000

// GetLogsByIDs refreshes pinned rows even after newer logs move them off a page.
// A positive userID always restricts the result to that user's logs; zero is
// reserved for the admin-authenticated endpoint.
func GetLogsByIDs(userID int, ids []int) ([]*Log, error) {
	return RefreshUsageLogs(userID, ids, nil)
}

func RefreshUsageLogs(userID int, ids []int, live []string) ([]*Log, error) {
	if userID < 0 || len(ids)+len(live) == 0 || len(ids)+len(live) > MaxLogRefreshIDs {
		return nil, errors.New("invalid log refresh request")
	}
	for _, id := range ids {
		if id <= 0 {
			return nil, errors.New("invalid log ID")
		}
	}
	tx := LOG_DB.Where("id IN ?", ids)
	if len(live) > 0 {
		tx = LOG_DB.Where("(id IN ? OR lifecycle_id IN ?)", ids, live)
	}
	if userID > 0 {
		tx = tx.Where("user_id = ?", userID)
	}
	logs := make([]*Log, 0, len(ids))
	if err := tx.Order("id desc").Find(&logs).Error; err != nil {
		return nil, err
	}
	if len(live) > 0 {
		pins := make(map[string]bool, len(live))
		for _, id := range live {
			pins[id] = true
		}
		for _, log := range logs {
			if log.LifecycleID != nil && pins[*log.LifecycleID] {
				log.pinLiveID(*log.LifecycleID)
				delete(pins, *log.LifecycleID)
			}
		}
		if redisRelays() && len(pins) > 0 {
			pending := make([]string, 0, len(pins))
			for id := range pins {
				pending = append(pending, id)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			rows, err := fetchLiveRows(ctx, userID, pending)
			if err != nil {
				return nil, err
			}
			logs = append(logs, rows...)
		}
	}
	if userID == 0 {
		if err := fillAdminLogDetails(logs); err != nil {
			return nil, err
		}
	} else {
		hideAdminChannelDetails(logs)
	}
	if err := fillLogUserProfiles(logs); err != nil {
		return nil, err
	}
	return logs, nil
}
