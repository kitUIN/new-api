package ratio_setting

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/types"
)

// GroupTimedRatioWatcher tracks public billing ratios. Its first observation
// establishes a baseline so restarting during a window does not announce it again.
// Callers must serialize observations with timed rule updates.
type GroupTimedRatioWatcher struct {
	active map[string]float64
}

func (w *GroupTimedRatioWatcher) ChangeMessage(now time.Time, enabledGroups map[string]string) string {
	// Include previously active groups so removing a live rule reports the restoration.
	groups := make(map[string]struct{}, len(w.active))
	for group := range w.active {
		groups[group] = struct{}{}
	}
	if c := groupRatioSetting.GroupTimedRatios; c != nil {
		c.mu.RLock()
		for group := range c.groups {
			groups[group] = struct{}{}
		}
		c.mu.RUnlock()
	}

	active := make(map[string]float64)
	var changes []GroupRatioChange
	details := make(map[string]string)
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		info := ResolveGroupRatioAt("", group, now)
		oldRatio, wasActive := w.active[group]
		if info.TimedRatio != nil {
			active[group] = info.GroupRatio
			if !wasActive {
				oldRatio = info.TimedRatio.OriginalRatio
			}
		} else if !wasActive {
			continue
		}
		if w.active == nil || oldRatio == info.GroupRatio {
			continue
		}
		changes = append(changes, GroupRatioChange{
			Type: GroupRatioChangeUpdated, Group: group, OldRatio: oldRatio, NewRatio: info.GroupRatio,
		})
		details[group] = timedRatioChangeDetail(wasActive, info.TimedRatio)
	}
	w.active = active
	if len(changes) == 0 {
		return ""
	}
	changes = AppendGroupCombinationRatioChanges(changes, GetGroupCombinationsCopy())
	changes = FilterGroupRatioChangesByEnabledGroups(changes, enabledGroups)
	if len(changes) == 0 {
		return ""
	}
	lines := FormatGroupRatioChangeLines(changes)
	for i, change := range changes {
		group := change.Group
		if change.CombinationMember != "" {
			group = change.CombinationMember
		}
		lines[i] += "（" + details[group] + "）"
	}
	return "分组限时倍率变动：\n" + strings.Join(lines, "\n")
}

func timedRatioChangeDetail(wasActive bool, current *types.GroupTimedRatioSnapshot) string {
	if current == nil {
		return "限时倍率结束，恢复常规倍率"
	}
	action := "限时倍率生效"
	if wasActive {
		action = "限时倍率切换"
	}
	const layout = "2006-01-02 15:04"
	detail := fmt.Sprintf("%s，北京时间 %s 至 %s", action,
		time.Unix(current.Start, 0).In(groupOpeningLocation).Format(layout),
		time.Unix(current.End, 0).In(groupOpeningLocation).Format(layout))
	if remark := strings.TrimSpace(current.Remark); remark != "" {
		detail += "，" + remark
	}
	return detail
}
