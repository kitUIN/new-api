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
	originalModelRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(originalModelRatios)) })
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-4":2}`))
	const userID = 9241
	seedUser(t, userID, 10000)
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
	modelRatio, exists, _ := ratio_setting.GetModelRatio("gpt-4")
	require.True(t, exists)
	expected := int(100 * modelRatio * 0.25 * ratio)
	RecalculateTaskQuotaByTokens(context.Background(), task, 100)
	require.Equal(t, expected, task.Quota)
	require.Equal(t, 10000+5000-expected, getUserQuota(t, userID))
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
	seedUser(t, userID, 10000)
	task := makeTask(userID, 0, 5000, 0, BillingSourceWallet, 0)
	original, subscription := 0.22, 0.462
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		OriginModelName: "test-model", ModelRatio: 2,
		OriginalGroupRatio: &original, SubscriptionModelRatio: &subscription, GroupRatio: 0.102,
		TimedRatio: &types.GroupTimedRatioSnapshot{OriginalRatio: 2, Ratio: original, End: 1},
	}
	encoded, err := common.Marshal(task.PrivateData)
	require.NoError(t, err)
	task.PrivateData.BillingContext = nil
	require.NoError(t, common.Unmarshal(encoded, &task.PrivateData))
	RecalculateTaskQuotaByTokens(context.Background(), task, 10000)
	require.Equal(t, 2040, task.Quota)
	require.Equal(t, 10000+5000-2040, getUserQuota(t, userID))
	other := taskBillingOther(task)
	require.Equal(t, original, other["original_group_ratio"])
	require.Equal(t, subscription, other["subscription_model_ratio"])
	require.Equal(t, 0.102, other["group_ratio"])
	require.Equal(t, 2.0, other["model_ratio"])
}
