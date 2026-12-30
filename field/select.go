package field

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (e expr) selectColumn() (clause.Column, bool) {
	c := e.col
	return c, e.e == nil && len(e.buildOpts) == 0 && !c.Raw && c.Name != "*" &&
		c.Name != clause.PrimaryKey && c.Table != clause.CurrentTable
}

// SelectColumns quotes a list of plain column references for DB.Select.
// It returns false for expressions that need binding or statement-specific
// handling. Each result is an independent slice backed by one SQL buffer.
func SelectColumns(stmt *gorm.Statement, columns []Expr) ([]string, bool) {
	if len(columns) == 0 {
		return nil, false
	}
	var b strings.Builder
	var names []string
	for i, e := range columns {
		field, ok := e.(interface{ selectColumn() (clause.Column, bool) })
		if !ok {
			return nil, false
		}
		c, ok := field.selectColumn()
		if !ok {
			return nil, false
		}
		if i == 0 {
			names = make([]string, len(columns))
			b.Grow(len(columns) * 32)
		}
		start := b.Len()
		if c.Table != "" {
			stmt.DB.Dialector.QuoteTo(&b, c.Table)
			b.WriteByte('.')
		}
		stmt.DB.Dialector.QuoteTo(&b, c.Name)
		if c.Alias != "" {
			b.WriteString(" AS ")
			stmt.DB.Dialector.QuoteTo(&b, c.Alias)
		}
		names[i] = b.String()[start:]
		// Preserve the existing Select(string, args...) placeholder rules.
		if i == 0 && len(columns) > 1 && strings.ContainsAny(names[i], "?@") {
			return nil, false
		}
	}
	return names, true
}
