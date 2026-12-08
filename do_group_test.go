package gen

import (
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/utils/tests"

	"gorm.io/gen/field"
)

func TestGroupPreservesExistingClauseBuilder(t *testing.T) {
	for _, installed := range []string{"before-gen-group", "after-gen-group"} {
		t.Run(installed, func(t *testing.T) {
			d := expressionTestDO(t, tests.DummyDialector{})
			id := field.NewInt("expression_rows", "id")
			if installed == "after-gen-group" {
				d = d.Group(id.Add(2)).(*DO)
			}
			called := 0
			c := d.db.Statement.Clauses["GROUP BY"]
			c.Name = "GROUP BY"
			if c.Expression == nil {
				c.Expression = clause.GroupBy{}
			}
			c.Builder = func(c clause.Clause, builder clause.Builder) {
				called++
				if _, ok := c.Expression.(clause.GroupBy); !ok {
					t.Error("custom builder must retain the standard GroupBy representation")
				}
				_, _ = builder.WriteString("GROUP BY 1")
			}
			d.db.Statement.Clauses["GROUP BY"] = c
			var result []expressionTestModel
			tx := d.Group(id.Add(3)).Group(id.Add(4)).Having(id.Count().Gt(0)).underlyingDB().Find(&result)
			if tx.Error != nil || called != 1 || !strings.HasSuffix(tx.Statement.SQL.String(), "GROUP BY 1") || len(tx.Statement.Vars) != 0 {
				t.Fatalf("custom builder called=%d SQL=%q vars=%v error=%v", called, tx.Statement.SQL.String(), tx.Statement.Vars, tx.Error)
			}
		})
	}
}

type groupStatementHaving struct {
	t      *testing.T
	called *bool
}

func (expr groupStatementHaving) Build(builder clause.Builder) {
	stmt, ok := builder.(*gorm.Statement)
	if !ok {
		expr.t.Fatalf("HAVING builder type=%T, want *gorm.Statement", builder)
	}
	*expr.called = true
	_, _ = stmt.WriteString("COUNT(*) > ")
	stmt.AddVar(stmt, 0)
}

func TestGroupHavingKeepsOriginalStatementBuilder(t *testing.T) {
	d := expressionTestDO(t, tests.DummyDialector{})
	id := field.NewInt("expression_rows", "id")
	called := false
	var result []expressionTestModel
	tx := d.Select(id.Add(10)).Where(id.Gt(1)).Group(id.Add(2)).underlyingDB().
		Having(groupStatementHaving{t: t, called: &called}).Find(&result)
	if tx.Error != nil || !called || !reflect.DeepEqual(tx.Statement.Vars, []interface{}{10, 1, 2, 0}) {
		t.Fatalf("HAVING called=%t SQL=%q vars=%v error=%v", called, tx.Statement.SQL.String(), tx.Statement.Vars, tx.Error)
	}
}

// Clause builders may delegate through a wrapper, without exposing a Statement.
// In that case preserve the standard GroupBy build instead of asserting a type.
type wrappedGroupBuilder struct{ clause.Builder }

func TestGroupDelegationWithoutStatementUsesStandardBuild(t *testing.T) {
	d := expressionTestDO(t, tests.DummyDialector{})
	id := field.NewInt("expression_rows", "id")
	dao := d.Group(id.Add(2))
	stmt := &gorm.Statement{DB: d.db, Clauses: map[string]clause.Clause{}}
	c := dao.underlyingDB().Statement.Clauses["GROUP BY"]
	c.Build(wrappedGroupBuilder{Builder: stmt})
	group := c.Expression.(clause.GroupBy)
	c.Builder = nil
	c.Expression = group
	want := &gorm.Statement{DB: d.db}
	c.Build(want)
	if stmt.SQL.String() != want.SQL.String() || !reflect.DeepEqual(stmt.Vars, want.Vars) {
		t.Fatalf("wrapper fallback SQL=%q vars=%v, want SQL=%q vars=%v", stmt.SQL.String(), stmt.Vars, want.SQL.String(), want.Vars)
	}
}

func TestGroupBuilderReadsEachDerivedStatementState(t *testing.T) {
	d := expressionTestDO(t, tests.DummyDialector{})
	id := field.NewInt("expression_rows", "id")
	base := d.Group(id.Add(2))
	branches := []struct {
		query Dao
		args  []interface{}
	}{
		{base.Group(id.Add(3)).Group(id.Add(4)), []interface{}{2, 3, 4}},
		{base.Group(id.Add(5)), []interface{}{2, 5}},
		{base, []interface{}{2}},
	}
	for _, branch := range branches {
		var result []expressionTestModel
		tx := branch.query.underlyingDB().Find(&result)
		if tx.Error != nil || !reflect.DeepEqual(tx.Statement.Vars, branch.args) {
			t.Fatalf("SQL=%q vars=%v want=%v error=%v", tx.Statement.SQL.String(), tx.Statement.Vars, branch.args, tx.Error)
		}
	}
}
