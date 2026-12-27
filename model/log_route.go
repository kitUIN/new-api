package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

// GroupRouteStep is visible to the owner. Keep upstream identifiers, session
// keys and internal combination scopes out of this type.
type GroupRouteStep struct {
	Reason string   `json:"reason"`
	Group  string   `json:"group,omitempty"`
	Rank   int      `json:"rank,omitempty"` // 1-based position in the eligible groups
	Ratio  *float64 `json:"ratio,omitempty"`
}

// ChannelRouteStep is admin-only. Capture the actual pool at the draw, not a
// second query against a possibly changed channel configuration.
type ChannelRouteStep struct {
	Attempt       int    `json:"attempt,omitempty"`
	Reason        string `json:"reason"`
	Group         string `json:"group"`
	Channel       int    `json:"channel"`
	Priority      int64  `json:"priority"`
	PriorityRetry int    `json:"priority_retry,omitempty"`
	Candidates    int    `json:"candidates,omitempty"`
	Weight        int    `json:"weight,omitempty"`
	TotalWeight   int    `json:"total_weight,omitempty"`
	Blocked       int    `json:"blocked,omitempty"`
	MatchedModel  string `json:"matched_model,omitempty"`
}

const routeTraceKey = "relay_route_trace"

type routeTrace struct {
	groups   []GroupRouteStep
	channels []ChannelRouteStep
}

func requestRoute(c *gin.Context) *routeTrace {
	if v, ok := c.Get(routeTraceKey); ok {
		return v.(*routeTrace)
	}
	trace := &routeTrace{}
	c.Set(routeTraceKey, trace)
	return trace
}

// Bound long failover chains, keeping both the entry and the latest decision.
func appendRouteStep[T any](steps []T, step, omitted T) []T {
	const limit = 24
	if len(steps) < limit {
		return append(steps, step)
	}
	steps[limit-2], steps[limit-1] = omitted, step
	return steps
}

func (step GroupRouteStep) Record(c *gin.Context) {
	if c == nil {
		return
	}
	trace := requestRoute(c)
	if n := len(trace.groups); n > 0 {
		prev := trace.groups[n-1]
		if prev.Reason == step.Reason && prev.Group == step.Group && prev.Rank == step.Rank {
			return
		}
	}
	trace.groups = appendRouteStep(trace.groups, step, GroupRouteStep{Reason: "omitted"})
}

func TraceGroup(c *gin.Context, reason, group string) {
	GroupRouteStep{Reason: reason, Group: group}.Record(c)
}

func (step ChannelRouteStep) Record(c *gin.Context) {
	if c == nil {
		return
	}
	trace := requestRoute(c)
	if r := routing.From(c); r != nil {
		step.Attempt = max(1, r.Decision.Attempt)
	}
	trace.channels = appendRouteStep(trace.channels, step, ChannelRouteStep{Reason: "omitted"})
}

func appendRouteTrace(c *gin.Context, other map[string]any) map[string]any {
	v, ok := c.Get(routeTraceKey)
	if !ok {
		return other
	}
	trace := v.(*routeTrace)
	if other == nil {
		other = make(map[string]any)
	}
	if len(trace.groups) > 0 {
		other["group_route"] = trace.groups
	}
	if len(trace.channels) > 0 {
		admin, _ := other["admin_info"].(map[string]any)
		if admin == nil {
			admin = make(map[string]any)
		}
		admin["channel_route"] = trace.channels
		if r := routing.From(c); r != nil {
			admin["route_decision"] = r.Decision
		}
		other["admin_info"] = admin
	}
	return other
}

// Pending snapshots and fallback errors may have been serialized before a retry.
func (log *Log) refreshRouteTrace(c *gin.Context) {
	if _, ok := c.Get(routeTraceKey); !ok {
		return
	}
	var other map[string]any
	if log.Other != "" && common.UnmarshalJsonStr(log.Other, &other) != nil {
		return
	}
	log.Other = common.MapToJsonStr(appendRouteTrace(c, other))
}

// Personal and token endpoints historically return other admin_info fields.
// Omit channel selection and upstream fallback details, including on live rows.
func hideAdminChannelDetails(logs []*Log) {
	for _, log := range logs {
		for _, field := range []string{"admin_info.channel_route", "admin_info.route_decision", "ws_sse_fallback_started"} {
			key := strings.TrimPrefix(field, "admin_info.")
			if !strings.Contains(log.Other, `"`+key+`"`) {
				continue
			}
			other, err := sjson.Delete(log.Other, field)
			if err != nil {
				log.Other = ""
				break
			}
			log.Other = other
		}
	}
}

// AdminRouteTrace returns the same bounded steps that a real request logs.
func AdminRouteTrace(c *gin.Context) ([]GroupRouteStep, []ChannelRouteStep) {
	trace := requestRoute(c)
	return trace.groups, trace.channels
}
