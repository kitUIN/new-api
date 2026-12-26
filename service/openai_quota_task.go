package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var openAIQuotaOnce sync.Once
var quotaChecks = make(chan int, 128)
var quotaActive sync.Map

// New usage observations can wake an automatic check. The minute scan covers
// busy workers, relay-only nodes and thresholds reached outside this gateway.
func notifyOpenAIQuota(id int) {
	if !common.IsMasterNode {
		return
	}
	if _, busy := quotaActive.Load(id); busy {
		return
	}
	select {
	case quotaChecks <- id:
	default:
	}
}

func StartOpenAIQuotaTask(jobs *common.Scheduler) {
	if !common.IsMasterNode {
		return
	}
	openAIQuotaOnce.Do(func() {
		for range 4 {
			jobs.Go(func() {
				for {
					select {
					case <-jobs.Context.Done():
						return
					case id := <-quotaChecks:
						checkOpenAIQuota(id, false)
					}
				}
			})
		}
		jobs.Go(func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				ids, err := model.DueOpenAIQuotaAccounts(false, 0)
				if err != nil {
					common.SysError("查询 OpenAI 用量任务失败")
				}
				for _, id := range ids {
					select {
					case <-jobs.Context.Done():
						return
					case quotaChecks <- id:
					}
				}
				select {
				case <-jobs.Context.Done():
					return
				case <-ticker.C:
				}
			}
		})
		// Reserve separate workers for one-time appointments.
		jobs.Go(func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			slots := make(chan struct{}, 4)
			for {
				select {
				case <-jobs.Context.Done():
					return
				case <-ticker.C:
				}
				if len(slots) == cap(slots) {
					continue
				}
				ids, err := model.DueOpenAIQuotaAccounts(true, cap(slots))
				if err != nil {
					common.SysError("查询 OpenAI 预约失败")
					continue
				}
				for _, id := range ids {
					if len(slots) == cap(slots) {
						break
					}
					slots <- struct{}{}
					jobs.Go(func() {
						defer func() { <-slots }()
						checkOpenAIQuota(id, true)
					})
				}
			}
		})
	})
}

func checkOpenAIQuota(id int, scheduled bool) {
	if _, busy := quotaActive.LoadOrStore(id, true); busy {
		return
	}
	defer quotaActive.Delete(id)
	a, err := model.GetOpenAIAccount(id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	switch {
	case scheduled:
		_, err = runOpenAIReset(ctx, a, resetScheduled)
	case a.Reset.ScheduledAt > 0 && a.Reset.ScheduledAt <= time.Now().Unix():
		return
	case (a.Reset.FiveHour > 0 || a.Reset.SevenDay > 0) && !(a.Reset.AutoHold && a.Reset.Result == "unknown"):
		_, err = runOpenAIReset(ctx, a, resetAuto)
	default:
		var claimed bool
		claimed, err = model.ClaimOpenAIUsageProbe(id)
		if claimed && err == nil {
			var status int
			status, _, err = OpenAIAccountUsage(ctx, id)
			if err == nil && status != 200 {
				err = fmt.Errorf("usage status %d", status)
			}
		}
	}
	if err != nil && !errors.Is(err, model.ErrOpenAIResetChanged) {
		common.SysError(fmt.Sprintf("检查 OpenAI 账号 #%d 用量失败", id))
	}
}
