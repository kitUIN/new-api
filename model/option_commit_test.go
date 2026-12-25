package model

import (
	"github.com/QuantumNous/new-api/common"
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
