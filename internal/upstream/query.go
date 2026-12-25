// Package upstream coordinates a single provider refresh. Transport, storage
// and notifications are supplied per invocation, including scheduled ones.
package upstream

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/QuantumNous/new-api/dto"
)

type Settings = dto.ChannelProviderSettings
type Groups = map[string]dto.GroupQueryItem

type Store interface {
	Load() (Settings, error)
	SaveBalance(context.Context, Settings) error
	SaveGroups(context.Context, Settings) error
}
type Client interface {
	Balance(context.Context, *Settings) (dto.BalanceQueryResult, error)
	Groups(context.Context, *Settings) (Groups, error)
}
type Events interface {
	BalanceChanged(previous, current *dto.BalanceQueryResult)
	GroupsChanged(previous, current Groups)
	GroupsSaved(Settings)
}

type Queries struct {
	store  Store
	client Client
	now    func() time.Time
	events Events
}

func New(store Store, client Client, now func() time.Time, events Events) *Queries {
	return &Queries{store, client, now, events}
}

func (q *Queries) RefreshBalance(ctx context.Context, scheduled bool) (float64, *dto.BalanceQueryResult, bool, error) {
	s, err := q.store.Load()
	if err != nil {
		return 0, nil, true, err
	}
	if !s.BalanceQuery.Enabled {
		return 0, nil, false, nil
	}
	previous := s.BalanceQuery.LastResult
	result, err := q.client.Balance(ctx, &s)
	s.BalanceQuery.LastCheckTime = q.now().Unix()
	if err == nil && !result.IsValid {
		err = errors.New(result.InvalidMessage)
	}
	if err != nil {
		s.BalanceQuery.LastError = err.Error()
	} else {
		s.BalanceQuery.LastError = ""
		s.BalanceQuery.LastResult = &result
	}
	if saveErr := q.store.SaveBalance(ctx, s); saveErr != nil {
		return 0, nil, true, saveErr
	}
	if err != nil {
		return 0, &result, true, err
	}
	if scheduled && previous != nil && previous.Remaining != result.Remaining {
		q.events.BalanceChanged(previous, &result)
	}
	return result.Remaining, &result, true, nil
}

func (q *Queries) RefreshGroups(ctx context.Context) (Groups, bool, error) {
	s, err := q.store.Load()
	if err != nil {
		return nil, true, err
	}
	if !s.GroupQuery.Enabled {
		return nil, false, nil
	}
	previous := s.GroupQuery.LastResult
	result, err := q.client.Groups(ctx, &s)
	s.GroupQuery.LastCheckTime = q.now().Unix()
	if err != nil {
		s.GroupQuery.LastError = err.Error()
	} else {
		s.GroupQuery.LastError = ""
		s.GroupQuery.LastResult = result
	}
	if saveErr := q.store.SaveGroups(ctx, s); saveErr != nil {
		return nil, true, saveErr
	}
	if err != nil {
		return nil, true, err
	}
	q.events.GroupsSaved(s)
	if previous != nil && !reflect.DeepEqual(previous, result) {
		q.events.GroupsChanged(previous, result)
	}
	return result, true, nil
}
