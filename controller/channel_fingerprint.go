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

var fingerprintDetector = channelDetector[model.FingerprintResult]{
	label: "指纹检测",
	config: func(ch *model.Channel) (string, bool) {
		return ch.Fingerprint.Model, ch.Fingerprint.IsStream()
	},
	dueIDs: model.DueFingerprintChannelIDs,
	claim:  (*model.Channel).ClaimFingerprint,
	setSchedule: func(ch *model.Channel, name string, minutes int, now int64, stream bool) error {
		return ch.SetFingerprintSchedule(name, minutes, now, stream)
	},
	detect: service.DetectChannelFingerprint,
	finish: finishChannelFingerprint,
}

func TestChannelFingerprint(c *gin.Context) {
	fingerprintDetector.test(c)
}

func UpdateChannelFingerprintSchedule(c *gin.Context) {
	fingerprintDetector.updateSchedule(c)
}

func finishChannelFingerprint(ch *model.Channel, name string, scheduled bool, result model.FingerprintResult, failure string) {
	if failure != "" {
		result.Decision = failure
	}
	result.TestedAt = common.GetTimestamp()
	result.Model = name
	if err := ch.FinishFingerprint(scheduled, result); err != nil {
		common.SysError(fmt.Sprintf("saving fingerprint for channel %d failed: %v", ch.Id, err))
	}
	if message := fingerprintAlert(ch, scheduled, result); message != "" {
		setting.SendQQGroupChangeNotification(setting.QQGroupChangeNotifyEventFingerprintMismatch, message, "fingerprint mismatch notify")
	}
}

func fingerprintAlert(ch *model.Channel, scheduled bool, result model.FingerprintResult) string {
	if !scheduled {
		return ""
	}
	// Match the red fingerprint results in the channel's detection history.
	switch result.Decision {
	case "not_model":
		return fmt.Sprintf("渠道指纹不符：渠道 #%d %s，模型 %s 的定时检测结果为不符合模型回复特征。", ch.Id, ch.Name, result.Model)
	case "scored", "partial":
		expected := strings.TrimSpace(result.Model)
		candidate := strings.TrimSpace(result.Prediction)
		if candidate == "" || strings.EqualFold(expected, candidate) {
			return ""
		}
		detail := ""
		if result.Decision == "partial" {
			detail = fmt.Sprintf("，仅有 %d 份有效样本", result.UsedOutputs)
		} else if result.Probability != nil {
			detail = fmt.Sprintf("，库内置信度 %.2f%%", *result.Probability*100)
		}
		return fmt.Sprintf("渠道指纹不符：渠道 #%d %s，定时检测指定模型 %s，最相近的候选模型为 %s%s。", ch.Id, ch.Name, expected, candidate, detail)
	default:
		return ""
	}
}
