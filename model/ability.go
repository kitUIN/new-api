package model

import (
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Group     string  `json:"group" gorm:"type:varchar(64);primaryKey;autoIncrement:false"`
	Model     string  `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool    `json:"enabled"`
	Priority  *int64  `json:"priority" gorm:"bigint;default:0;index"`
	Weight    uint    `json:"weight" gorm:"default:0;index"`
	Tag       *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType int  `json:"channel_type"`
	virtual     bool // Projected combination routes are not concrete member channels.
}

type EnabledGroupChannel struct {
	Group   string `json:"group"`
	Channel Channel
}

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	var abilities []AbilityWithChannel
	err := DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type").
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	if err != nil {
		return nil, err
	}
	// Virtual groups expose only member routes, even if old channel records
	// still carry the combination's name.
	combinations := ratio_setting.GetGroupCombinationsCopy()
	filtered := abilities[:0]
	for _, ability := range abilities {
		if members, configured := combinations[ability.Group]; configured && !ratio_setting.GroupCombinationHasOwnGroup(ability.Group, members) {
			continue
		}
		filtered = append(filtered, ability)
	}
	abilities = filtered
	combinationAbilities, err := getEnabledGroupCombinationAbilities(abilities)
	if err != nil {
		return nil, err
	}
	for i := range combinationAbilities {
		combinationAbilities[i].virtual = true
	}
	return append(abilities, combinationAbilities...), nil
}

func GetEnabledGroupChannels() ([]EnabledGroupChannel, error) {
	var rows []struct {
		Group     string
		ChannelId int
	}
	err := DB.Model(&Ability{}).
		Select(commonGroupCol+" as "+commonGroupCol+", channel_id").
		Where("enabled = ?", true).
		Group(commonGroupCol + ", channel_id").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []EnabledGroupChannel{}, nil
	}

	channelIDs := make([]int, 0, len(rows))
	seenChannelIDs := make(map[int]struct{})
	for _, row := range rows {
		if row.ChannelId <= 0 {
			continue
		}
		if _, ok := seenChannelIDs[row.ChannelId]; ok {
			continue
		}
		seenChannelIDs[row.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, row.ChannelId)
	}
	if len(channelIDs) == 0 {
		return []EnabledGroupChannel{}, nil
	}

	var channels []Channel
	if err := DB.Where("id IN ? AND status = ?", channelIDs, common.ChannelStatusEnabled).Find(&channels).Error; err != nil {
		return nil, err
	}
	channelByID := make(map[int]Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.Id] = channel
	}

	result := make([]EnabledGroupChannel, 0, len(rows))
	seenGroupChannels := make(map[string]struct{})
	for _, row := range rows {
		channel, ok := channelByID[row.ChannelId]
		if !ok {
			continue
		}
		key := row.Group + "|" + fmt.Sprintf("%d", row.ChannelId)
		if _, ok := seenGroupChannels[key]; ok {
			continue
		}
		seenGroupChannels[key] = struct{}{}
		result = append(result, EnabledGroupChannel{
			Group:   row.Group,
			Channel: channel,
		})
	}
	return result, nil
}

func GetEnabledChannelGroupSet() (map[string]bool, error) {
	var channels []Channel
	err := DB.Model(&Channel{}).
		Select(channelSatisfyGroupCol()).
		Where("status = ?", common.ChannelStatusEnabled).
		Find(&channels).Error
	if err != nil {
		return nil, err
	}

	groups := make(map[string]bool)
	for _, channel := range channels {
		for _, group := range strings.Split(channel.Group, ",") {
			group = strings.TrimSpace(group)
			if group != "" {
				groups[group] = true
			}
		}
	}
	for combinationGroup, members := range ratio_setting.GetGroupCombinationsCopy() {
		for _, member := range members {
			if groups[member.Group] {
				groups[combinationGroup] = true
				break
			}
		}
	}
	legacyCombinationAbilities, err := getEnabledGroupCombinationAbilities(nil)
	if err != nil {
		return nil, err
	}
	for _, ability := range legacyCombinationAbilities {
		groups[ability.Group] = true
	}
	return groups, nil
}

func GetGroupEnabledModels(group string) []string {
	if ratio_setting.IsGroupCombination(group) {
		return GetGroupCombinationEnabledModels(group)
	}
	models, err := concreteGroupModels(group)
	if err != nil {
		common.SysError("failed to list group models: " + err.Error())
	}
	return models
}

func concreteGroupModels(group string) ([]string, error) {
	models := make([]string, 0)
	err := DB.Model(&Ability{}).Where(channelSatisfyGroupCol()+" = ? AND enabled = ?", group, true).
		Distinct("model").Pluck("model", &models).Error
	return models, err
}

// GetEnabledModelsByGroup batches concrete groups. A virtual group's visible
// models still come from its member restrictions or legacy channel routes.
func GetEnabledModelsByGroup(groups []string) (map[string][]string, error) {
	result := make(map[string][]string, len(groups))
	concrete := make([]string, 0, len(groups))
	for _, group := range groups {
		if _, seen := result[group]; seen {
			continue
		}
		if ratio_setting.IsGroupCombination(group) {
			result[group] = GetGroupCombinationEnabledModels(group)
			continue
		}
		result[group] = []string{}
		concrete = append(concrete, group)
	}
	for batch := range slices.Chunk(concrete, 500) {
		if len(batch) == 1 {
			models, err := concreteGroupModels(batch[0])
			if err != nil {
				return nil, err
			}
			result[batch[0]] = models
			continue
		}
		var rows []struct{ Group, Model string }
		err := DB.Model(&Ability{}).Distinct("group", "model").
			Where(channelSatisfyGroupCol()+" IN ? AND enabled = ?", batch, true).
			Find(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.Group] = append(result[row.Group], row.Model)
		}
	}
	return result, nil
}

func GetEnabledModels() []string {
	var models []string
	// Find distinct models
	DB.Table("abilities").Where("enabled = ?", true).Distinct("model").Pluck("model", &models)
	return models
}

func GetAllEnableAbilities() []Ability {
	var abilities []Ability
	DB.Find(&abilities, "enabled = ?", true)
	return abilities
}

func getPriority(group string, model string, retry int) (int, error) {
	return getPriorityWithExclusions(group, model, retry, nil)
}

func abilityGroupColumn() string {
	if commonGroupCol != "" {
		return "abilities." + commonGroupCol
	}
	if common.UsingPostgreSQL {
		return `abilities."group"`
	}
	return "abilities.`group`"
}

func getPriorityWithExclusions(group string, model string, retry int, excludedChannelIDs []int) (int, error) {

	var priorities []int
	groupCol := abilityGroupColumn()
	query := DB.Model(&Ability{}).
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Select("DISTINCT(abilities.priority)").
		Where(groupCol+" = ? and abilities.model = ? and abilities.enabled = ? and channels.status = ?", group, model, true, common.ChannelStatusEnabled)
	if len(excludedChannelIDs) > 0 {
		query = query.Where("abilities.channel_id NOT IN ?", excludedChannelIDs)
	}
	err := query.
		Order("abilities.priority DESC").    // 按优先级降序排序
		Pluck("priority", &priorities).Error // Pluck用于将查询的结果直接扫描到一个切片中

	if err != nil {
		// 处理错误
		return 0, err
	}

	if len(priorities) == 0 {
		return 0, gorm.ErrRecordNotFound
	}

	// 确定要使用的优先级
	var priorityToUse int
	if retry >= len(priorities) {
		// 如果重试次数大于优先级数，则使用最小的优先级
		priorityToUse = priorities[len(priorities)-1]
	} else {
		priorityToUse = priorities[retry]
	}
	return priorityToUse, nil
}

func getChannelQuery(group string, model string, retry int) (*gorm.DB, error) {
	return getChannelQueryWithExclusions(group, model, retry, nil)
}

func getChannelQueryWithExclusions(group string, model string, retry int, excludedChannelIDs []int) (*gorm.DB, error) {
	groupCol := abilityGroupColumn()
	maxPrioritySubQuery := DB.Model(&Ability{}).
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Select("MAX(abilities.priority)").
		Where(groupCol+" = ? and abilities.model = ? and abilities.enabled = ? and channels.status = ?", group, model, true, common.ChannelStatusEnabled)
	if len(excludedChannelIDs) > 0 {
		maxPrioritySubQuery = maxPrioritySubQuery.Where("abilities.channel_id NOT IN ?", excludedChannelIDs)
	}
	channelQuery := DB.Model(&Ability{}).
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Where(groupCol+" = ? and abilities.model = ? and abilities.enabled = ? and channels.status = ? and abilities.priority = (?)", group, model, true, common.ChannelStatusEnabled, maxPrioritySubQuery)
	if len(excludedChannelIDs) > 0 {
		channelQuery = channelQuery.Where("abilities.channel_id NOT IN ?", excludedChannelIDs)
	}
	if retry != 0 {
		priority, err := getPriorityWithExclusions(group, model, retry, excludedChannelIDs)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Exhausting candidates after exclusions is normal during retries.
			return channelQuery.Where("1 = 0"), nil
		}
		if err != nil {
			return nil, err
		} else {
			channelQuery = DB.Model(&Ability{}).
				Joins("JOIN channels ON channels.id = abilities.channel_id").
				Where(groupCol+" = ? and abilities.model = ? and abilities.enabled = ? and channels.status = ? and abilities.priority = ?", group, model, true, common.ChannelStatusEnabled, priority)
			if len(excludedChannelIDs) > 0 {
				channelQuery = channelQuery.Where("abilities.channel_id NOT IN ?", excludedChannelIDs)
			}
		}
	}

	return channelQuery, nil
}

func GetChannel(group string, model string, retry int) (*Channel, error) {
	return GetChannelWithExclusions(group, model, retry, nil)
}

func GetChannelWithExclusions(group string, model string, retry int, excludedChannelIDs []int) (*Channel, error) {
	return getChannelWithTrace(group, model, retry, excludedChannelIDs, &ChannelRouteStep{}, rand.Intn)
}

func getChannelWithTrace(group, model string, retry int, excludedChannelIDs []int, step *ChannelRouteStep, intn func(int) int) (*Channel, error) {
	// Resolve the same model as the cache, before applying retry exclusions.
	if normalized := ratio_setting.FormatMatchingModelName(model); normalized != "" && normalized != model {
		var exact []int
		err := DB.Model(&Ability{}).Joins("JOIN channels ON channels.id = abilities.channel_id").
			Where(abilityGroupColumn()+" = ? AND abilities.model = ? AND abilities.enabled = ? AND channels.status = ?", group, model, true, common.ChannelStatusEnabled).
			Limit(1).Pluck("abilities.channel_id", &exact).Error
		if err != nil {
			return nil, err
		}
		if len(exact) == 0 {
			model = normalized
			step.MatchedModel = normalized
		}
	}
	query, err := getChannelQueryWithExclusions(group, model, retry, excludedChannelIDs)
	if err != nil {
		return nil, err
	}
	var abilities []Ability
	if err := query.Select("abilities.channel_id", "abilities.weight", "abilities.priority").Find(&abilities).Error; err != nil {
		return nil, err
	}
	if len(abilities) == 0 {
		return nil, nil
	}
	pool := make([]channelChoice, 0, len(abilities))
	for _, a := range abilities {
		pool = append(pool, channelChoice{ID: a.ChannelId, Weight: int(a.Weight)})
	}
	if priority := abilities[0].Priority; priority != nil {
		step.Priority = *priority
	}
	var channel Channel
	err = DB.First(&channel, "id = ?", drawChannel(pool, step, intn)).Error
	return &channel, err
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	models_ := strings.Split(channel.Models, ",")
	groups_ := channel.GetGroups()
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		for _, group := range groups_ {
			if strings.TrimSpace(group) == "" {
				continue
			}
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Priority:  common.GetPointer(channel.groupPriority(group)),
				Weight:    uint(channel.groupWeight(group)),
				Tag:       channel.Tag,
			}
			abilities = append(abilities, ability)
		}
	}
	if len(abilities) == 0 {
		return nil
	}
	// choose DB or provided tx
	useDB := DB
	if tx != nil {
		useDB = tx
	}
	for _, chunk := range lo.Chunk(abilities, 50) {
		err := useDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) DeleteAbilities() error {
	return DB.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	isNewTx := false
	// 如果没有传入事务，创建新的事务
	if tx == nil {
		tx = DB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		isNewTx = true
		defer func() {
			if r := recover(); r != nil {
				tx.Rollback()
			}
		}()
	}

	// First delete all abilities of this channel
	err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	if err := channel.AddAbilities(tx); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// 如果是新创建的事务，需要提交
	if isNewTx {
		return tx.Commit().Error
	}

	return nil
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return DB.Model(&Ability{}).Where("channel_id = ?", channelId).Select("enabled").Update("enabled", status).Error
}

func UpdateAbilityStatusByTag(tag string, status bool) error {
	return DB.Model(&Ability{}).Where("tag = ?", tag).Select("enabled").Update("enabled", status).Error
}

func UpdateAbilityByTag(tag string, newTag *string, priority *int64, weight *uint) error {
	ability := Ability{}
	if newTag != nil {
		ability.Tag = newTag
	}
	if priority != nil {
		ability.Priority = priority
	}
	if weight != nil {
		ability.Weight = *weight
	}
	return DB.Model(&Ability{}).Where("tag = ?", tag).Updates(ability).Error
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, errors.New("已经有一个修复任务在运行中，请稍后再试")
	}
	defer fixLock.Unlock()

	// truncate abilities table
	if common.UsingSQLite {
		err := DB.Exec("DELETE FROM abilities").Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Delete abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	} else {
		err := DB.Exec("TRUNCATE TABLE abilities").Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Truncate abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	}
	var channels []*Channel
	// Find all channels
	err := DB.Model(&Channel{}).Find(&channels).Error
	if err != nil {
		return 0, 0, err
	}
	if len(channels) == 0 {
		return 0, 0, nil
	}
	successCount := 0
	failCount := 0
	for _, chunk := range lo.Chunk(channels, 50) {
		ids := lo.Map(chunk, func(c *Channel, _ int) int { return c.Id })
		// Delete all abilities of this channel
		err = DB.Where("channel_id IN ?", ids).Delete(&Ability{}).Error
		if err != nil {
			common.SysLog(fmt.Sprintf("Delete abilities failed: %s", err.Error()))
			failCount += len(chunk)
			continue
		}
		// Then add new abilities
		for _, channel := range chunk {
			err = channel.AddAbilities(nil)
			if err != nil {
				common.SysLog(fmt.Sprintf("Add abilities for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
			} else {
				successCount++
			}
		}
	}
	InitChannelCache()
	return successCount, failCount, nil
}
