package model

import (
	"database/sql/driver"
	"fmt"

	"github.com/QuantumNous/new-api/common"
)

// A missing field inherits from the channel. Zero is an explicit override.
type GroupChannelOverride struct {
	Priority         *int64 `json:"priority,omitempty"`
	Weight           *uint  `json:"weight,omitempty"`
	ConcurrencyLimit *int   `json:"concurrency_limit,omitempty"`
}

// Store only the non-empty overrides alongside the channel's memberships.
// Cached channels share this map read-only, including across concurrent groups.
type GroupChannelOverrides map[string]GroupChannelOverride

func (o GroupChannelOverrides) Value() (driver.Value, error) {
	if len(o) == 0 {
		return nil, nil
	}
	data, err := common.Marshal(o)
	return string(data), err
}

func (o *GroupChannelOverrides) Scan(value any) error {
	*o = nil
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return common.UnmarshalJsonStr(v, o)
	case []byte:
		return common.Unmarshal(v, o)
	default:
		return fmt.Errorf("unexpected group overrides type %T", value)
	}
}

func (channel *Channel) groupPriority(group string) int64 {
	if priority := channel.GroupOverrides[group].Priority; priority != nil {
		return *priority
	}
	return channel.GetPriority()
}

func (channel *Channel) groupWeight(group string) int {
	if weight := channel.GroupOverrides[group].Weight; weight != nil {
		return int(*weight)
	}
	return channel.GetWeight()
}
