package service

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type SessionChannelOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type SessionRouteOption struct {
	// Empty means keep each session's concrete group and override as-is.
	Group    string                 `json:"group"`
	Channels []SessionChannelOption `json:"channels"`
}

func sessionOriginalGroups(s model.LockedRelaySession) map[string]bool {
	groups := map[string]bool{}
	if members, ok := ratio_setting.GetGroupCombinationMembers(s.RequestedGroup); ok {
		if GroupInUserUsableGroups(s.UserGroup, s.RequestedGroup) {
			for _, m := range ratio_setting.GroupCombinationMembersForModel(s.RequestedGroup, s.ModelName, members) {
				groups[m.Group] = true
			}
		}
	} else if GroupInUserUsableGroups(s.UserGroup, s.RequestedGroup) {
		groups[s.RequestedGroup] = true
	}
	return groups
}

// Intersect (group, channel) choices. Keeping each original group is also
// supported when one channel serves several different billing groups.
func RelaySessionRouteOptions(sessions []model.LockedRelaySession) ([]SessionRouteOption, error) {
	models := make([]string, 0, len(sessions)*2)
	for _, s := range sessions {
		models = append(models, s.ModelName, ratio_setting.FormatMatchingModelName(s.ModelName))
	}
	abilities, err := model.GetSessionChannelAbilities(models)
	if err != nil {
		return nil, err
	}
	settings := make(map[int]dto.ChannelOtherSettings)
	for _, a := range abilities {
		if _, ok := settings[a.ChannelID]; ok {
			continue
		}
		var v dto.ChannelOtherSettings
		if a.Settings != "" && common.UnmarshalJsonStr(a.Settings, &v) != nil {
			continue
		}
		settings[a.ChannelID] = v
	}
	type route struct {
		group   string
		channel int
	}
	var commonRoutes map[route]string
	for i, s := range sessions {
		allowed := GetUserUsableGroups(s.UserGroup)
		original := sessionOriginalGroups(s)
		normalized := ratio_setting.FormatMatchingModelName(s.ModelName)
		choices := make(map[route]string)
		for _, a := range abilities {
			if a.Model != s.ModelName && a.Model != normalized {
				continue
			}
			cfg, ok := settings[a.ChannelID]
			if !ok || cfg.IsUserDisabled(s.UserID) {
				continue
			}
			_, usable := allowed[a.Group]
			manual := usable && ratio_setting.ContainsGroupRatio(a.Group) && !ratio_setting.IsGroupCombination(a.Group) && a.Group != "auto" && !IsRuleAutoGroup(a.Group)
			if a.Group == s.LastGroup && (manual || original[a.Group]) {
				choices[route{"", a.ChannelID}] = a.Name
			}
			if manual || original[a.Group] {
				choices[route{a.Group, a.ChannelID}] = a.Name
			}
		}
		if i == 0 {
			commonRoutes = choices
			continue
		}
		for r := range commonRoutes {
			if _, ok := choices[r]; !ok {
				delete(commonRoutes, r)
			}
		}
	}
	byGroup := make(map[string][]SessionChannelOption)
	for r, name := range commonRoutes {
		byGroup[r.group] = append(byGroup[r.group], SessionChannelOption{ID: r.channel, Name: name})
	}
	result := make([]SessionRouteOption, 0, len(byGroup))
	for group, channels := range byGroup {
		sort.Slice(channels, func(i, j int) bool { return channels[i].ID < channels[j].ID })
		result = append(result, SessionRouteOption{Group: group, Channels: channels})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Group < result[j].Group })
	return result, nil
}

func SetRelaySessionChannels(sessions []model.LockedRelaySession, group string, channelID, adminID int) error {
	options, err := RelaySessionRouteOptions(sessions)
	if err != nil {
		return err
	}
	valid := slices.ContainsFunc(options, func(option SessionRouteOption) bool {
		return option.Group == group && slices.ContainsFunc(option.Channels, func(channel SessionChannelOption) bool {
			return channel.ID == channelID
		})
	})
	if !valid {
		return errors.New("目标渠道不可用，或不支持全部所选会话的分组、模型和用户")
	}
	changes := make([]model.RelaySessionChange, 0, len(sessions))
	for _, s := range sessions {
		change := model.RelaySessionChange{Before: s.RelaySession, ChannelID: channelID, Group: s.LastGroup, OverrideGroup: s.OverrideGroup}
		if group != "" {
			change.Group, change.OverrideGroup = group, group
			if sessionOriginalGroups(s)[group] {
				change.OverrideGroup = ""
			}
		}
		changes = append(changes, change)
	}
	if err := model.UpdateLockedRelaySessions(changes); err != nil {
		return err
	}
	for _, change := range changes {
		s := change.Before
		if change.ChannelID != s.LastChannelID || change.Group != s.LastGroup || change.OverrideGroup != s.OverrideGroup {
			model.RecordLogWithAdminInfo(s.UserID, model.LogTypeManage, fmt.Sprintf("管理员 #%d 修改会话 %s 的锁定渠道", adminID, s.ID), map[string]interface{}{
				"previous_group": s.LastGroup, "previous_channel": s.LastChannelID,
				"group": change.Group, "channel": change.ChannelID,
			})
		}
	}
	return nil
}
