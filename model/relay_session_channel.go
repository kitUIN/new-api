package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Compare the route the administrator saw, not last_seen_at. Ordinary traffic
// keeps moving that timestamp while the dialog is open.
type RelaySessionSelection struct {
	ID            string `json:"id"`
	CreatedAt     int64  `json:"created_at"`
	ChannelID     int    `json:"channel_id"`
	Group         string `json:"last_group"`
	OverrideGroup string `json:"override_group"`
	ModelName     string `json:"model_name"`
}

type LockedRelaySession struct {
	RelaySession
	UserGroup string
}

var errSessionChanged = errors.New("会话或锁定渠道已变更，请刷新后重试")

func GetLockedRelaySessions(selection []RelaySessionSelection) ([]LockedRelaySession, error) {
	if len(selection) == 0 || len(selection) > 100 {
		return nil, errors.New("请选择 1 至 100 个已锁定的会话")
	}
	ids := make([]string, 0, len(selection))
	expected := make(map[string]RelaySessionSelection, len(selection))
	for _, item := range selection {
		if item.ID == "" || item.ChannelID <= 0 || expected[item.ID].ID != "" {
			return nil, errors.New("会话参数无效或重复")
		}
		ids = append(ids, item.ID)
		expected[item.ID] = item
	}
	var rows []LockedRelaySession
	err := DB.Model(&RelaySession{}).
		Select("relay_sessions.*, users."+channelSatisfyGroupCol()+" AS user_group").
		Joins("JOIN users ON users.id = relay_sessions.user_id AND users.deleted_at IS NULL").
		Where("relay_sessions.id IN ? AND relay_sessions.last_channel_id > 0", ids).
		Where(liveRelaySession(time.Now().Unix())).
		Order("relay_sessions.id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, errSessionChanged
	}
	for _, row := range rows {
		e := expected[row.ID]
		// The same ID may have been claimed again since the dialog opened.
		if e.CreatedAt != 0 && e.CreatedAt != row.CreatedAt {
			return nil, errSessionChanged
		}
		if e.ChannelID != row.LastChannelID || e.Group != row.LastGroup || e.OverrideGroup != row.OverrideGroup || e.ModelName != row.ModelName {
			return nil, errSessionChanged
		}
	}
	return rows, nil
}

type SessionChannelAbility struct {
	Group     string
	Model     string
	ChannelID int
	Name      string
	Settings  string
}

// Read concrete abilities in one query, without loading channel credentials.
func GetSessionChannelAbilities(models []string) ([]SessionChannelAbility, error) {
	var rows []SessionChannelAbility
	err := DB.Model(&Ability{}).
		Select("abilities."+channelSatisfyGroupCol()+", abilities.model, abilities.channel_id, channels.name, channels.settings").
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Where("abilities.enabled = ? AND channels.status = ? AND abilities.model IN ?", true, common.ChannelStatusEnabled, models).
		Scan(&rows).Error
	return rows, err
}

type RelaySessionChange struct {
	Before        RelaySession
	Group         string
	OverrideGroup string
	ChannelID     int
}

// Changes arrive in session ID order to keep lock acquisition deterministic.
func UpdateLockedRelaySessions(changes []RelaySessionChange) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, change := range changes {
			s := change.Before
			if change.ChannelID <= 0 || s.LastChannelID <= 0 || change.Group == "" {
				return errSessionChanged
			}
			q := tx.Model(&RelaySession{}).Where("id = ? AND last_channel_id = ? AND last_group = ? AND override_group = ? AND model_name = ? AND requested_group = ?",
				s.ID, s.LastChannelID, s.LastGroup, s.OverrideGroup, s.ModelName, s.RequestedGroup).
				Where("created_at = ? AND group_revision = ?", s.CreatedAt, s.GroupRevision).Where(liveRelaySession(time.Now().Unix()))
			// Check availability again at write time. A channel can be disabled
			// after the options were read, including during a batch.
			q = q.Where("EXISTS (?)", tx.Model(&Channel{}).Select("1").Where("id = ? AND status = ?", change.ChannelID, common.ChannelStatusEnabled))
			// MySQL reports no changed rows for an identical assignment.
			if s.LastChannelID == change.ChannelID && s.LastGroup == change.Group && s.OverrideGroup == change.OverrideGroup {
				var count int64
				if err := q.Count(&count).Error; err != nil {
					return err
				}
				if count != 1 {
					return errSessionChanged
				}
				continue
			}
			result := q.Updates(map[string]any{"last_group": change.Group, "last_channel_id": change.ChannelID, "override_group": change.OverrideGroup})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errSessionChanged
			}
		}
		return nil
	})
}
