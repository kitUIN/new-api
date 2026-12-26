package model

import (
	"context"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"slices"
)

func channelSearch(q *gorm.DB, keyword, group, model string) *gorm.DB {
	if keyword != "" {
		q = q.Where("(id = ? OR name LIKE ? OR "+commonKeyCol+" = ? OR base_url LIKE ?)", common.String2Int(keyword), "%"+keyword+"%", keyword, "%"+keyword+"%")
	}
	if group != "" && group != "null" {
		q = q.Where("id IN (?)", DB.Model(&ChannelGroup{}).Select("channel_id").Where("group_name = ?", group))
	}
	if model != "" {
		q = q.Where("id IN (?)", DB.Model(&ChannelModel{}).Select("channel_id").Where("model LIKE ?", "%"+model+"%"))
	}
	return q
}

func channelListOrder(q *gorm.DB, idSort, enabledFirst bool) *gorm.DB {
	if !idSort {
		return q.Order("priority DESC, id DESC")
	}
	if enabledFirst {
		q = q.Order("CASE WHEN status = 1 THEN 0 ELSE 1 END")
	}
	return q.Order("id DESC")
}

func ChannelsForTags(ctx context.Context, tags []*string, idSort bool) ([]*Channel, error) {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag != nil && *tag != "" {
			names = append(names, *tag)
		}
	}
	byTag := map[string][]*Channel{}
	for batch := range slices.Chunk(names, 300) {
		var rows []*Channel
		if err := channelListOrder(DB.WithContext(ctx).Where("tag IN ?", batch), idSort, true).Omit("key").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, ch := range rows {
			byTag[ch.GetTag()] = append(byTag[ch.GetTag()], ch)
		}
	}
	result := make([]*Channel, 0)
	for _, name := range names {
		result = append(result, byTag[name]...)
	}
	return result, nil
}

type ProviderFilter struct {
	Keyword, Group, Model string
	Status, Type          int
	Search, IDSort        bool
	Offset, Limit         int
}
type ProviderPage struct {
	Channels []*Channel
	Total    int64
	Counts   map[int64]int64
}

// Preserve the existing synthetic negative key for every unassigned channel.
// Page only aggregate keys. Restrict the second query to matching children.
func ListProviderPage(ctx context.Context, f ProviderFilter) (ProviderPage, error) {
	if f.Offset < 0 {
		f.Offset = 0
	}
	page := ProviderPage{Counts: map[int64]int64{}}
	db := DB.WithContext(ctx)
	base := func(withType bool) *gorm.DB {
		q := db.Model(&Channel{})
		if f.Search {
			q = channelSearch(q, f.Keyword, f.Group, f.Model)
		}
		if f.Status == common.ChannelStatusEnabled {
			q = q.Where("status = ?", f.Status)
		} else if f.Status == 0 {
			q = q.Where("status <> ?", common.ChannelStatusEnabled)
		}
		if withType && f.Type >= 0 {
			q = q.Where("type = ?", f.Type)
		}
		return q
	}
	var counts []struct {
		Type int64
		N    int64
	}
	if err := base(!f.Search).Select("type, COUNT(*) AS n").Group("type").Scan(&counts).Error; err != nil {
		return page, err
	}
	for _, item := range counts {
		page.Counts[item.Type] = item.N
	}
	const key = "CASE WHEN COALESCE(provider_id,0) = 0 THEN -id ELSE provider_id END"
	if err := base(true).Select("COUNT(DISTINCT " + key + ")").Scan(&page.Total).Error; err != nil {
		return page, err
	}
	if int64(f.Offset) >= page.Total {
		return page, nil
	}
	var groups []struct{ ProviderKey int }
	order := "has_enabled DESC, enabled_count DESC, provider_sort DESC, provider_key DESC"
	if f.IDSort {
		order = "has_enabled DESC, provider_key DESC"
	}
	err := base(true).Select(key + " AS provider_key, MAX(CASE WHEN status=1 THEN 1 ELSE 0 END) AS has_enabled, SUM(CASE WHEN status=1 THEN 1 ELSE 0 END) AS enabled_count, MAX(provider_id) AS provider_sort").Group(key).Order(order).Offset(f.Offset).Limit(f.Limit).Scan(&groups).Error
	if err != nil {
		return page, err
	}
	var providers, ids []int
	for _, g := range groups {
		if g.ProviderKey < 0 {
			ids = append(ids, -g.ProviderKey)
		} else {
			providers = append(providers, g.ProviderKey)
		}
	}
	err = channelListOrder(base(true).Where("(provider_id IN ? OR id IN ?)", providers, ids), f.IDSort, !f.Search).Omit("key").Find(&page.Channels).Error
	return page, err
}
