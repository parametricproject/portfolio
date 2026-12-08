package storage

import (
	"database/sql/driver"
	"math/big"
	"strings"

	"modernc.org/sqlite"
	"portfolio/internal/core"
)

// Represent a validated decimal as an integer significand and exponent. This
// does not expand the exponent or round adjacent integers to binary64.
func decimalKey(value string) string {
	mantissa, exponent, _ := strings.Cut(strings.ToLower(value), "e")
	var power big.Int
	if exponent != "" {
		power.SetString(exponent, 10)
	}
	negative := strings.HasPrefix(mantissa, "-")
	mantissa = strings.TrimLeft(mantissa, "+-")
	integer, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(integer+fraction, "0")
	if digits == "" {
		return "0"
	}
	significant := strings.TrimRight(digits, "0")
	power.Add(&power, big.NewInt(int64(len(digits)-len(significant)-len(fraction))))
	if negative {
		significant = "-" + significant
	}
	return significant + "e" + power.String()
}
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("portfolio_decimal_key", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok || len(s) > 16384 || !core.ValidSourceValue("decimal", s) {
			return nil, nil
		}
		return decimalKey(s), nil
	})
}
