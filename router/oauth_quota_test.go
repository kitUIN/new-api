package router

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestOAuthQuotaExhaustionAndSameGroupRotation(t *testing.T) {
	req := setupSessionPolicyTest(t, model.Token{Group: "A"})
	require.NoError(t, model.DB.AutoMigrate(&model.OpenAIAccount{}))
	req("locked", 200, "A/1")
	now := time.Now().Unix()
	window := func(seconds int64) *model.UpstreamUsageWindow {
		return &model.UpstreamUsageWindow{Utilization: common.GetPointer(100.0), ResetsAt: time.Unix(now+seconds, 0).UTC().Format(time.RFC3339)}
	}
	for _, id := range []int{1, 3} {
		u := model.UpstreamUsageData{FiveHour: window(600), SevenDay: window(3600)}
		if id == 3 {
			u.SevenDay = nil
			u.FiveHour = window(1200)
		}
		raw, err := common.Marshal(u)
		require.NoError(t, err)
		a := model.OpenAIAccount{ID: id, Identity: time.Unix(int64(id), 0).String(), UsageJSON: string(raw)}
		require.NoError(t, model.DB.Create(&a).Error)
	}
	require.NoError(t, model.DB.Table("channels").Where("id = ?", 1).UpdateColumn("openai_account_id", 1).Error)
	req("locked", 429, "站内订阅账号用量已达5h/7d限制,请于")
	alt := model.Channel{Id: 3, Group: "A", Models: "gpt-test", Status: 1, OpenAIAccountID: 3, Key: "key"}
	require.NoError(t, model.DB.Create(&alt).Error)
	require.NoError(t, alt.AddAbilities(nil))
	reset := time.Unix(now+1200, 0).In(time.FixedZone("UTC+8", 8*3600)).Format("2006-01-02 15:04:05")
	req("fresh", 429, "站内订阅账号用量已达5h限制,请于"+reset+"（UTC+8）重置后使用")
	req("locked", 429, reset)
	require.NoError(t, model.DB.Table("channels").Where("id = ?", 3).UpdateColumn("openai_account_id", 0).Error)
	req("locked", 200, "A/3")
	req("locked", 200, "A/3")
}
