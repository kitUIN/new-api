package task

import (
	"context"
	"errors"
	"time"
)

type Store interface {
	Claim(context.Context, string, string) error
	Start(context.Context, string, string) error
	Stage(context.Context, string, string, []byte, string) error
	Finish(context.Context, string) error
}
type Execute func(context.Context, string, func() error) ([]byte, error)

type Worker struct {
	store    Store
	execute  Execute
	owner    func() string
	conflict error
}

func NewWorker(store Store, execute Execute, owner func() string, conflict error) *Worker {
	return &Worker{store, execute, owner, conflict}
}

func (w *Worker) Run(ctx context.Context, id string) error {
	owner := w.owner()
	if err := w.store.Claim(ctx, id, owner); err != nil {
		if errors.Is(err, w.conflict) {
			return nil
		}
		return err
	}
	data, err := w.execute(ctx, id, func() error { return w.store.Start(ctx, id, owner) })
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := w.store.Stage(cleanup, id, owner, data, reason); err != nil {
		return err
	}
	return w.store.Finish(cleanup, id)
}
