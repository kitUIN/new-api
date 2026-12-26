package service

import (
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/gin-gonic/gin"
)

const (
	quotaRotationKey     = "oauth_quota_rotation"
	codexContinuationKey = "oauth_codex_continuation"
	quotaLimitKey        = "oauth_quota_limit"
)

// A session migrating to another channel is a new assignment there.
// Unrecognized history or an arbitrary session id cannot bypass the threshold.
func ExistingOAuthSession(c *gin.Context, channelID int) bool {
	if c == nil || channelID <= 0 {
		return false
	}
	if session := currentRelaySession(c); session != nil {
		return session.LastChannelID == channelID
	}
	return c.GetInt(codexContinuationKey) == channelID
}

type OAuthQuotaError struct{ Limit model.OpenAIQuotaLimit }

func (e *OAuthQuotaError) Error() string {
	reset := time.Unix(e.Limit.Until, 0).In(time.FixedZone("UTC+8", 8*3600))
	return fmt.Sprintf("站内订阅账号用量已达%s限制,请于%s（UTC+8）重置后使用", e.Limit.Window, reset.Format("2006-01-02 15:04:05"))
}

// Across accounts the first usable reset wins. Never expose account IDs.
func recordQuotaLimit(c *gin.Context, limit model.OpenAIQuotaLimit) {
	if c == nil {
		return
	}
	previous, _ := c.Get(quotaLimitKey)
	if old, ok := previous.(model.OpenAIQuotaLimit); !ok || limit.Until < old.Until {
		c.Set(quotaLimitKey, limit)
	}
}

func quotaSelectionError(c *gin.Context) error {
	if c != nil {
		if value, ok := c.Get(quotaLimitKey); ok {
			if limit, ok := value.(model.OpenAIQuotaLimit); ok && limit.Until > routing.Now(c).Unix() {
				return &OAuthQuotaError{Limit: limit}
			}
		}
	}
	return nil
}
