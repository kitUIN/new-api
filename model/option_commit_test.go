package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestOptionFailedCommit(t *testing.T) {
	const key = "RetryTimes"
	old := common.RetryTimes
	oldMap := common.OptionMap
	common.OptionMap = map[string]string{key: "2"}
	common.RetryTimes = 2
	t.Cleanup(func() {
		DB.Exec("DROP TRIGGER IF EXISTS reject_option")
		DB.Where("key = ?", key).Delete(&Option{})
		common.RetryTimes = old
		common.OptionMap = oldMap
	})
	for _, action := range []string{"INSERT", "UPDATE"} {
		if action == "UPDATE" {
			require.NoError(t, UpdateOption(key, "2"))
		}
		require.NoError(t, DB.Exec("CREATE TRIGGER reject_option BEFORE "+action+" ON options BEGIN SELECT RAISE(ABORT,'injected'); END").Error)
		require.Error(t, UpdateOption(key, "5"))
		require.Equal(t, 2, common.RetryTimes)
		require.Equal(t, "2", common.OptionMap[key])
		require.NoError(t, DB.Exec("DROP TRIGGER reject_option").Error)
	}
	require.Error(t, UpdateOption(key, "broken"))
	var saved Option
	require.NoError(t, DB.First(&saved, "key = ?", key).Error)
	require.Equal(t, "2", saved.Value)
}

func TestGroupHistoryFailureRollsBackCandidate(t *testing.T) {
	old := ratio_setting.GetGroupRatioCopy()
	oldMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() {
		DB.Exec("DROP TRIGGER IF EXISTS reject_history")
		common.OptionMap = oldMap
		raw, _ := common.Marshal(old)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(string(raw)))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"example":2}`))
	require.NoError(t, DB.Exec("CREATE TRIGGER reject_history BEFORE INSERT ON group_ratio_histories BEGIN SELECT RAISE(ABORT,'history'); END").Error)
	var before, after []Option
	require.NoError(t, DB.Find(&before, "key = ?", "GroupRatio").Error)
	require.Error(t, UpdateOption("GroupRatio", `{"example":5}`))
	require.NoError(t, DB.Find(&after, "key = ?", "GroupRatio").Error)
	require.Equal(t, before, after)
	require.EqualValues(t, 2, ratio_setting.GetGroupRatio("example"))
	require.NotContains(t, common.OptionMap, "GroupRatio")
}
