package model

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only the display address (without userinfo) is returned to administrators.
type UpstreamProxy struct {
	ID            int    `json:"id"`
	Name          string `json:"name" gorm:"size:128;not null"`
	Enabled       bool   `json:"enabled" gorm:"not null;default:true"`
	Endpoint      string `json:"endpoint" gorm:"size:512;not null"`
	Authenticated bool   `json:"authenticated"`
	Secret        string `json:"-" gorm:"type:text;not null"`
	Accounts      int64  `json:"accounts" gorm:"-"`
}

func ListUpstreamProxies() ([]UpstreamProxy, error) {
	proxies := []UpstreamProxy{}
	if err := DB.Omit("secret").Order("id DESC").Find(&proxies).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		ProxyID int
		Total   int64
	}
	if err := DB.Model(&OpenAIAccount{}).Select("proxy_id, COUNT(*) AS total").Where("proxy_id > 0").Group("proxy_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]int64, len(counts))
	for _, count := range counts {
		byID[count.ProxyID] = count.Total
	}
	for i := range proxies {
		proxies[i].Accounts = byID[proxies[i].ID]
	}
	return proxies, nil
}

func GetUpstreamProxy(id int) (*UpstreamProxy, error) {
	var p UpstreamProxy
	if err := DB.First(&p, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func AddUpstreamProxies(proxies []UpstreamProxy) error {
	return DB.Transaction(func(tx *gorm.DB) error { return tx.CreateInBatches(&proxies, 50).Error })
}

func UpdateUpstreamProxy(p UpstreamProxy) error {
	updates := map[string]any{"name": p.Name}
	if p.Secret != "" {
		updates["endpoint"], updates["authenticated"], updates["secret"] = p.Endpoint, p.Authenticated, p.Secret
	}
	return updateUpstreamProxy(p.ID, updates)
}

func SetUpstreamProxyEnabled(id int, enabled bool) error {
	return updateUpstreamProxy(id, map[string]any{"enabled": enabled})
}

func updateUpstreamProxy(id int, updates map[string]any) error {
	result := DB.Model(&UpstreamProxy{}).Where("id = ?", id).Updates(updates)
	if result.Error == nil && result.RowsAffected == 0 {
		// An unchanged update can report zero affected rows on MySQL.
		_, err := GetUpstreamProxy(id)
		return err
	}
	return result.Error
}

var ErrUpstreamProxyDisabled = errors.New("代理已禁用，请启用或更换代理")

func lockUpstreamProxyForBinding(tx *gorm.DB, id int) error {
	if id == 0 {
		return nil
	}
	var p UpstreamProxy
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("enabled").First(&p, "id = ?", id).Error; err != nil {
		return err
	}
	if !p.Enabled {
		return ErrUpstreamProxyDisabled
	}
	return nil
}

func DeleteUpstreamProxy(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&UpstreamProxy{}, "id = ?", id).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&OpenAIAccount{}).Where("proxy_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("代理已绑定账号，请先切换或解除绑定")
		}
		return tx.Delete(&UpstreamProxy{}, id).Error
	})
}

// Never replace credentials read before a concurrent refresh or reauthorization.
func SetOpenAIAccountProxy(a *OpenAIAccount) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockUpstreamProxyForBinding(tx, a.ProxyID); err != nil {
			return err
		}
		result := tx.Model(&OpenAIAccount{}).Where("id = ? AND revision = ? AND refresh_until <= ?", a.ID, a.Revision, time.Now().Unix()).
			Updates(map[string]any{"proxy_id": a.ProxyID, "has_proxy": a.HasProxy, "credential": a.Credential, "revision": a.Revision + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAccountBusy
		}
		return nil
	})
}
