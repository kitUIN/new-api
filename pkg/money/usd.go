// Package money provides fixed-precision US dollars. SQL and JSON values are
// decimal dollars. The private scale is a precision choice, never a price or
// a configurable conversion rate.
package money

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type USD int64

const places = 9
const Dollar USD = 1_000_000_000

func (a USD) Decimal() decimal.Decimal { return decimal.New(int64(a), -places) }
func (a USD) String() string           { return a.Decimal().String() }
func (a USD) Float64() float64         { return a.Decimal().InexactFloat64() }

func FromDecimal(d decimal.Decimal) (USD, error) {
	if d.Abs().GreaterThan(decimal.New(9223372036854775807, -places)) {
		return 0, errors.New("USD amount out of range")
	}
	return USD(d.Shift(places).Round(0).IntPart()), nil
}

func Parse(s string) (USD, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil || d.Exponent() < -100 || d.Exponent() > 100 {
		return 0, fmt.Errorf("invalid USD amount %q", s)
	}
	return FromDecimal(d)
}

// Round rounds a computed charge once at the ledger boundary.
func Round(d decimal.Decimal) USD {
	a, err := FromDecimal(d)
	if err != nil {
		panic(err)
	}
	return a
}

func (a USD) MarshalJSON() ([]byte, error) { return []byte(a.String()), nil }
func (a *USD) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	return a.Scan(strings.Trim(string(b), "\""))
}
func (a USD) Value() (driver.Value, error) { return a.String(), nil }
func (a *USD) Scan(value any) error {
	if value == nil {
		*a = 0
		return nil
	}
	if v, ok := value.([]byte); ok {
		value = string(v)
	}
	if v, ok := value.(USD); ok {
		*a = v
		return nil
	}
	n, err := Parse(fmt.Sprint(value))
	if err == nil {
		*a = n
	}
	return err
}
func (USD) GormDataType() string { return "usd" }
func (USD) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "sqlite" {
		return "numeric"
	}
	return "decimal(30,9)"
}
