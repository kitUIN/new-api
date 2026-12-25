package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/task"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
)

const imageTaskQueueKey = "image_task_queue"

type drawingStore struct{}

func (drawingStore) Claim(ctx context.Context, id, owner string) error {
	return model.ClaimDrawing(ctx, id, owner)
}
func (drawingStore) Start(ctx context.Context, id, owner string) error {
	return model.StartDrawing(ctx, id, owner)
}
func (drawingStore) Stage(ctx context.Context, id, owner string, data []byte, failure string) error {
	return model.StageDrawing(ctx, id, owner, data, failure)
}
func (drawingStore) Finish(ctx context.Context, id string) error { return model.FinishDrawing(ctx, id) }

func StartImageTaskWorker(jobs *common.Scheduler, execute task.Execute) {
	worker := task.NewWorker(drawingStore{}, execute, model.GenerateTaskID, model.ErrSubmissionState)
	run := func(id string) {
		defer func() {
			if recover() != nil {
				common.SysError("drawing worker panicked: " + id)
			}
		}()
		if err := worker.Run(jobs.Context, id); err != nil {
			common.SysError(fmt.Sprintf("drawing %s: %v", id, err))
		}
	}
	local := make(chan string, 4)
	for range 4 {
		jobs.Go(func() {
			for jobs.Context.Err() == nil {
				select {
				case <-jobs.Context.Done():
					return
				case id := <-local:
					run(id)
				}
			}
		})
	}
	if common.RedisEnabled {
		jobs.Go(func() {
			for jobs.Context.Err() == nil {
				result, err := common.RDB.BRPop(jobs.Context, 2*time.Second, imageTaskQueueKey).Result()
				if err != nil {
					if !errors.Is(err, redis.Nil) {
						jobs.Wait(time.Second)
					}
					continue
				}
				if len(result) == 2 {
					select {
					case local <- result[1]:
					case <-jobs.Context.Done():
						return
					}
				}
			}
		})
	}
	jobs.Every(2*time.Second, true, func() {
		ids, err := model.DueDrawings(jobs.Context, time.Now().Unix())
		if err != nil {
			common.SysError(err.Error())
			return
		}
		for _, id := range ids {
			if common.RedisEnabled {
				EnqueueImageTask(id)
				continue
			}
			select {
			case local <- id:
			case <-jobs.Context.Done():
				return
			}
		}
	})
	jobs.Every(time.Minute, true, func() {
		if err := model.RecoverDrawings(jobs.Context, time.Now()); err != nil {
			common.SysError(err.Error())
		}
	})
}

func EnqueueImageTask(id string) {
	if !common.RedisEnabled {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := common.RDB.LPush(ctx, imageTaskQueueKey, id).Err(); err != nil {
		common.SysError("drawing pending redis delivery: " + err.Error())
		return
	}
	if err := model.DeferDrawingDispatch(ctx, id, time.Now().Add(time.Minute).Unix()); err != nil {
		common.SysError(err.Error())
	}
}
