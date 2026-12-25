package model

import (
	"testing"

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
