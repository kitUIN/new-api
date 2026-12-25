package task

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type workerStore struct {
	t                             *testing.T
	calls                         []string
	claimErr, stageErr, finishErr error
}

func (s *workerStore) Claim(_ context.Context, id, owner string) error {
	s.calls = append(s.calls, "claim:"+id+":"+owner)
	return s.claimErr
}

func (s *workerStore) Start(_ context.Context, id, owner string) error {
	s.calls = append(s.calls, "start:"+id+":"+owner)
	return nil
}

func (s *workerStore) Stage(ctx context.Context, id, owner string, data []byte, reason string) error {
	s.calls = append(s.calls, "stage:"+id+":"+owner)
	require.NoError(s.t, ctx.Err())
	_, bounded := ctx.Deadline()
	require.True(s.t, bounded)
	require.Equal(s.t, "result", string(data))
	require.Empty(s.t, reason)
	return s.stageErr
}

func (s *workerStore) Finish(ctx context.Context, id string) error {
	s.calls = append(s.calls, "finish:"+id)
	require.NoError(s.t, ctx.Err())
	return s.finishErr
}

func TestWorkerRecovery(t *testing.T) {
	conflict, unavailable := errors.New("already owned"), errors.New("store unavailable")
	for _, tc := range []struct {
		name                       string
		claim, stage, finish, want error
		steps                      int
	}{
		{"duplicate", conflict, nil, nil, nil, 1},
		{"claim error", unavailable, nil, nil, unavailable, 1},
		{"stage error", nil, unavailable, nil, unavailable, 3},
		{"finish error", nil, nil, unavailable, unavailable, 4},
		{"cancel after send", nil, nil, nil, nil, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			store := &workerStore{t: t, claimErr: tc.claim, stageErr: tc.stage, finishErr: tc.finish}
			worker := NewWorker(store, func(ctx context.Context, id string, start func() error) ([]byte, error) {
				require.NoError(t, ctx.Err())
				require.Equal(t, "drawing", id)
				require.NoError(t, start())
				cancel()
				return []byte("result"), nil
			}, func() string { return "node" }, conflict)
			require.ErrorIs(t, worker.Run(ctx, "drawing"), tc.want)
			steps := []string{"claim:drawing:node", "start:drawing:node", "stage:drawing:node", "finish:drawing"}
			require.Equal(t, steps[:tc.steps], store.calls)
		})
	}
}
