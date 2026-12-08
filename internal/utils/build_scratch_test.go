package utils

import (
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/utils/tests"
)

func TestExpressionVarsRequiresExactOwnerAndClearsOnlyNewArguments(t *testing.T) {
	owner := &gorm.Statement{DB: &gorm.DB{Config: &gorm.Config{Dialector: tests.DummyDialector{}}}, Vars: []interface{}{"actual argument"}}
	UseBuildScratch(owner)
	clone := &gorm.Statement{Vars: owner.Vars}
	owner.Settings.Range(func(key, value interface{}) bool {
		clone.Settings.Store(key, value)
		return true
	})
	expression := clause.Expr{SQL: "?", Vars: []interface{}{1}}
	vars, scratch := ExpressionVars(clone, expression)
	if scratch != nil || len(vars) != 1 || vars[0] != nil {
		t.Fatalf("copied marker must not share a buffer: vars=%v scratch=%v", vars, scratch)
	}
	vars, scratch = ExpressionVars(owner, expression)
	if scratch == nil || len(vars) != 1 || vars[0] != nil {
		t.Fatalf("owner prefix=%v scratch=%v", vars, scratch)
	}
	_, nested := ExpressionVars(owner, expression)
	if nested != nil {
		t.Fatal("reentrant acquisition must use an independent buffer")
	}
	building := &gorm.Statement{Vars: append(vars, "temporary")}
	ReleaseExpressionVars(scratch, building)
	owner.Vars = append(owner.Vars, "next argument")
	vars, scratch = ExpressionVars(owner, expression)
	if scratch == nil || len(vars) != 2 || vars[0] != nil || vars[1] != nil {
		t.Fatalf("reused prefix must contain nil values: %v", vars)
	}
	ReleaseExpressionVars(scratch, &gorm.Statement{Vars: vars})
	if owner.Vars[0] != "actual argument" || owner.Vars[1] != "next argument" {
		t.Fatalf("real arguments were modified: %v", owner.Vars)
	}
}

type mutatingExpression struct{}

func (mutatingExpression) Build(builder clause.Builder) {
	stmt := builder.(*gorm.Statement)
	stmt.Vars[0] = "custom mutation"
	builder.AddVar(builder, 9)
}

func TestExpressionVarsCustomNestedBuilderCannotPolluteScratch(t *testing.T) {
	owner := &gorm.Statement{DB: &gorm.DB{Config: &gorm.Config{Dialector: tests.DummyDialector{}}}, Vars: []interface{}{"real argument"}}
	UseBuildScratch(owner)
	custom := clause.Expr{SQL: "?", Vars: []interface{}{mutatingExpression{}}}
	vars, scratch := ExpressionVars(owner, custom)
	if scratch != nil {
		t.Fatal("unknown nested clause.Expression must retain independent allocation")
	}
	// A custom builder may legally mutate the independent, nil-filled prefix.
	vars[0] = "custom mutation"
	known := clause.Expr{SQL: "?+?", Vars: []interface{}{clause.Column{Name: "id"}, 1}}
	vars, scratch = ExpressionVars(owner, known)
	if scratch == nil || len(vars) != 1 || vars[0] != nil {
		t.Fatalf("custom builder polluted the reusable prefix: %v", vars)
	}
	ReleaseExpressionVars(scratch, &gorm.Statement{Vars: vars})
	if owner.Vars[0] != "real argument" {
		t.Fatalf("owner Vars changed: %v", owner.Vars)
	}
}

type wrappedScratchDialector struct{ tests.DummyDialector }

// A matching dialect name must not grant a custom type access to scratch.
func (wrappedScratchDialector) Name() string { return "mysql" }

func TestBuildScratchOnlyEnablesKnownDialectorTypes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dialector gorm.Dialector
		want      bool
	}{
		{"dummy-value", tests.DummyDialector{}, true},
		{"dummy-pointer", &tests.DummyDialector{}, true},
		{"mysql-value", mysql.Dialector{}, true},
		{"mysql-pointer", &mysql.Dialector{}, true},
		{"wrapper-value", wrappedScratchDialector{}, false},
		{"wrapper-pointer", &wrappedScratchDialector{}, false},
		{"nil", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmt := &gorm.Statement{DB: &gorm.DB{Config: &gorm.Config{Dialector: tc.dialector}}}
			UseBuildScratch(stmt)
			vars, scratch := ExpressionVars(stmt, clause.Expr{SQL: "?", Vars: []interface{}{1}})
			if (scratch != nil) != tc.want {
				t.Fatalf("scratch enabled=%v want=%v", scratch != nil, tc.want)
			}
			if scratch != nil {
				ReleaseExpressionVars(scratch, &gorm.Statement{Vars: vars})
			}
		})
	}
}
