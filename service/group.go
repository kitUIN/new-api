package service

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
)

type UserUsableGroupInfo struct {
	Name               string                         `json:"name"`
	Label              string                         `json:"label"`
	Ratio              interface{}                    `json:"ratio"`
	TimedRatio         *types.GroupTimedRatioSnapshot `json:"timed_ratio,omitempty"`
	Desc               string                         `json:"desc"`
	Models             []string                       `json:"models,omitempty"`
	IsAutoGroup        bool                           `json:"is_auto_group"`
	IsCombination      bool                           `json:"is_combination_group,omitempty"`
	AutoGroupType      string                         `json:"auto_group_type,omitempty"`
	RatioRange         *RuleAutoGroupRatioRange       `json:"ratio_range,omitempty"`
	CombinationMembers []GroupCombinationMemberInfo   `json:"combination_members,omitempty"`
}

type GroupCombinationMemberInfo struct {
	Group      string                         `json:"group"`
	Ratio      float64                        `json:"ratio"`
	TimedRatio *types.GroupTimedRatioSnapshot `json:"timed_ratio,omitempty"`
}

// GetUserSelectableGroups applies explicit group rules without the account-group
// fallback used for routing. A selection rule can outlive the group's ratio.
func GetUserSelectableGroups(userGroup string) map[string]string {
	groupsCopy := setting.GetUserUsableGroupsCopy()
	if userGroup != "" {
		specialSettings, b := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.Get(userGroup)
		if b {
			// 处理特殊可用分组
			for specialGroup, desc := range specialSettings {
				if strings.HasPrefix(specialGroup, "-:") {
					// 移除分组
					groupToRemove := strings.TrimPrefix(specialGroup, "-:")
					delete(groupsCopy, groupToRemove)
				} else if strings.HasPrefix(specialGroup, "+:") {
					// 添加分组
					groupToAdd := strings.TrimPrefix(specialGroup, "+:")
					groupsCopy[groupToAdd] = desc
				} else {
					// 直接添加分组
					groupsCopy[specialGroup] = desc
				}
			}
		}
	}
	return groupsCopy
}

func GetUserUsableGroups(userGroup string) map[string]string {
	groupsCopy := GetUserSelectableGroups(userGroup)
	if _, ok := groupsCopy[userGroup]; userGroup != "" && !ok {
		groupsCopy[userGroup] = "用户分组"
	}
	return groupsCopy
}

func GetSortedUserUsableGroupInfos(userGroup string) ([]UserUsableGroupInfo, error) {
	userUsableGroups := GetUserUsableGroups(userGroup)
	groupRatios := ratio_setting.GetGroupRatioCopy()
	enabledChannelGroups, err := model.GetEnabledChannelGroupSet()
	if err != nil {
		return nil, err
	}

	groups := make([]UserUsableGroupInfo, 0, len(groupRatios)+1)
	for groupName := range groupRatios {
		// Virtual rule groups are appended below only when enabled and usable.
		if IsRuleAutoGroup(groupName) {
			continue
		}
		desc, ok := userUsableGroups[groupName]
		if !ok || !enabledChannelGroups[groupName] {
			continue
		}
		ratio, ratioRange := getGroupCombinationRatio(userGroup, groupName)
		var timedRatio *types.GroupTimedRatioSnapshot
		var combinationMembers []GroupCombinationMemberInfo
		if ratio_setting.IsGroupCombination(groupName) {
			desc = setting.GetUsableGroupDescription(groupName)
			members, _ := ratio_setting.GetGroupCombinationMembers(groupName)
			for _, member := range members {
				info := GetUserGroupRatioInfo(userGroup, member.Group)
				combinationMembers = append(combinationMembers, GroupCombinationMemberInfo{
					Group:      member.Group,
					Ratio:      info.GroupRatio,
					TimedRatio: info.TimedRatio,
				})
			}
		} else {
			timedRatio = GetUserGroupRatioInfo(userGroup, groupName).TimedRatio
		}
		groups = append(groups, UserUsableGroupInfo{
			Name:               groupName,
			Label:              groupName,
			Ratio:              ratio,
			TimedRatio:         timedRatio,
			Desc:               desc,
			IsCombination:      ratio_setting.IsGroupCombination(groupName),
			RatioRange:         ratioRange,
			CombinationMembers: combinationMembers,
		})
	}

	sort.SliceStable(groups, func(i, j int) bool {
		leftRatio, leftOk := groups[i].Ratio.(float64)
		rightRatio, rightOk := groups[j].Ratio.(float64)
		if leftOk && rightOk && leftRatio != rightRatio {
			return leftRatio < rightRatio
		}
		return groups[i].Name < groups[j].Name
	})

	if _, ok := userUsableGroups["auto"]; ok && len(groups) > 0 {
		groups = append(groups, UserUsableGroupInfo{
			Name:        "auto",
			Label:       "auto",
			Ratio:       "自动",
			Desc:        setting.GetUsableGroupDescription("auto"),
			IsAutoGroup: true,
		})
	}

	for _, info := range GetRuleAutoGroupInfosForUser(userGroup, enabledChannelGroups) {
		ratioDisplay := ""
		if info.RatioRange != nil {
			ratioDisplay = info.RatioRange.Display
		}
		groups = append(groups, UserUsableGroupInfo{
			Name:          info.Name,
			Label:         info.Label,
			Ratio:         ratioDisplay,
			Desc:          info.Description,
			IsAutoGroup:   true,
			AutoGroupType: info.AutoGroupType,
			RatioRange:    info.RatioRange,
		})
	}

	return groups, nil
}

func UserUsableGroupInfosToMap(groups []UserUsableGroupInfo) map[string]map[string]interface{} {
	usableGroups := make(map[string]map[string]interface{}, len(groups))
	for _, group := range groups {
		groupInfo := map[string]interface{}{
			"label":                group.Label,
			"ratio":                group.Ratio,
			"desc":                 group.Desc,
			"is_auto_group":        group.IsAutoGroup,
			"is_combination_group": group.IsCombination,
			"auto_group_type":      group.AutoGroupType,
			"ratio_range":          group.RatioRange,
		}
		if group.Models != nil {
			groupInfo["models"] = group.Models
		}
		if group.TimedRatio != nil {
			groupInfo["timed_ratio"] = group.TimedRatio
		}
		if len(group.CombinationMembers) > 0 {
			groupInfo["combination_members"] = group.CombinationMembers
		}
		usableGroups[group.Name] = groupInfo
	}
	return usableGroups
}

func GroupInUserUsableGroups(userGroup, groupName string) bool {
	if IsRuleAutoGroup(groupName) {
		return len(GetRuleAutoGroupCandidates(userGroup, groupName)) > 0
	}
	_, ok := GetUserUsableGroups(userGroup)[groupName]
	return ok
}

// GetUserGroupModels lists models routable through the selected group,
// including the eligible members of automatic and combination groups.
func GetUserGroupModels(userGroup, group string) []string {
	groups := []string{group}
	if group == "auto" {
		groups = GetUserAutoGroup(userGroup)
	} else if IsRuleAutoGroup(group) {
		groups = GetRuleAutoGroupCandidates(userGroup, group)
	}
	models, err := GetGroupModelUnion(groups)
	if err != nil {
		common.SysError("failed to list group models: " + err.Error())
		return []string{}
	}
	return models
}

// GetGroupModelUnion expects the caller to supply only accessible groups.
func GetGroupModelUnion(groups []string) ([]string, error) {
	byGroup, err := model.GetEnabledModelsByGroup(groups)
	if err != nil {
		return nil, err
	}
	if len(groups) == 1 {
		models := byGroup[groups[0]]
		sort.Strings(models)
		return models, nil
	}
	models := make([]string, 0)
	seen := make(map[string]bool)
	for _, candidate := range groups {
		for _, name := range byGroup[candidate] {
			if !seen[name] {
				seen[name] = true
				models = append(models, name)
			}
		}
	}
	sort.Strings(models)
	return models, nil
}

// GetUserAutoGroup 根据用户分组获取自动分组设置
func GetUserAutoGroup(userGroup string) []string {
	groups := GetUserUsableGroups(userGroup)
	autoGroups := make([]string, 0)
	for _, group := range setting.GetAutoGroups() {
		if group == "auto" || IsRuleAutoGroup(group) || ratio_setting.IsGroupCombination(group) || !ratio_setting.ContainsGroupRatio(group) {
			continue
		}
		if _, ok := groups[group]; ok {
			autoGroups = append(autoGroups, group)
		}
	}
	if setting.GetAutoGroupOrderType() == setting.AutoGroupOrderTypeRatioAsc {
		sortRuleAutoGroupCandidates(autoGroups, userGroup)
	}
	return autoGroups
}

// GetUserGroupRatio 获取用户使用某个分组的倍率
// userGroup 用户分组
// group 需要获取倍率的分组
func GetUserGroupRatio(userGroup, group string) float64 {
	return GetUserGroupRatioInfo(userGroup, group).GroupRatio
}

// GetUserGroupRatioInfo 返回当前生效的分组倍率及命中的限时倍率窗口
func GetUserGroupRatioInfo(userGroup, group string) types.GroupRatioInfo {
	return ratio_setting.ResolveGroupRatioAt(userGroup, group, time.Now())
}

func getGroupCombinationRatio(userGroup, group string) (interface{}, *RuleAutoGroupRatioRange) {
	members, configured := ratio_setting.GetGroupCombinationMembers(group)
	if !configured || len(members) == 0 {
		return GetUserGroupRatio(userGroup, group), nil
	}

	minRatio := GetUserGroupRatio(userGroup, members[0].Group)
	maxRatio := minRatio
	for _, member := range members[1:] {
		ratio := GetUserGroupRatio(userGroup, member.Group)
		if ratio < minRatio {
			minRatio = ratio
		}
		if ratio > maxRatio {
			maxRatio = ratio
		}
	}
	if minRatio == maxRatio {
		return minRatio, nil
	}
	ratioRange := &RuleAutoGroupRatioRange{
		Min:          minRatio,
		Max:          maxRatio,
		MinInclusive: true,
		MaxInclusive: true,
		Display:      formatRuleAutoGroupRatioRange(minRatio, maxRatio),
	}
	return ratioRange.Display, ratioRange
}

// TokenRouteEntry validates the entry policy for a request-local token copy.
// It does not choose a member or update cross-request state.
func TokenRouteEntry(token *model.Token, userGroup string, specified bool) (string, error) {
	switch {
	case token.ModelGroupCombinationEnabled:
		if err := normalizeTokenModelGroupCombination(token, userGroup, true); err != nil {
			return "", err
		}
	case token.SessionGroupFailoverEnabled && !specified:
		group, err := AccessibleFailoverGroup(token, userGroup)
		if err != nil {
			return "", err
		}
		token.Group = group
	case token.Group == "":
		return userGroup, nil
	case !GroupInUserUsableGroups(userGroup, token.Group):
		return "", fmt.Errorf("无权访问 %s 分组", token.Group)
	case token.Group != "auto" && !IsRuleAutoGroup(token.Group) && !ratio_setting.ContainsGroupRatio(token.Group):
		return "", fmt.Errorf("分组 %s 已被弃用", token.Group)
	}
	return token.Group, nil
}

func RouteRateLimitGroup(d routing.RouteDecision) string {
	if _, _, ok := setting.GetGroupRateLimit(d.ActualGroup); !ok && (d.Combination != "" || d.Selector == "auto" || IsRuleAutoGroup(d.Selector)) {
		return d.Selector
	}
	return d.ActualGroup
}
