package controller

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
)

var degradationDetector = channelDetector[model.DegradationResult]{
	label: "降智检测",
	config: func(ch *model.Channel) (string, bool) {
		return ch.Degradation.ModelName, ch.Degradation.IsStream()
	},
	dueIDs:      model.DueDegradationChannelIDs,
	claim:       (*model.Channel).ClaimDegradation,
	setSchedule: (*model.Channel).SetDegradationSchedule,
	detect:      service.DetectChannelDegradation,
	finish:      finishChannelDegradation,
}

func TestChannelDegradation(c *gin.Context) {
	degradationDetector.test(c)
}

func UpdateChannelDegradationSchedule(c *gin.Context) {
	degradationDetector.updateSchedule(c)
}

func finishChannelDegradation(ch *model.Channel, name string, scheduled bool, result model.DegradationResult, failure string) {
	if failure != "" {
		result.Decision = failure
	}
	result.TestedAt = common.GetTimestamp()
	result.Model = name
	if err := ch.FinishDegradation(scheduled, result); err != nil {
		common.SysError(fmt.Sprintf("saving degradation for channel %d failed: %v", ch.Id, err))
	}
	if message := degradationAlert(ch, scheduled, result); message != "" {
		setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventDegradationMismatch, message, "degradation mismatch notify")
	}
}

func degradationAlert(ch *model.Channel, scheduled bool, result model.DegradationResult) string {
	if !scheduled || result.Decision != "mismatch" {
		return ""
	}
	var missed []string
	for _, check := range result.Checks {
		if check.Status == "mismatch" {
			missed = append(missed, check.Prompt)
		}
	}
	return fmt.Sprintf("渠道 #%d %s 的模型 %s 未通过定时降智检测，未命中题目「%s」。", ch.Id, ch.Name, result.Model, strings.Join(missed, "」、「"))
}
