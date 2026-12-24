package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const imageTaskQueueKey = "image_task_queue"

var ProcessImageTaskFunc func(taskId string)

func StartImageTaskWorker(jobs *common.Scheduler) {
	if !common.RedisEnabled {
		common.SysLog("Redis not enabled, image task worker will not start")
		return
	}
	if ProcessImageTaskFunc == nil {
		common.SysLog("ProcessImageTaskFunc not set, image task worker will not start")
		return
	}
	common.SysLog("Image task worker started")
	jobs.Go(func() { imageTaskWorkerLoop(jobs.Context) })
}

func imageTaskWorkerLoop(ctx context.Context) {
	for ctx.Err() == nil {
		result, err := common.RDB.BRPop(ctx, 2*time.Second, imageTaskQueueKey).Result()
		if err != nil {
			if err.Error() != "redis: nil" {
				time.Sleep(1 * time.Second)
			}
			continue
		}
		if len(result) < 2 {
			continue
		}
		taskId := result[1]
		ProcessImageTaskFunc(taskId)
	}
}

func EnqueueImageTask(taskId string) {
	if common.RedisEnabled {
		ctx := context.Background()
		common.RDB.LPush(ctx, imageTaskQueueKey, taskId)
	} else if ProcessImageTaskFunc != nil {
		go ProcessImageTaskFunc(taskId)
	}
}
