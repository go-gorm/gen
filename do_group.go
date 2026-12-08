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
	if c.Builder == nil {
		// A plugin's existing builder owns the clause. Never replace it; the
		// default builder reads the current statement's immutable metadata.
		c.Builder = buildGroupExpressions
	}
	tx.Statement.Clauses["GROUP BY"] = c
	tx.Statement.Settings.Store(groupByExpressionsKey{}, state)
	// Derived groupings must not mutate the statement owning this metadata.
	return tx.Session(&gorm.Session{})
}

func buildGroupExpressions(c clause.Clause, builder clause.Builder) {
	c.Builder = nil
	group, groupOK := c.Expression.(clause.GroupBy)
	stmt, statementOK := builder.(*gorm.Statement)
	if groupOK && statementOK {
		if stored, ok := stmt.Settings.Load(groupByExpressionsKey{}); ok {
			if state, ok := stored.(*groupExpressionState); ok && state.matches(group.Columns) {
				c.Expression = groupWithExpressions{GroupBy: group, exprs: state.exprs}
			}
		}
	}
	// Keep GORM's normal clause framing and the original builder type for
	// custom Before/After expressions and HAVING conditions.
	c.Build(builder)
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
	columns := group.GroupBy
	columns.Having = nil
	columns.Build(&groupColumnBuilder{Builder: builder, exprs: group.exprs})
	clause.GroupBy{Having: group.Having}.Build(builder)
}

// Only intercept GroupBy's column writes; nested typed expressions receive the
// original builder, and HAVING is rendered by GORM without this adapter.
type groupColumnBuilder struct {
	clause.Builder
	exprs map[int][]field.Expr
	index int
}

func (builder *groupColumnBuilder) WriteQuoted(column interface{}) {
	index := builder.index
	builder.index++
	if exprs, ok := builder.exprs[index]; ok {
		for n, expr := range exprs {
			if n > 0 {
				_ = builder.WriteByte(',')
			}
			expr.Build(builder.Builder)
		}
		return
	}
	builder.Builder.WriteQuoted(column)
}
