package model

import (
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestDrawingDispatchRecovery(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&DrawingMessage{}, &DrawingDispatch{}))
	ctx := t.Context()
	id := GenerateTaskID()
	task := Task{TaskID: id, Platform: constant.TaskPlatformImage, UserId: 11, Status: TaskStatusSubmitted}
	msg := DrawingMessage{UserId: 11, TaskID: id, Status: "pending"}
	t.Cleanup(func() {
		DB.Exec("DROP TRIGGER IF EXISTS fail_drawing")
		DB.Where("task_id = ?", id).Delete(&DrawingDispatch{})
		DB.Where("task_id = ?", id).Delete(&DrawingMessage{})
		DB.Where("task_id = ?", id).Delete(&Task{})
	})
	require.NoError(t, DB.Exec("CREATE TRIGGER fail_drawing BEFORE INSERT ON drawing_dispatches BEGIN SELECT RAISE(ABORT,'injected'); END").Error)
	require.Error(t, CreateDrawingTask(ctx, &msg, &task))
	var count int64
	require.NoError(t, DB.Model(&DrawingMessage{}).Where("task_id = ?", id).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, DB.Exec("DROP TRIGGER fail_drawing").Error)
	require.NoError(t, CreateDrawingTask(ctx, &msg, &task))
	require.NoError(t, ClaimDrawing(ctx, id, "old"))
	require.ErrorIs(t, ClaimDrawing(ctx, id, "duplicate"), ErrSubmissionState)
	later := time.Now().Add(time.Hour)
	require.NoError(t, RecoverDrawings(ctx, later))
	require.NoError(t, ClaimDrawing(ctx, id, "new"))
	require.ErrorIs(t, StartDrawing(ctx, id, "old"), ErrSubmissionState)
	require.NoError(t, StartDrawing(ctx, id, "new"))
	require.NoError(t, RecoverDrawings(ctx, later))
	require.ErrorIs(t, ClaimDrawing(ctx, id, "duplicate"), ErrSubmissionState)
	list, err := UnknownDrawings(ctx, "")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, id, list[0].TaskID)
	require.Error(t, ReconcileDrawing(ctx, id, "", 1, true, ""))
	require.NoError(t, ReconcileDrawing(ctx, id, "original process stopped before dispatch", 1, true, ""))
	require.Error(t, ReconcileDrawing(ctx, id, "duplicate", 1, true, ""))
	require.ErrorIs(t, StageDrawing(ctx, id, "new", nil, "late"), ErrSubmissionState)
	require.NoError(t, ClaimDrawing(ctx, id, "verified"))
	require.NoError(t, StartDrawing(ctx, id, "verified"))
	require.NoError(t, StageDrawing(ctx, id, "verified", []byte(`[{"url":"result"}]`), ""))
	require.NoError(t, DB.Exec("CREATE TRIGGER fail_drawing BEFORE UPDATE ON drawing_messages BEGIN SELECT RAISE(ABORT,'injected'); END").Error)
	require.Error(t, FinishDrawing(ctx, id))
	require.NoError(t, DB.Exec("DROP TRIGGER fail_drawing").Error)
	for range 2 {
		require.NoError(t, RecoverDrawings(ctx, later))
	}
	require.NoError(t, DB.First(&msg, msg.ID).Error)
	require.Equal(t, "success", msg.Status)
	require.Contains(t, string(msg.ResultData), "result")
	require.NoError(t, DB.First(&task, task.ID).Error)
	require.EqualValues(t, TaskStatusSuccess, task.Status)
}
