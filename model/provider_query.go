package model

import (
	"context"
	"errors"
	"reflect"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

var errProviderRevision = errors.New("provider revision conflict")
var ErrProviderChanged = errors.New("供应商配置或查询结果已变更，请重新查询")

func copyQueryResults(dst *dto.ChannelProviderSettings, src dto.ChannelProviderSettings) {
	dst.BalanceQuery.LastCheckTime = src.BalanceQuery.LastCheckTime
	dst.BalanceQuery.LastResult = src.BalanceQuery.LastResult
	dst.BalanceQuery.LastDailyResult = src.BalanceQuery.LastDailyResult
	dst.BalanceQuery.LastError = src.BalanceQuery.LastError
	dst.GroupQuery.LastCheckTime = src.GroupQuery.LastCheckTime
	dst.GroupQuery.LastResult = src.GroupQuery.LastResult
	dst.GroupQuery.LastError = src.GroupQuery.LastError
}

func (p *ChannelProvider) saveSettings(tx *gorm.DB, s dto.ChannelProviderSettings, fields map[string]any) error {
	raw, err := common.Marshal(s)
	if err != nil {
		return err
	}
	fields["settings"] = string(raw)
	fields["settings_revision"] = gorm.Expr("settings_revision + 1")
	res := tx.Model(&ChannelProvider{}).Where("id = ? AND settings_revision = ?", p.Id, p.SettingsRevision).Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrProviderChanged
	}
	p.Settings = string(raw)
	p.SettingsRevision++
	return nil
}

type ProviderQueryField uint8

const (
	ProviderBalance ProviderQueryField = iota
	ProviderGroups
	ProviderDaily
)

// Merge against the latest row after the network call. Only a conflict on an
// unrelated result may be retried. A credential/endpoint change invalidates
// the response, including any fresh tokens produced by the old login.
func SaveProviderQuery(ctx context.Context, base *ChannelProvider, field ProviderQueryField, next dto.ChannelProviderSettings) error {
	before, err := base.QuerySettings()
	if err != nil {
		return err
	}
	for range 4 {
		var current ChannelProvider
		err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.First(&current, base.Id).Error; err != nil {
				return err
			}
			s, err := current.QuerySettings()
			if err != nil {
				return err
			}
			expected := before
			copyQueryResults(&expected, s)
			if current.Status != base.Status || current.BaseURL != base.BaseURL || !reflect.DeepEqual(expected, s) {
				return ErrProviderChanged
			}
			current.UpdatedTime = common.GetTimestamp()
			fields := map[string]any{"updated_time": current.UpdatedTime}
			switch field {
			case ProviderBalance:
				old := before.BalanceQuery
				old.LastDailyResult = s.BalanceQuery.LastDailyResult
				if !reflect.DeepEqual(old, s.BalanceQuery) {
					return ErrProviderChanged
				}
				q := next.BalanceQuery
				s.BalanceQuery.LastCheckTime = q.LastCheckTime
				s.BalanceQuery.LastError = q.LastError
				if q.LastResult != nil && q.LastResult.IsValid && q.LastError == "" {
					s.BalanceQuery.LastResult = q.LastResult
					current.Balance = q.LastResult.Remaining
					current.BalanceUpdatedTime = q.LastCheckTime
					fields["balance"] = current.Balance
					fields["balance_updated_time"] = current.BalanceUpdatedTime
				}
			case ProviderGroups:
				if !reflect.DeepEqual(before.GroupQuery, s.GroupQuery) {
					return ErrProviderChanged
				}
				s.GroupQuery.LastCheckTime = next.GroupQuery.LastCheckTime
				s.GroupQuery.LastError = next.GroupQuery.LastError
				if s.GroupQuery.LastError == "" {
					s.GroupQuery.LastResult = next.GroupQuery.LastResult
				}
			case ProviderDaily:
				if !reflect.DeepEqual(before.BalanceQuery, s.BalanceQuery) {
					return ErrProviderChanged
				}
				s.BalanceQuery.LastDailyResult = next.BalanceQuery.LastDailyResult
			default:
				return errors.New("invalid provider query field")
			}
			if field != ProviderDaily {
				s.BalanceQuery.AccessToken, s.BalanceQuery.RefreshToken = next.BalanceQuery.AccessToken, next.BalanceQuery.RefreshToken
				s.GroupQuery.AccessToken, s.GroupQuery.RefreshToken = next.GroupQuery.AccessToken, next.GroupQuery.RefreshToken
			}
			err = current.saveSettings(tx, s, fields)
			if errors.Is(err, ErrProviderChanged) {
				return errProviderRevision
			}
			return err
		})
		if err == nil {
			*base = current
			return nil
		}
		if !errors.Is(err, errProviderRevision) {
			return err
		}
	}
	return ErrProviderChanged
}
func ProviderQuerySourceChannel(provider *ChannelProvider, sourceChannelID int) (*Channel, error) {
	if provider == nil {
		return nil, errors.New("供应商不存在")
	}
	if sourceChannelID > 0 {
		channel, err := GetChannelById(sourceChannelID, true)
		if err != nil {
			return nil, err
		}
		if channel.ProviderID != provider.Id {
			return nil, errors.New("查询源渠道不属于该供应商")
		}
		if channel.ChannelInfo.IsMultiKey {
			return nil, errors.New("多密钥渠道不支持作为供应商查询源")
		}
		return channel, nil
	}
	var channels []*Channel
	if err := DB.Where("provider_id = ? AND status = ?", provider.Id, common.ChannelStatusEnabled).Order("id asc").Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		if !channel.ChannelInfo.IsMultiKey {
			return channel, nil
		}
	}
	if err := DB.Where("provider_id = ?", provider.Id).Order("id asc").Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		if !channel.ChannelInfo.IsMultiKey {
			return channel, nil
		}
	}
	return nil, errors.New("供应商下没有可用的单密钥查询源渠道")
}
