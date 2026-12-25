// Package routing holds the request-scoped routing plan and retry policy.
// It has no database or provider dependencies.
package routing

import (
	"github.com/gin-gonic/gin"
	"math/rand"
	"time"
)

const contextKey = "relay_route_context"

// RouteContext keeps the entry policy separate from the current attempt.
// A request (or WS connection) has one owner. Logs take value snapshots.
type RouteContext struct {
	Now    func() time.Time `json:"-"`
	Draw   func(int) int    `json:"-"`
	Policy *RetryPolicy     `json:"-"`

	UserGroup      string        `json:"user_group"`
	RequestedGroup string        `json:"requested_group"`
	Model          string        `json:"model"`
	Preview        bool          `json:"-"`
	AutoGroups     []string      `json:"-"`
	Decision       RouteDecision `json:"decision"`
}

// RouteDecision contains no credentials or session identifiers.
type RouteDecision struct {
	RequestModel   string `json:"request_model"`
	UpstreamModel  string `json:"upstream_model,omitempty"`
	Selector       string `json:"selector"`
	FailoverLevel  *int   `json:"failover_level,omitempty"`
	Combination    string `json:"combination,omitempty"`
	ActualGroup    string `json:"actual_group"`
	RateLimitGroup string `json:"rate_limit_group,omitempty"`
	ChannelID      int    `json:"channel_id"`
	AccountID      int    `json:"account_id,omitempty"`
	KeyIndex       *int   `json:"key_index,omitempty"`
	SessionLocked  bool   `json:"session_locked"`
	Attempt        int    `json:"attempt"`
	MaxAttempts    int    `json:"max_attempts,omitempty"`
}

func Begin(c *gin.Context, userGroup, requestedGroup, model string) *RouteContext {
	r := &RouteContext{UserGroup: userGroup, RequestedGroup: requestedGroup, Model: model}
	c.Set(contextKey, r)
	return r
}

func From(c *gin.Context) *RouteContext {
	if c == nil {
		return nil
	}
	value, _ := c.Get(contextKey)
	r, _ := value.(*RouteContext)
	return r
}

func IsPreview(c *gin.Context) bool { r := From(c); return r != nil && r.Preview }

// Candidate retains its original rank, even if the request skips earlier groups.
type Candidate struct {
	Group string
	Index int
}

// First walks an ordered plan without advancing persistent health state.
// A hard lock restricts the entire search. A soft preference only changes
// ordering. Unexpected lookup errors are terminal, ineligible groups are skipped.
func First[T any](groups []string, start int, locked string, try func(Candidate) (*T, error)) (*T, Candidate, error) {
	for i := start; i < len(groups); i++ {
		if locked != "" && groups[i] != locked {
			continue
		}
		candidate := Candidate{Group: groups[i], Index: i}
		result, err := try(candidate)
		if err != nil || result != nil {
			return result, candidate, err
		}
	}
	return nil, Candidate{}, nil
}

// ActualGroup keeps transport-specific paths that have no plan compatible.
func ActualGroup(c *gin.Context, fallback string) string {
	if r := From(c); r != nil && r.Decision.ActualGroup != "" {
		return r.Decision.ActualGroup
	}
	if c != nil && c.GetString("auto_group") != "" {
		return c.GetString("auto_group")
	}
	return fallback
}

type RetryPolicy struct {
	Retries, Limit int
	Window         time.Duration
}

func Now(c *gin.Context) time.Time {
	if plan := From(c); plan != nil && plan.Now != nil {
		return plan.Now()
	}
	return time.Now()
}
func Draw(c *gin.Context) func(int) int {
	if plan := From(c); plan != nil && plan.Draw != nil {
		return plan.Draw
	}
	return rand.Intn
}
