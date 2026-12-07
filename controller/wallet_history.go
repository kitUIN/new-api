package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func parseWalletHistoryFilter(c *gin.Context) (model.WalletHistoryFilter, error) {
	filter := model.WalletHistoryFilter{Keyword: strings.TrimSpace(c.Query("keyword")), Channel: strings.TrimSpace(c.Query("channel")), User: strings.TrimSpace(c.Query("user")), RecordType: c.Query("record_type")}
	invalid := errors.New("查询条件无效，请检查时间、金额和类型")
	if len(filter.Keyword) > 255 || len(filter.Channel) > 50 || len(filter.User) > 100 {
		return filter, invalid
	}
	if filter.RecordType != "" && filter.RecordType != "topup" && filter.RecordType != "refund" {
		return filter, invalid
	}
	for key, target := range map[string]*int64{"start_time": &filter.StartTime, "end_time": &filter.EndTime} {
		if value := c.Query(key); value != "" {
			number, err := strconv.ParseInt(value, 10, 64)
			if err != nil || number < 0 {
				return filter, invalid
			}
			*target = number
		}
	}
	for key, target := range map[string]**float64{"min_money": &filter.MinMoney, "max_money": &filter.MaxMoney} {
		if value := c.Query(key); value != "" {
			number, err := decimal.NewFromString(value)
			if err != nil || number.IsNegative() || number.GreaterThan(decimal.NewFromInt(1e12)) || !number.Equal(number.Round(2)) {
				return filter, invalid
			}
			float := number.InexactFloat64()
			*target = &float
		}
	}
	if filter.EndTime > 0 && filter.StartTime > filter.EndTime {
		return filter, invalid
	}
	if filter.MinMoney != nil && filter.MaxMoney != nil && *filter.MinMoney > *filter.MaxMoney {
		return filter, invalid
	}
	return filter, nil
}

func getWalletHistory(c *gin.Context, userID int) {
	filter, err := parseWalletHistoryFilter(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page := common.GetPageQuery(c)
	items, total, err := model.GetWalletHistory(userID, filter, page)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetItems(items)
	page.SetTotal(int(total))
	common.ApiSuccess(c, page)
}
