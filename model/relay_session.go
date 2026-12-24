package model

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	RelaySessionIdleSeconds     int64 = 3600 // Active list and unclaimed sessions.
	RelaySessionLockIdleSeconds int64 = 24 * 3600
)

// RelaySession identifies a client conversation within one user's API key.
// Routing overrides are separate from activity fields so requests cannot undo an admin edit.
type RelaySession struct {
	ID                string `json:"id" gorm:"primaryKey;size:64"`
	UserID            int    `json:"user_id" gorm:"index:idx_relay_session_user_seen,priority:1"`
	Username          string `json:"username" gorm:"size:64"`
	DisplayName       string `json:"display_name,omitempty" gorm:"->;-:migration"`
	TokenID           int    `json:"token_id"`
	TokenName         string `json:"token_name" gorm:"size:255"`
	GroupRevision     int    `json:"-" gorm:"not null;default:0"`
	SessionKey        string `json:"session_key" gorm:"type:text"`
	Source            string `json:"source" gorm:"size:128"`
	ModelName         string `json:"model_name" gorm:"size:255"`
	RequestedGroup    string `json:"requested_group" gorm:"size:255"`
	LastGroup         string `json:"last_group" gorm:"size:255"`
	LastChannelID     int    `json:"-" gorm:"default:0"`
	ChannelID         int    `json:"channel_id,omitempty" gorm:"->;-:migration"`
	DisabledChannelID int    `json:"-" gorm:"-"` // expected previous lock during replacement
	ChannelStatus     int    `json:"channel_status,omitempty" gorm:"->;-:migration"`
	ChannelName       string `json:"channel_name,omitempty" gorm:"->;-:migration"`
	OverrideGroup     string `json:"override_group" gorm:"size:255;default:''"`
	CreatedAt         int64  `json:"created_at"`
	LastSeenAt        int64  `json:"last_seen_at" gorm:"index;index:idx_relay_session_user_seen,priority:2"`
}

// Use the same idle boundaries for routing, cleanup and the extended admin list.
func liveRelaySession(now int64) clause.Expr {
	return gorm.Expr("(relay_sessions.last_seen_at > ? OR (relay_sessions.last_channel_id > 0 AND relay_sessions.last_seen_at > ?))",
		now-RelaySessionIdleSeconds, now-RelaySessionLockIdleSeconds)
}

func TouchRelaySession(session *RelaySession) error {
	// A request authenticated before a key edit may arrive after the new
	// route has been claimed. Never move the revision or its activity back.
	revision := clause.Column{Table: "relay_sessions", Name: "group_revision"}
	incoming := session.GroupRevision
	accept := gorm.Expr("? <= ?", revision, incoming)
	restart := gorm.Expr("? < ? OR (? = ? AND NOT ?)", revision, incoming, revision, incoming, liveRelaySession(session.LastSeenAt))
	setIf := func(condition clause.Expr, column string, value any) clause.Assignment {
		return clause.Assignment{Column: clause.Column{Name: column}, Value: gorm.Expr(
			"CASE WHEN ? THEN ? ELSE ? END", condition, value, clause.Column{Table: "relay_sessions", Name: column})}
	}
	// MySQL evaluates assignments left to right. Keep the channel, activity
	// and revision unchanged until their last use as conditions.
	lastSeen := clause.Column{Table: "relay_sessions", Name: "last_seen_at"}
	updates := clause.Set{
		setIf(restart, "last_group", session.LastGroup),
		setIf(restart, "override_group", ""),
		setIf(restart, "created_at", session.CreatedAt),
		setIf(restart, "last_channel_id", 0),
		setIf(accept, "username", session.Username),
		setIf(accept, "token_name", session.TokenName),
		setIf(accept, "model_name", session.ModelName),
		setIf(accept, "requested_group", session.RequestedGroup),
		setIf(gorm.Expr("? AND ? < ?", accept, lastSeen, session.LastSeenAt), "last_seen_at", session.LastSeenAt),
		setIf(accept, "group_revision", incoming),
	}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: updates,
	}).Create(session).Error
}

// Subsequent turns on an open connection can extend only the same live
// session. They must not restore a previous route or recreate a deleted row.
func (session *RelaySession) RefreshActivity(at int64) error {
	return DB.Model(&RelaySession{}).
		Where("id = ? AND created_at = ? AND last_channel_id > 0 AND last_seen_at < ?", session.ID, session.CreatedAt, at).
		Where("group_revision = ?", session.GroupRevision).
		Where(liveRelaySession(at)).
		UpdateColumn("last_seen_at", at).Error
}

func GetActiveRelaySession(id string) (*RelaySession, error) {
	var session RelaySession
	err := DB.Where("id = ? AND last_seen_at > ?", id, time.Now().Unix()-RelaySessionIdleSeconds).
		First(&session).Error
	return &session, err
}

func GetRelaySessionForRouting(id string) (*RelaySession, error) {
	var session RelaySession
	err := DB.Select("relay_sessions.*, channels.status AS channel_status").
		Joins("LEFT JOIN channels ON channels.id = relay_sessions.last_channel_id").
		Where("relay_sessions.id = ?", id).Where(liveRelaySession(time.Now().Unix())).First(&session).Error
	if err != nil {
		return nil, err
	}
	if session.LastChannelID > 0 {
		switch session.ChannelStatus {
		case common.ChannelStatusEnabled:
		case common.ChannelStatusManuallyDisabled, common.ChannelStatusAutoDisabled:
			// Keep the old database lock until a new route actually wins admission.
			session.DisabledChannelID, session.LastChannelID = session.LastChannelID, 0
		default:
			return nil, errors.New("会话锁定的渠道不存在或状态未知，请联系管理员修改渠道")
		}
	}
	return &session, nil
}

func GetActiveRelaySessions(userID int, search string, offset, limit int) ([]RelaySession, int64, error) {
	return ListRelaySessions(userID, search, offset, limit, false)
}

func ListRelaySessions(userID int, search string, offset, limit int, includeLocked bool) ([]RelaySession, int64, error) {
	query := DB.Model(&RelaySession{})
	now := time.Now().Unix()
	if includeLocked && userID == 0 {
		query = query.Where(liveRelaySession(now))
	} else {
		query = query.Where("relay_sessions.last_seen_at > ?", now-RelaySessionIdleSeconds)
	}
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	} else {
		query = query.Joins("LEFT JOIN users ON users.id = relay_sessions.user_id AND users.deleted_at IS NULL").
			Joins("LEFT JOIN channels ON channels.id = relay_sessions.last_channel_id")
	}
	if search != "" {
		pattern := "%" + search + "%"
		match := DB.Where("session_key LIKE ? OR relay_sessions.username LIKE ? OR token_name LIKE ? OR model_name LIKE ? OR last_group LIKE ? OR override_group LIKE ?", pattern, pattern, pattern, pattern, pattern, pattern)
		if userID == 0 {
			match = match.Or("users.display_name LIKE ? OR channels.name LIKE ?", pattern, pattern)
			if id, err := strconv.Atoi(strings.TrimPrefix(search, "#")); err == nil && id > 0 {
				match = match.Or("relay_sessions.last_channel_id = ?", id)
			}
		}
		query = query.Where(match)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	sessions := make([]RelaySession, 0)
	if userID == 0 {
		query = query.Select("relay_sessions.*, users.display_name AS display_name, relay_sessions.last_channel_id AS channel_id, channels.name AS channel_name, channels.status AS channel_status")
	}
	err := query.Order("relay_sessions.last_seen_at DESC").Order("relay_sessions.id").Offset(offset).Limit(limit).Find(&sessions).Error
	return sessions, total, err
}

func UpdateRelaySessionGroup(id, group string) (bool, error) {
	result := DB.Model(&RelaySession{}).
		Where("id = ? AND last_seen_at > ? AND last_channel_id = 0", id, time.Now().Unix()-RelaySessionIdleSeconds).
		Update("override_group", group)
	// MySQL may report zero affected rows when the value is already identical.
	if result.Error == nil && result.RowsAffected == 0 {
		session, err := GetActiveRelaySession(id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return err == nil && session.LastChannelID == 0 && session.OverrideGroup == group, err
	}
	return result.RowsAffected > 0, result.Error
}

// Claim before queueing or dialing. Concurrent first requests must use the
// same winner even across nodes, before the success-based affinity cache exists.
func (session *RelaySession) ClaimRoute(group string, channelID int) error {
	if channelID <= 0 || group == "" {
		return errors.New("会话渠道或分组无效")
	}
	query := DB.Model(&RelaySession{}).Where("id = ? AND created_at = ? AND last_channel_id = ? AND override_group = ?", session.ID, session.CreatedAt, session.DisabledChannelID, session.OverrideGroup).
		Where("group_revision = ?", session.GroupRevision).
		Where(liveRelaySession(time.Now().Unix()))
	if session.DisabledChannelID > 0 {
		if session.DisabledChannelID == channelID {
			return errors.New("原渠道已禁用")
		}
		// Recheck both statuses at the same instant as the compare-and-swap.
		query = query.Where("EXISTS (?)", DB.Model(&Channel{}).Select("1").Where("id = ? AND status IN ?", session.DisabledChannelID, []int{common.ChannelStatusManuallyDisabled, common.ChannelStatusAutoDisabled})).
			Where("EXISTS (?)", DB.Model(&Channel{}).Select("1").Where("id = ? AND status = ?", channelID, common.ChannelStatusEnabled))
	}
	result := query.Updates(map[string]any{"last_group": group, "last_channel_id": channelID})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		session.LastGroup, session.LastChannelID = group, channelID
		return nil
	}
	stored, err := GetActiveRelaySession(session.ID)
	if err != nil {
		return err
	}
	if stored.CreatedAt != session.CreatedAt || stored.GroupRevision != session.GroupRevision ||
		stored.LastChannelID <= 0 || stored.LastChannelID == session.DisabledChannelID || stored.OverrideGroup != session.OverrideGroup {
		return errors.New("会话已变更，请重试")
	}
	session.LastGroup, session.LastChannelID = stored.LastGroup, stored.LastChannelID
	return nil
}

func DeleteExpiredRelaySessions() error {
	return DB.Where("NOT ?", liveRelaySession(time.Now().Unix())).
		Delete(&RelaySession{}).Error
}
