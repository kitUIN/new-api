package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

func IsChannelEnabledForGroupModel(group string, modelName string, channelID int) bool {
	if group == "" || modelName == "" || channelID <= 0 {
		return false
	}
	if ratio_setting.IsGroupCombination(group) {
		return IsGroupCombinationChannelAvailable(group, modelName, channelID)
	}
	return isChannelEnabledForConcreteGroupModel(group, modelName, channelID)
}

func isChannelEnabledForConcreteGroupModel(group string, modelName string, channelID int) bool {
	if !common.MemoryCacheEnabled {
		return channelID > 0 && hasEnabledAbility(group, modelName, channelID)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return false
	}

	if isChannelIDInList(group2model2channels[group][modelName], channelID) {
		return true
	}
	normalized := ratio_setting.FormatMatchingModelName(modelName)
	if normalized != "" && normalized != modelName {
		return isChannelIDInList(group2model2channels[group][normalized], channelID)
	}
	return false
}

func IsChannelEnabledForConcreteGroupModel(group string, modelName string, channelID int) bool {
	if group == "" || modelName == "" || channelID <= 0 {
		return false
	}
	return isChannelEnabledForConcreteGroupModel(group, modelName, channelID)
}

func IsChannelEnabledForAnyGroupModel(groups []string, modelName string, channelID int) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if IsChannelEnabledForGroupModel(g, modelName, channelID) {
			return true
		}
	}
	return false
}

func channelSatisfyGroupCol() string {
	if commonGroupCol != "" {
		return commonGroupCol
	}
	if common.UsingPostgreSQL {
		return `"group"`
	}
	return "`group`"
}

func HasAvailableChannelForGroupModel(group string, modelName string) bool {
	if group == "" || modelName == "" {
		return false
	}
	if ratio_setting.IsGroupCombination(group) {
		return IsGroupCombinationModelAvailable(group, modelName)
	}
	return hasAvailableChannelForConcreteGroupModel(group, modelName)
}

func HasAvailableChannelForConcreteGroupModel(group, modelName string) bool {
	return hasAvailableChannelForConcreteGroupModel(group, modelName)
}

func hasAvailableChannelForConcreteGroupModel(group string, modelName string) bool {
	if !common.MemoryCacheEnabled {
		return hasEnabledAbility(group, modelName, 0)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return false
	}

	if len(group2model2channels[group][modelName]) > 0 {
		return true
	}
	normalized := ratio_setting.FormatMatchingModelName(modelName)
	return normalized != "" && normalized != modelName && len(group2model2channels[group][normalized]) > 0
}

// An availability probe only needs one match. Exact and normalized names
// are alternatives here; the draw still gives exact names precedence.
func hasEnabledAbility(group, modelName string, channelID int) bool {
	query := DB.Model(&Ability{}).Where(channelSatisfyGroupCol()+" = ? AND enabled = ?", group, true)
	if channelID > 0 {
		query = query.Where("channel_id = ?", channelID)
	}
	if normalized := ratio_setting.FormatMatchingModelName(modelName); normalized != "" && normalized != modelName {
		query = query.Where("model IN ?", []string{modelName, normalized})
	} else {
		query = query.Where("model = ?", modelName)
	}
	var ids []int
	return query.Limit(1).Pluck("channel_id", &ids).Error == nil && len(ids) > 0
}

func isChannelIDInList(list []int, channelID int) bool {
	for _, id := range list {
		if id == channelID {
			return true
		}
	}
	return false
}
