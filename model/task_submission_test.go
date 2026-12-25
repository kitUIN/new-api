package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestSubmissionCompatibility(t *testing.T) {
	for range 2 {
		require.NoError(t, DB.AutoMigrate(&TaskSubmission{}))
	}
	id := GenerateTaskID()
	t.Cleanup(func() { DB.Where("id = ?", id).Delete(&TaskSubmission{}) })
	row := TaskSubmission{ID: id, State: SubmissionSending, Snapshot: "private-key"}
	require.NoError(t, DB.Create(&row).Error)
	require.Error(t, DB.Create(&row).Error)
	rows, err := PendingSubmissions(t.Context(), "")
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	data, err := common.Marshal(rows)
	require.NoError(t, err)
	require.Contains(t, string(data), id)
	require.NotContains(t, string(data), "private-key")
	_, exists, err := GetByOnlyTaskId(id)
	require.NoError(t, err)
	require.False(t, exists)
	require.Equal(t, id, (&Task{TaskID: id}).GetUpstreamTaskID())
}

func TestUnknownTaskRequiresEvidence(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&TaskSubmission{}))
	id := GenerateTaskID()
	user := User{Username: id, Quota: 100}
	require.NoError(t, DB.Create(&user).Error)
	t.Cleanup(func() { DB.Where("id = ?", id).Delete(&TaskSubmission{}); DB.Unscoped().Delete(&user) })
	task := Task{TaskID: id, UserId: user.Id, Quota: 30}
	ctx := t.Context()
	_, err := ReserveTask(ctx, &task, "wallet_only", false)
	require.NoError(t, err)
	require.NoError(t, StartTaskAttempt(ctx, &task))
	require.NoError(t, RecoverSubmissions(ctx, time.Now().Unix()+1))
	_, err = FinalizeSubmission(ctx, id, true)
	require.ErrorIs(t, err, ErrSubmissionState)
	require.Error(t, ReconcileSubmission(ctx, id, "", "", 1, true))
	require.NoError(t, DB.First(&user, user.Id).Error)
	require.EqualValues(t, 70, user.Quota)
	require.NoError(t, ReconcileSubmission(ctx, id, "", "verified rejected", 1, true))
	require.Error(t, ReconcileSubmission(ctx, id, "", "duplicate", 1, true))
	require.NoError(t, DB.First(&user, user.Id).Error)
	require.EqualValues(t, 100, user.Quota)
}
