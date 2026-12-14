package controller

import (
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func filterPricingByUsableGroups(pricing []model.Pricing, usableGroup map[string]string) []model.Pricing {
	if len(pricing) == 0 {
		return pricing
	}
	if len(usableGroup) == 0 {
		return []model.Pricing{}
	}

	filtered := make([]model.Pricing, 0, len(pricing))
	for _, item := range pricing {
		// Allocate a separate slice so user-specific filtering cannot modify the shared pricing cache.
		groups := make([]string, 0, len(item.EnableGroup))
		item.SubscriptionModelRatios = nil
		item.CombinationPrices = nil
		for _, group := range item.EnableGroup {
			if _, ok := usableGroup[group]; ok || group == "all" {
				if members, combined := item.CombinationMembers[group]; combined {
					if len(members) == 0 {
						continue
					}
				} else if ratio := ratio_setting.SubscriptionModelRatio(group, item.ModelName); ratio != nil {
					if item.SubscriptionModelRatios == nil {
						item.SubscriptionModelRatios = make(map[string]float64)
					}
					item.SubscriptionModelRatios[group] = *ratio
				}
				groups = append(groups, group)
			}
		}
		if len(groups) > 0 {
			item.EnableGroup = groups
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func GetPricing(c *gin.Context) {
	pricing := model.GetPricing()
	userId, exists := c.Get("id")
	var group string
	if exists {
		user, err := model.GetUserCache(userId.(int))
		if err == nil {
			group = user.Group
		}
	}
	usableGroup := service.GetUserSelectableGroups(group)
	// Only publish configured billing groups. A fallback ratio is not evidence
	// that a group referenced by an old selection rule still exists.
	for g := range usableGroup {
		if !ratio_setting.ContainsGroupRatio(g) || ratio_setting.GetGroupType(g) == ratio_setting.GroupTypeUser {
			delete(usableGroup, g)
		}
	}
	pricing = filterPricingByUsableGroups(pricing, usableGroup)
	// Resolve once per concrete group at the same instant, including members
	// which are not independently selectable. Never write prices to the cache.
	now := time.Now()
	resolved := make(map[string]types.GroupRatioInfo)
	resolve := func(name string) types.GroupRatioInfo {
		if info, ok := resolved[name]; ok {
			return info
		}
		info := ratio_setting.ResolveGroupRatioAt(group, name, now)
		resolved[name] = info
		return info
	}
	groupRatio := map[string]float64{}
	groupTimedRatio := map[string]*types.GroupTimedRatioSnapshot{}
	for g := range usableGroup {
		info := resolve(g)
		groupRatio[g] = info.GroupRatio
		if info.TimedRatio != nil {
			groupTimedRatio[g] = info.TimedRatio
		}
	}
	for i := range pricing {
		item := &pricing[i]
		for _, root := range item.EnableGroup {
			for _, member := range item.CombinationMembers[root] {
				if item.CombinationPrices == nil {
					item.CombinationPrices = make(map[string][]model.PricingMember)
				}
				info := resolve(member)
				quote := model.PricingMember{
					Ratio:                  info.GroupRatio,
					TimedRatio:             info.TimedRatio,
					SubscriptionModelRatio: ratio_setting.SubscriptionModelRatio(member, item.ModelName),
				}
				// Group conditions must match the billed member. Only identify a
				// private member if the published expression already names it.
				if _, public := usableGroup[member]; public || strings.Contains(item.BillingExpr, strconv.Quote(member)) {
					quote.Group = member
				}
				item.CombinationPrices[root] = append(item.CombinationPrices[root], quote)
			}
		}
	}
	autoGroups := make([]string, 0)
	for _, g := range service.GetUserAutoGroup(group) {
		if _, ok := usableGroup[g]; ok {
			autoGroups = append(autoGroups, g)
		}
	}

	c.JSON(200, gin.H{
		"success":            true,
		"data":               pricing,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"group_timed_ratio":  groupTimedRatio,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        autoGroups,
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "重置模型倍率成功",
	})
}
