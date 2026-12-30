package field

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OrderColumns renders Asc and Desc on plain columns using the statement's
// quoting rules. More complex expressions require a separate statement.
func OrderColumns(stmt *gorm.Statement, columns []Expr) (string, bool) {
	if len(columns) == 0 {
		return "", false
	}

	// Check the whole list before calling the dialector. A mixed list must
	// run every expression through the original builder exactly once.
	var local [4]clause.Expr
	orders := local[:]
	if len(columns) > len(local) {
		orders = make([]clause.Expr, len(columns))
	}
	for i, column := range columns {
		e, ok := column.(expr)
		if !ok {
			return "", false
		}
		order, ok := e.e.(clause.Expr)
		if !ok || (order.SQL != "? ASC" && order.SQL != "? DESC") || len(order.Vars) != 1 || order.WithoutParentheses {
			return "", false
		}
		c, ok := order.Vars[0].(clause.Column)
		if !ok || c.Raw || c.Name == clause.PrimaryKey || c.Table == clause.CurrentTable {
			return "", false
		}
		orders[i] = order
	}

	var b strings.Builder
	b.Grow(32 * len(columns))
	for i, order := range orders[:len(columns)] {
		if i != 0 {
			b.WriteByte(',')
		}
		stmt.QuoteTo(&b, order.Vars[0])
		b.WriteString(order.SQL[1:])
	}
	return b.String(), true
}
