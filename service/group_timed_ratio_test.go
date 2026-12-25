package service

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestTaskTimedRatioSnapshotSurvivesExpiry(t *testing.T) {
	truncate(t)
	originalModelRatios := ratio_setting.TokenPricesSnapshot()
	t.Cleanup(func() { ratio_setting.PublishTokenPrices(originalModelRatios) })
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"gpt-4": {Input: 4, Output: 8}})
	const userID = 9241
	seedUser(t, userID, 10000000)
	task := makeTask(userID, 0, 5000, 0, BillingSourceWallet, 0)
	bc := task.PrivateData.BillingContext
	bc.OriginModelName = "gpt-4"
	ratio := 1.2
	bc.SubscriptionModelRatio = &ratio
	bc.GroupRatio = 0.25
	bc.TimedRatio = &types.GroupTimedRatioSnapshot{
		OriginalRatio: 2, Ratio: 0.25, Start: time.Now().Add(-2 * time.Hour).Unix(), End: time.Now().Add(-time.Hour).Unix(), Remark: "expired promotion",
	}
	// Round-trip through the same JSON representation used for persisted tasks.
	encoded, err := common.Marshal(task.PrivateData)
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(encoded, &task.PrivateData))
	expected := 120000 // 100 tokens at $4/M x 0.25 x 1.2
	amount, reason := taskTokenCost(task, 100)
	repriceTestTask(t, context.Background(), task, amount, reason)
	require.EqualValues(t, expected, task.Quota)
	require.Equal(t, 10000000+5000-expected, getUserQuota(t, userID))
	other := taskBillingOther(task)
	require.Equal(t, 0.25, other["group_ratio"])
	require.Equal(t, bc.TimedRatio, other["timed_group_ratio"])
	var record model.Log
	require.NoError(t, model.LOG_DB.Where("user_id = ?", userID).First(&record).Error)
	var logged struct {
		SubscriptionRatio float64                        `json:"subscription_model_ratio"`
		TimedRatio        *types.GroupTimedRatioSnapshot `json:"timed_group_ratio"`
	}
	require.NoError(t, common.UnmarshalJsonStr(record.Other, &logged))
	require.Equal(t, ratio, logged.SubscriptionRatio)
	require.Equal(t, bc.TimedRatio, logged.TimedRatio)
}

func TestTaskRecalculationUsesRoundedGroupOnlyOnce(t *testing.T) {
	truncate(t)
	const userID = 9242
	seedUser(t, userID, 10000000)
	task := makeTask(userID, 0, 5000, 0, BillingSourceWallet, 0)
	original, subscription := 0.22, 0.462
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		OriginModelName: "test-model", TokenPrices: &types.TokenPrices{Input: 4, Output: 4},
		OriginalGroupRatio: &original, SubscriptionModelRatio: &subscription, GroupRatio: 0.102,
		TimedRatio: &types.GroupTimedRatioSnapshot{OriginalRatio: 2, Ratio: original, End: 1},
	}
	encoded, err := common.Marshal(task.PrivateData)
	require.NoError(t, err)
	task.PrivateData.BillingContext = nil
	require.NoError(t, common.Unmarshal(encoded, &task.PrivateData))
	amount, reason := taskTokenCost(task, 10000)
	repriceTestTask(t, context.Background(), task, amount, reason)
	require.EqualValues(t, 4080000, task.Quota)
	require.Equal(t, 10000000+5000-4080000, getUserQuota(t, userID))
	other := taskBillingOther(task)
	require.Equal(t, original, other["original_group_ratio"])
	require.Equal(t, subscription, other["subscription_model_ratio"])
	require.Equal(t, 0.102, other["group_ratio"])
	require.Equal(t, 4.0, other["token_prices"].(*types.TokenPrices).Input)
}
