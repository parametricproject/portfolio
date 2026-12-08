package storage

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"unicode/utf16"

	"portfolio/internal/calc"
	"portfolio/internal/core"
)

// Table sorts consumer decimal literals before conversion to Spreadsheet
// binary64. Keep the unrounded digits, including values above 2^53.
type tableDisplay struct {
	label          string
	empty, numeric bool
	sign           int
	magnitude      *big.Int
	digits         string
}

func numberOrder(s string) (int, *big.Int, string) {
	sign := 1
	if strings.HasPrefix(s, "-") {
		sign = -1
	}
	s = strings.TrimLeft(s, "+-")
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == 'E' || r == 'e' })
	if len(parts) == 0 {
		return 0, new(big.Int), ""
	}
	whole, frac, _ := strings.Cut(parts[0], ".")
	v := whole + frac
	digits := strings.TrimLeft(v, "0")
	if digits == "" {
		return 0, new(big.Int), ""
	}
	order := big.NewInt(int64(len(whole) - len(v) + len(digits)))
	if len(parts) > 1 {
		var shift big.Int
		if _, ok := shift.SetString(parts[1], 10); ok {
			order.Add(order, &shift)
		}
	}
	return sign, order, strings.TrimRight(digits, "0")
}
func compareView(a, b tableDisplay, desc bool) int {
	if a.empty != b.empty {
		if a.empty {
			return 1
		}
		return -1
	}
	if a.numeric != b.numeric {
		if a.numeric {
			return -1
		}
		return 1
	}
	if desc {
		a, b = b, a
	}
	if a.numeric {
		if c := cmp.Compare(a.sign, b.sign); c != 0 {
			return c
		}
		if c := a.magnitude.Cmp(b.magnitude); c != 0 {
			return c * a.sign
		}
		return strings.Compare(a.digits, b.digits) * a.sign
	}
	return slices.Compare(utf16.Encode([]rune(a.label)), utf16.Encode([]rune(b.label)))
}
func (x *calculation) tableDisplay(r core.TableRow, c core.TableColumn) tableDisplay {
	raw, kind := r.Cells[c.ID], c.Type
	if kind == "projection" {
		entity := r.Cells[c.EntityColumnID]
		if entity == "" {
			return tableDisplay{label: "Empty", empty: true}
		}
		var parentDeleted, schemaDeleted int
		err := x.tx.QueryRowContext(x.ctx, `SELECT e.deleted,s.deleted,coalesce(a.value,''),s.value_type FROM native_sources e JOIN native_sources s ON s.id=? AND s.parent_id=e.parent_id LEFT JOIN native_sources a ON a.parent_id=e.id AND a.schema_id=s.id AND a.deleted=0 WHERE e.id=?`, c.AttributeID, entity).Scan(&parentDeleted, &schemaDeleted, &raw, &kind)
		if err != nil || parentDeleted != 0 || schemaDeleted != 0 {
			return tableDisplay{label: "Missing", empty: true}
		}
	} else if (kind == "entity" || kind == "file") && raw != "" {
		var name string
		err := x.tx.QueryRowContext(x.ctx, "SELECT coalesce(nullif(alias,''),name) FROM native_sources WHERE id=? AND kind=? AND deleted=0", raw, kind).Scan(&name)
		if err != nil {
			return tableDisplay{label: "Missing", empty: true}
		}
		raw = name
	}
	if raw == "" {
		return tableDisplay{label: "Empty", empty: true}
	}
	v := tableDisplay{label: raw, numeric: kind == "integer" || kind == "decimal"}
	if v.numeric {
		v.sign, v.magnitude, v.digits = numberOrder(raw)
	}
	return v
}
func (x *calculation) tableCategory(r core.TableRow, col core.TableColumn) calc.Value {
	v := x.tableDisplay(r, col)
	if v.empty {
		return calc.Blank
	}
	if v.numeric {
		return typedValue("decimal", v.label)
	}
	return calc.Text(v.label)
}
