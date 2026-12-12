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
	GroupDefault int            `json:"group_default"`
	UserDefault  int            `json:"user_default"`
	Groups       map[string]int `json:"groups"`
	Users        map[string]int `json:"users"`
}

var relayConcurrency atomic.Pointer[RelayConcurrency]

func HasRelayConcurrency() bool {
	p := relayConcurrency.Load()
	return p != nil && (p.GroupDefault > 0 || p.UserDefault > 0 || len(p.Groups) > 0 || len(p.Users) > 0)
}

func ParseRelayConcurrency(value string) (*RelayConcurrency, error) {
	var limits *RelayConcurrency
	if err := common.UnmarshalJsonStr(value, &limits); err != nil || limits == nil {
		return nil, errors.New("invalid relay concurrency policy")
	}
	valid := func(n int) bool { return n >= 0 && n <= 100000000 }
	if !valid(limits.GroupDefault) || !valid(limits.UserDefault) {
		return nil, errors.New("invalid default concurrency limit")
	}
	for name, n := range limits.Groups {
		if name == "" || strings.TrimSpace(name) != name || !valid(n) {
			return nil, errors.New("invalid group concurrency limit")
		}
	}
	for key, n := range limits.Users {
		id, err := strconv.Atoi(key)
		if err != nil || id <= 0 || strconv.Itoa(id) != key || !valid(n) {
			return nil, errors.New("invalid user concurrency limit")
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
	if policy := relayConcurrency.Load(); policy != nil {
		b, _ := common.Marshal(policy)
		return string(b)
	}
	return `{"group_default":0,"user_default":0,"groups":{},"users":{}}`
}

func RelayConcurrencyLimits(group string, user int) (int, int) {
	policy := relayConcurrency.Load()
	if policy == nil {
		return 0, 0
	}
	g, ok := policy.Groups[group]
	if !ok {
		g = policy.GroupDefault
	}
	u, ok := policy.Users[strconv.Itoa(user)]
	if !ok {
		u = policy.UserDefault
	}
	return g, u
}
