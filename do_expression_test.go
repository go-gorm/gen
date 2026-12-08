package gen

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/utils/tests"

	"gorm.io/gen/field"
)

type expressionTestModel struct {
	ID   int
	Name string
}

func (expressionTestModel) TableName() string { return "expression_rows" }

func expressionTestDO(t testing.TB, dialector gorm.Dialector) *DO {
	t.Helper()
	db, err := gorm.Open(dialector, &gorm.Config{DryRun: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	d := new(DO)
	d.UseDB(db)
	d.UseModel(expressionTestModel{})
	return d
}

// Retain the previous implementation as a compatibility/performance reference.
func legacyBuildExpr4Select(stmt *gorm.Statement, exprs ...field.Expr) (string, []interface{}) {
	if len(exprs) == 0 {
		return "", nil
	}
	var queryItems []string
	offset := len(stmt.Vars)
	newStmt := &gorm.Statement{DB: stmt.DB, Table: stmt.Table, Schema: stmt.Schema, Vars: make([]interface{}, offset)}
	for _, e := range exprs {
		query, vars := e.BuildWithArgs(newStmt)
		queryItems = append(queryItems, query.String())
		newStmt.Vars = append(newStmt.Vars, vars...)
	}
	args := newStmt.Vars[offset:]
	if len(args) == 0 {
		return queryItems[0], toInterfaceSlice(queryItems[1:])
	}
	return strings.Join(queryItems, ","), args
}

// Embedding is how applications can implement the sealed field.Expr interface.
// BuildWithArgs must retain its own behavior even if Build is overridden.
type selectBuildOverride struct{ field.Expr }

func (selectBuildOverride) Build(clause.Builder) { panic("Select must use BuildWithArgs") }

type selectPrefixMutatingDialector struct{ tests.DummyDialector }

func (selectPrefixMutatingDialector) BindVarTo(writer clause.Writer, stmt *gorm.Statement, _ interface{}) {
	if len(stmt.Vars) > 1 && stmt.Vars[0] != nil {
		_, _ = writer.WriteString("BAD_PREFIX")
	} else {
		_ = writer.WriteByte('?')
	}
	stmt.Vars[0] = "custom prefix state"
}

func TestSelectCustomDialectorPrefixMutationStaysIsolated(t *testing.T) {
	d := expressionTestDO(t, selectPrefixMutatingDialector{})
	id := field.NewInt("expression_rows", "id")
	exprs := make([]field.Expr, 40)
	for i := range exprs {
		exprs[i] = id.Add(i)
	}
	wantQuery, wantArgs := legacyBuildExpr4Select(d.db.Statement, exprs...)
	gotQuery, gotArgs := buildExpr4Select(d.db.Statement, exprs...)
	if strings.Contains(gotQuery, "BAD_PREFIX") || gotQuery != wantQuery || !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("custom dialector prefix polluted: got SQL=%q args=%v want SQL=%q args=%v", gotQuery, gotArgs, wantQuery, wantArgs)
	}
}

func TestSelectExpressionCompatibility(t *testing.T) {
	for _, dialect := range []gorm.Dialector{tests.DummyDialector{}, postgresDialector{}} {
		t.Run(dialect.Name(), func(t *testing.T) {
			d := expressionTestDO(t, dialect)
			id := field.NewInt("expression_rows", "id")
			name := field.NewString("expression_rows", "name")
			subquery := d.underlyingDB().Session(&gorm.Session{NewDB: true}).Table("other_rows").Select("id").Where("id > ?", 11)
			cases := [][]field.Expr{
				nil, {id}, {id, name}, {id.Add(1), name.Concat("prefix", "suffix").As("label")},
				{selectBuildOverride{Expr: id.Add(3)}},
				{field.ContainsSubQuery([]field.Expr{id}, subquery), id.Add(4)},
			}
			wide := make([]field.Expr, 40)
			for i := range wide {
				wide[i] = id.Add(i).As(fmt.Sprintf("projection_%d", i))
			}
			cases = append(cases, wide)
			mixed := append([]field.Expr(nil), wide...)
			mixed[20] = field.ContainsSubQuery([]field.Expr{id}, subquery)
			mixed[21] = selectBuildOverride{Expr: id.Add(21)}
			cases = append(cases, mixed)
			for index, exprs := range cases {
				for _, prefix := range [][]interface{}{nil, {"already bound", 42}} {
					stmt := &gorm.Statement{DB: d.underlyingDB(), Table: "expression_rows", Schema: d.db.Statement.Schema, Vars: append([]interface{}(nil), prefix...)}
					wantQuery, wantArgs := legacyBuildExpr4Select(stmt, exprs...)
					gotQuery, gotArgs := buildExpr4Select(stmt, exprs...)
					if gotQuery != wantQuery || !reflect.DeepEqual(gotArgs, wantArgs) {
						t.Fatalf("case %d prefix=%v: got %q %v, want %q %v", index, prefix, gotQuery, gotArgs, wantQuery, wantArgs)
					}
					if !reflect.DeepEqual(stmt.Vars, prefix) && !(len(stmt.Vars) == 0 && len(prefix) == 0) {
						t.Fatalf("input Vars changed: %v", stmt.Vars)
					}
				}
			}
		})
	}
}

func TestSelectSharedDAOConcurrent(t *testing.T) {
	d := expressionTestDO(t, postgresDialector{})
	id := field.NewInt("expression_rows", "id")
	var wg sync.WaitGroup
	for i := 1; i <= 16; i++ {
		wg.Add(1)
		go func(value int) {
			defer wg.Done()
			for iteration := 0; iteration < 20; iteration++ {
				var result []expressionTestModel
				tx := d.Select(id.Add(value), id.Add(value+1)).Where(id.Gt(value)).underlyingDB().Find(&result)
				want := []interface{}{value, value + 1, value}
				if tx.Error != nil || !reflect.DeepEqual(tx.Statement.Vars, want) {
					t.Errorf("value=%d SQL=%q vars=%v error=%v", value, tx.Statement.SQL.String(), tx.Statement.Vars, tx.Error)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	if len(d.db.Statement.Vars) != 0 || d.db.Statement.SQL.Len() != 0 {
		t.Fatal("shared base DAO was mutated")
	}
}

func TestGroupExpressionArgumentsAndMerges(t *testing.T) {
	id := field.NewInt("expression_rows", "id")
	for _, dialect := range []gorm.Dialector{tests.DummyDialector{}, postgresDialector{}} {
		t.Run(dialect.Name(), func(t *testing.T) {
			d := expressionTestDO(t, dialect)
			cases := []struct {
				name  string
				query func(*DO) *gorm.DB
				vars  []interface{}
			}{
				{"group-having", func(d *DO) *gorm.DB {
					return d.Select(id.Add(10)).Where(id.Gt(2)).Group(id.Add(3)).Having(id.Count().Gt(0)).underlyingDB()
				}, []interface{}{10, 2, 3, 0}},
				{"having-group", func(d *DO) *gorm.DB { return d.Having(id.Count().Gt(0)).Group(id.Add(3)).underlyingDB() }, []interface{}{3, 0}},
				{"multiple-groups", func(d *DO) *gorm.DB {
					return d.Group(id.Add(3)).Group(id.Add(4)).Having(id.Count().Gt(0)).underlyingDB()
				}, []interface{}{3, 4, 0}},
				{"plain-after", func(d *DO) *gorm.DB { return d.Group(id.Add(3)).Group(id).underlyingDB() }, []interface{}{3}},
				{"plain-before", func(d *DO) *gorm.DB { return d.Group(id).Group(id.Add(3)).underlyingDB() }, []interface{}{3}},
				{"underlying-group-having", func(d *DO) *gorm.DB {
					return d.Group(id.Add(3)).underlyingDB().Group("expression_rows.id").Having("COUNT(*) > ?", 0)
				}, []interface{}{3, 0}},
				{"subquery", func(d *DO) *gorm.DB {
					subquery := d.db.Session(&gorm.Session{NewDB: true}).Table("other_rows").Select("id").Where("id > ?", 7)
					return d.Group(field.ContainsSubQuery([]field.Expr{id}, subquery)).Having(id.Count().Gt(0)).underlyingDB()
				}, []interface{}{7, 0}},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					var dest []expressionTestModel
					tx := tc.query(d).Find(&dest)
					if tx.Error != nil || !reflect.DeepEqual(tx.Statement.Vars, tc.vars) {
						t.Fatalf("SQL=%q Vars=%v want=%v error=%v", tx.Statement.SQL.String(), tx.Statement.Vars, tc.vars, tx.Error)
					}
					if _, ok := tx.Statement.Clauses["GROUP BY"].Expression.(clause.GroupBy); !ok {
						t.Fatal("GORM GroupBy representation was replaced")
					}
					if dialect.Name() == "postgres" {
						for n := 1; n <= len(tc.vars); n++ {
							if !strings.Contains(tx.Statement.SQL.String(), fmt.Sprintf("$%d", n)) {
								t.Fatalf("missing bind $%d in %q", n, tx.Statement.SQL.String())
							}
						}
					}
				})
			}
		})
	}
}

func TestGroupExpressionBranchesAndClauseExtensions(t *testing.T) {
	d := expressionTestDO(t, tests.DummyDialector{})
	id := field.NewInt("expression_rows", "id")
	base := d.Group(id.Add(2))
	for _, derived := range []struct {
		dao  Dao
		vars []interface{}
	}{{base.Group(id.Add(3)), []interface{}{2, 3}}, {base.Group(id.Add(4)), []interface{}{2, 4}}, {base, []interface{}{2}}} {
		var dest []expressionTestModel
		tx := derived.dao.underlyingDB().Find(&dest)
		if !reflect.DeepEqual(tx.Statement.Vars, derived.vars) {
			t.Fatalf("branch Vars=%v want=%v", tx.Statement.Vars, derived.vars)
		}
	}
	query := d.Group(id.Add(5)).underlyingDB()
	c := query.Statement.Clauses["GROUP BY"]
	c.BeforeExpression = clause.Expr{SQL: "/*before*/"}
	c.AfterNameExpression = clause.Expr{SQL: "/*after-name*/"}
	c.AfterExpression = clause.Expr{SQL: "/*after*/"}
	query.Statement.Clauses["GROUP BY"] = c
	called := false
	query.Config.ClauseBuilders["GROUP BY"] = func(c clause.Clause, builder clause.Builder) {
		called = true
		if _, ok := c.Expression.(clause.GroupBy); !ok {
			t.Error("dialector builder must see conventional clause.GroupBy")
		}
		c.Build(builder)
	}
	var dest []expressionTestModel
	tx := query.Find(&dest)
	if !called || !reflect.DeepEqual(tx.Statement.Vars, []interface{}{5}) {
		t.Fatalf("dialector builder called=%v vars=%v", called, tx.Statement.Vars)
	}
	for _, fragment := range []string{"/*before*/ GROUP BY /*after-name*/", "/*after*/"} {
		if !strings.Contains(tx.Statement.SQL.String(), fragment) {
			t.Fatalf("missing %q in SQL %q", fragment, tx.Statement.SQL.String())
		}
	}
}

var selectExpressionQuerySink string
var selectExpressionArgsSink []interface{}

func BenchmarkSelectExpressions(b *testing.B) {
	d := expressionTestDO(b, tests.DummyDialector{})
	id := field.NewInt("expression_rows", "id")
	for _, size := range []int{1, 10, 100, 1000} {
		exprs := make([]field.Expr, size)
		for i := range exprs {
			exprs[i] = id.Add(i)
		}
		for _, implementation := range []struct {
			name  string
			build func(*gorm.Statement, ...field.Expr) (string, []interface{})
		}{{"Current", buildExpr4Select}, {"Legacy", legacyBuildExpr4Select}} {
			b.Run(fmt.Sprintf("N=%d/%s", size, implementation.name), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					selectExpressionQuerySink, selectExpressionArgsSink = implementation.build(d.db.Statement, exprs...)
				}
			})
		}
	}
}
