package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
)

func StartMaintenance(jobs *common.Scheduler) {
	ctx := jobs.Context
	if common.IsMasterNode {
		jobs.Every(time.Hour, true, func() {
			if err := refreshUserLastUsed(ctx); err != nil && ctx.Err() == nil {
				common.SysError("user last use refresh: " + err.Error())
			}
		})
		jobs.Every(time.Minute, false, func() {
			if err := maintainPayloads(ctx); err != nil && ctx.Err() == nil {
				common.SysError("private payload maintenance: " + err.Error())
			}
		})
	}
	if common.MemoryCacheEnabled {
		jobs.Go(func() { SyncChannelCache(ctx, common.SyncFrequency) })
	}
	StartGroupTimedRatioNotifications(jobs)
	jobs.Every(time.Duration(max(1, common.SyncFrequency))*time.Second, false, SyncOptions)
	StartUsageLogMaintenance(jobs)
	jobs.Go(func() { StartPerfMetricsFlushLoop(ctx) })
	jobs.Go(func() {
		for ctx.Err() == nil {
			delay := time.Duration(max(1, common.DataExportInterval)) * time.Minute
			if err := FlushUsage(ctx); err != nil && ctx.Err() == nil {
				common.SysError("usage journal flush: " + err.Error())
				delay = 5 * time.Second
			}
			if !jobs.Wait(delay) {
				return
			}
		}
	})
	if common.IsMasterNode {
		jobs.Go(func() {
			if err := flushChannelRuntime(ctx); err != nil && ctx.Err() == nil {
				common.SysError("recover channel counters: " + err.Error())
			}
		})
	}
	if common.BatchUpdateEnabled {
		jobs.Every(time.Duration(max(1, common.BatchUpdateInterval))*time.Second, false, func() {
			if err := FlushCounters(ctx); err != nil {
				common.SysError("counter flush: " + err.Error())
			}
		})
	}
}

func FlushMaintenance(ctx context.Context) error {
	return errors.Join(FlushUsage(ctx), FlushCounters(ctx), flushPerfMetrics(ctx))
}
