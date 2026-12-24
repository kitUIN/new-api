package setting

import (
	"errors"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

// Replace all limits together so a request sees one immutable policy.
type RelayConcurrency struct {
	GroupDefault   int            `json:"group_default"`
	UserDefault    int            `json:"user_default"`
	ChannelDefault int            `json:"channel_default"`
	QueueLimit     int            `json:"queue_limit"`
	Groups         map[string]int `json:"groups"`
	Users          map[string]int `json:"users"`
	Channels       map[string]int `json:"channels"`
}

var relayConcurrency atomic.Pointer[RelayConcurrency]

// Try other eligible channels before queuing new sessions by default.
var GroupOverflowAtCapacityEnabled atomic.Bool

// Existing session routes survive API key group edits by default.
var SessionRerouteOnTokenGroupChangeEnabled atomic.Bool

func defaultRelayConcurrency() *RelayConcurrency {
	return &RelayConcurrency{
		UserDefault: 4, ChannelDefault: 8, QueueLimit: 4,
		Groups: map[string]int{}, Users: map[string]int{}, Channels: map[string]int{},
	}
}

func init() {
	relayConcurrency.Store(defaultRelayConcurrency())
	GroupOverflowAtCapacityEnabled.Store(true)
}

func ParseRelayConcurrency(value string) (*RelayConcurrency, error) {
	// Missing fields inherit defaults, including policies saved before channel limits existed.
	limits := defaultRelayConcurrency()
	if err := common.UnmarshalJsonStr(value, &limits); err != nil || limits == nil {
		return nil, errors.New("invalid relay concurrency policy")
	}
	valid := func(n int) bool { return n >= 0 && n <= 100000000 }
	if !valid(limits.QueueLimit) {
		return nil, errors.New("invalid concurrency queue limit")
	}
	if !valid(limits.GroupDefault) || !valid(limits.UserDefault) || !valid(limits.ChannelDefault) {
		return nil, errors.New("invalid default concurrency limit")
	}
	for name, n := range limits.Groups {
		if name == "" || strings.TrimSpace(name) != name || !valid(n) {
			return nil, errors.New("invalid group concurrency limit")
		}
	}
	for _, overrides := range []map[string]int{limits.Users, limits.Channels} {
		for key, n := range overrides {
			id, err := strconv.Atoi(key)
			if err != nil || id <= 0 || strconv.Itoa(id) != key || !valid(n) {
				return nil, errors.New("invalid user or channel concurrency limit")
			}
		}
	}
	return limits, nil
}

func UpdateRelayConcurrency(value string) error {
	limits, err := ParseRelayConcurrency(value)
	if err == nil {
		relayConcurrency.Store(limits)
	}
	return err
}

func RelayConcurrencyJSON() string {
	b, _ := common.Marshal(relayConcurrency.Load())
	return string(b)
}

func RelayConcurrencyLimits(group string, user, channel int) (int, int, int) {
	g, u, ch, _ := RelayAdmissionLimits(group, user, channel)
	return g, u, ch
}

// RelayAdmissionLimits resolves caps and the shared queue allowance from a single policy snapshot.
func RelayAdmissionLimits(group string, user, channel int) (int, int, int, int) {
	policy := relayConcurrency.Load()
	g, ok := policy.Groups[group]
	if !ok {
		g = policy.GroupDefault
	}
	u, ok := policy.Users[strconv.Itoa(user)]
	if !ok {
		u = policy.UserDefault
	}
	ch, ok := policy.Channels[strconv.Itoa(channel)]
	if !ok {
		ch = policy.ChannelDefault
	}
	return g, u, ch, policy.QueueLimit
}
