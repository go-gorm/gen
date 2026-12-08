package gen

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"gorm.io/gen/field"
)

type groupByExpressionsKey struct{}

// groupExpressionState is immutable so a cloned GORM statement can safely
// retain it while a derived query adds another grouping expression.
type groupExpressionState struct {
	columns []clause.Column
	exprs   map[int][]field.Expr
}

// groupByExpressions leaves ordinary, argument-free grouping on GORM's original
// path. Parameterized expressions must be built when GROUP BY is emitted, so
// their bind variables follow SELECT/WHERE arguments and precede HAVING.
func groupByExpressions(db *gorm.DB, query string, exprs []field.Expr, hasArgs bool) *gorm.DB {
	tx := db.Group(query)
	if !hasArgs {
		return tx
	}

	c := tx.Statement.Clauses["GROUP BY"]
	group := c.Expression.(clause.GroupBy)
	state := &groupExpressionState{
		columns: append([]clause.Column(nil), group.Columns...),
		exprs:   make(map[int][]field.Expr),
	}
	if previous, ok := tx.Statement.Settings.Load(groupByExpressionsKey{}); ok {
		if previous, ok := previous.(*groupExpressionState); ok && previous.matches(group.Columns) {
			for index, columns := range previous.exprs {
				state.exprs[index] = columns
			}
		}
	}
	// GORM Group adds one column containing this call's comma-separated SQL.
	state.exprs[len(group.Columns)-1] = append([]field.Expr(nil), exprs...)
	c.Builder = func(c clause.Clause, builder clause.Builder) {
		group, ok := c.Expression.(clause.GroupBy)
		if !ok {
			// A caller may deliberately replace the clause's expression.
			c.Builder = nil
			c.Build(builder)
			return
		}
		c.Builder = nil
		c.Expression = groupWithExpressions{GroupBy: group, exprs: state.exprs}
		// Keep the standard clause framing and Before/After extensions intact.
		c.Build(builder)
	}
	tx.Statement.Clauses["GROUP BY"] = c
	tx.Statement.Settings.Store(groupByExpressionsKey{}, state)
	// Derived groupings must not mutate the statement owning this metadata.
	return tx.Session(&gorm.Session{})
}

func (state *groupExpressionState) matches(columns []clause.Column) bool {
	if len(columns) < len(state.columns) {
		return false
	}
	for i, column := range state.columns {
		if columns[i] != column {
			return false
		}
	}
	return true
}

// The stored clause.Expression remains clause.GroupBy for GORM's Group/Having
// merge rules and custom dialector ClauseBuilders. This wrapper exists only
// while the clause's local Builder renders its typed columns.
type groupWithExpressions struct {
	clause.GroupBy
	exprs map[int][]field.Expr
}

func (group groupWithExpressions) Build(builder clause.Builder) {
	for index, column := range group.Columns {
		if index > 0 {
			_ = builder.WriteByte(',')
		}
		if exprs, ok := group.exprs[index]; ok {
			for i, expr := range exprs {
				if i > 0 {
					_ = builder.WriteByte(',')
				}
				expr.Build(builder)
			}
		} else {
			builder.WriteQuoted(column)
		}
	}
	if len(group.Having) > 0 {
		_, _ = builder.WriteString(" HAVING ")
		clause.Where{Exprs: group.Having}.Build(builder)
	}
}
