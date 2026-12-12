package model

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GroupBoundChannel struct {
	Id        int                  `json:"id"`
	Name      string               `json:"name"`
	Status    int                  `json:"status"`
	Models    []string             `json:"models"`
	Overrides GroupChannelOverride `json:"overrides"`
}

// The option values are placeholders, not overrides to write back on save.
type GroupChannelOption struct {
	GroupBoundChannel
	Priority         int64 `json:"priority"`
	Weight           int   `json:"weight"`
	ConcurrencyLimit int   `json:"concurrency_limit"`
}

// GetGroupChannelOptions includes unassigned channels and never returns keys.
func GetGroupChannelOptions() ([]GroupChannelOption, error) {
	var channels []Channel
	if err := DB.Select("id", "name", "status", "models", "priority", "weight", "concurrency_limit").Order("id ASC").Find(&channels).Error; err != nil {
		return nil, err
	}
	options := make([]GroupChannelOption, 0, len(channels))
	for _, channel := range channels {
		_, _, limit := setting.RelayConcurrencyLimits("", 0, channel.Id)
		if channel.ConcurrencyLimit != nil && *channel.ConcurrencyLimit >= 0 {
			limit = *channel.ConcurrencyLimit
		}
		options = append(options, GroupChannelOption{
			GroupBoundChannel: GroupBoundChannel{Id: channel.Id, Name: channel.Name, Status: channel.Status, Models: channel.GetModels()},
			Priority:          channel.GetPriority(), Weight: channel.GetWeight(), ConcurrencyLimit: limit,
		})
	}
	return options, nil
}

// SetGroupChannels changes only this group's membership, atomically with routing abilities.
func SetGroupChannels(group string, channelIDs []int) error {
	return SetGroupChannelBindings(group, channelIDs, nil)
}

// A nil override map preserves settings on retained bindings for older clients.
// An explicit map replaces this group's settings, so clearing a field restores inheritance.
func SetGroupChannelBindings(group string, channelIDs []int, overrides map[int]GroupChannelOverride) error {
	group = strings.TrimSpace(group)
	if group == "" || strings.Contains(group, ",") {
		return fmt.Errorf("invalid group name")
	}
	selected := make(map[int]bool, len(channelIDs))
	for _, id := range channelIDs {
		if id <= 0 {
			return fmt.Errorf("invalid channel ID")
		}
		selected[id] = true
	}
	for id, o := range overrides {
		if !selected[id] || (o.Priority != nil && (*o.Priority < -2147483648 || *o.Priority > 2147483647)) ||
			(o.Weight != nil && *o.Weight > 100000000) ||
			(o.ConcurrencyLimit != nil && (*o.ConcurrencyLimit < 0 || *o.ConcurrencyLimit > 100000000)) {
			return fmt.Errorf("invalid group override for channel %d", id)
		}
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var channels []Channel
		query := tx.Select("id", "Group", "group_overrides", "status", "models", "priority", "weight", "tag").Order("id ASC")
		if DB.Dialector.Name() != "sqlite" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.Find(&channels).Error; err != nil {
			return err
		}
		found := make(map[int]bool, len(channels))
		for _, channel := range channels {
			found[channel.Id] = true
		}
		for id := range selected {
			if !found[id] {
				return fmt.Errorf("channel %d does not exist", id)
			}
		}
		for _, channel := range channels {
			groups := make([]string, 0)
			hasGroup := false
			for _, existing := range channel.GetGroups() {
				if existing == group {
					hasGroup = true
				} else if existing != "" {
					groups = append(groups, existing)
				}
			}
			keep := selected[channel.Id]
			current := channel.GroupOverrides[group]
			next := overrides[channel.Id]
			if keep && hasGroup && overrides == nil {
				next = current
			}
			if hasGroup == keep && reflect.DeepEqual(current, next) {
				continue
			}
			if hasGroup != keep {
				if keep {
					groups = append(groups, group)
				}
				channel.Group = strings.Join(groups, ",")
			}
			if next == (GroupChannelOverride{}) {
				delete(channel.GroupOverrides, group)
			} else {
				if channel.GroupOverrides == nil {
					channel.GroupOverrides = make(GroupChannelOverrides)
				}
				channel.GroupOverrides[group] = next
			}
			if err := tx.Model(&Channel{}).Where("id = ?", channel.Id).Updates(map[string]any{
				"group": channel.Group, "group_overrides": channel.GroupOverrides,
			}).Error; err != nil {
				return err
			}
			if err := channel.UpdateAbilities(tx); err != nil {
				return err
			}
		}
		return nil
	})
}

func GetChannelGroupBindings() (map[string][]GroupBoundChannel, error) {
	var channels []Channel
	err := DB.Model(&Channel{}).
		Select("id", "name", "status", "models", "Group", "group_overrides").
		Order("id ASC").
		Find(&channels).Error
	if err != nil {
		return nil, err
	}

	bindings := make(map[string][]GroupBoundChannel)
	for _, channel := range channels {
		seenGroups := make(map[string]struct{})
		for _, group := range channel.GetGroups() {
			group = strings.TrimSpace(group)
			if group == "" {
				continue
			}
			if _, ok := seenGroups[group]; ok {
				continue
			}
			seenGroups[group] = struct{}{}
			bindings[group] = append(bindings[group], GroupBoundChannel{
				Id:        channel.Id,
				Name:      channel.Name,
				Status:    channel.Status,
				Models:    channel.GetModels(),
				Overrides: channel.GroupOverrides[group],
			})
		}
	}

	return bindings, nil
}
