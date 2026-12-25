package upstream

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

type fixture struct {
	s             Settings
	calls, events int
	failure       error
}

func (f *fixture) Load() (Settings, error) { return f.s, nil }
func (f *fixture) SaveBalance(_ context.Context, s Settings) error {
	if f.failure == nil {
		f.s = s
	}
	return f.failure
}
func (f *fixture) SaveGroups(ctx context.Context, s Settings) error { return f.SaveBalance(ctx, s) }
func (f *fixture) Balance(context.Context, *Settings) (dto.BalanceQueryResult, error) {
	f.calls++
	return dto.BalanceQueryResult{Remaining: 2, IsValid: true}, nil
}
func (f *fixture) Groups(context.Context, *Settings) (Groups, error) {
	f.calls++
	return Groups{"new": {}}, nil
}
func (f *fixture) GroupsChanged(Groups, Groups)                                    { f.events++ }
func (f *fixture) GroupsSaved(Settings)                                            { f.events++ }
func (f *fixture) BalanceChanged(*dto.BalanceQueryResult, *dto.BalanceQueryResult) { f.events++ }

func TestEventsFollowCommit(t *testing.T) {
	f := &fixture{failure: errors.New("conflict")}
	f.s.BalanceQuery.Enabled = true
	f.s.BalanceQuery.LastResult = &dto.BalanceQueryResult{Remaining: 1}
	f.s.GroupQuery.Enabled = true
	f.s.GroupQuery.LastResult = Groups{"old": {}}
	q := New(f, f, func() time.Time { return time.Unix(42, 0) }, f)
	_, _, _, err := q.RefreshBalance(t.Context(), true)
	require.ErrorIs(t, err, f.failure)
	_, _, err = q.RefreshGroups(t.Context())
	require.ErrorIs(t, err, f.failure)
	require.Equal(t, 2, f.calls)
	require.Zero(t, f.events)
	f.failure = nil
	_, _, _, err = q.RefreshBalance(t.Context(), true)
	require.NoError(t, err)
	_, _, err = q.RefreshGroups(t.Context())
	require.NoError(t, err)
	require.Equal(t, 4, f.calls)
	require.Equal(t, 3, f.events)
	require.EqualValues(t, 42, f.s.BalanceQuery.LastCheckTime)
	require.EqualValues(t, 42, f.s.GroupQuery.LastCheckTime)
}
