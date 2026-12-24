package model

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

const groupTimedRatiosOptionKey = "group_ratio_setting.group_timed_ratios"

// Protected by OptionMapRWMutex so edits and clock transitions are observed in order.
var groupTimedRatioWatcher *ratio_setting.GroupTimedRatioWatcher

func StartGroupTimedRatioNotifications(jobs *common.Scheduler) {
	if !common.IsMasterNode {
		return
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if groupTimedRatioWatcher != nil {
		return
	}
	groupTimedRatioWatcher = &ratio_setting.GroupTimedRatioWatcher{}
	notifyGroupTimedRatioChangesLocked()
	jobs.Go(func() {
		for {
			// All supported schedules have minute precision in UTC+8.
			if !jobs.Wait(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute))) {
				return
			}
			common.OptionMapRWMutex.Lock()
			notifyGroupTimedRatioChangesLocked()
			common.OptionMapRWMutex.Unlock()
		}
	})
}

func notifyGroupTimedRatioChangesLocked() {
	if groupTimedRatioWatcher == nil {
		return
	}
	message := groupTimedRatioWatcher.ChangeMessage(time.Now(), setting.GetUserUsableGroupsCopy())
	setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventGroupRatio, message, "timed group ratio change notify")
}
