package types

import (
	"database/sql/driver"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"

	"github.com/QuantumNous/new-api/common"
)

// TemporaryLots records only the dated portion of a balance or charge. The
// difference from the total is unrestricted, including pre-migration credits.
type TemporaryLot struct {
	Quota       money.USD `json:"quota"`
	ExpiresAt   int64     `json:"expires_at"`
	Description string    `json:"description"`
}

type TemporaryLots []TemporaryLot

func (lots TemporaryLots) Value() (driver.Value, error) {
	if len(lots) == 0 {
		return nil, nil
	}
	data, err := common.Marshal(lots)
	return string(data), err
}

func (lots *TemporaryLots) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*lots = nil
		return nil
	case string:
		return common.UnmarshalJsonStr(v, lots)
	case []byte:
		return common.Unmarshal(v, lots)
	default:
		return fmt.Errorf("unexpected temporary quota value %T", v)
	}
}
