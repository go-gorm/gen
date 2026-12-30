package gen

import (
	"reflect"
	"strings"
	"testing"

	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/utils/tests"
)

func orderUsingStatement(db *gorm.DB, columns []field.Expr) string {
	stmt := &gorm.Statement{DB: db.Statement.DB, Table: db.Statement.Table, Schema: db.Statement.Schema}
	for i, c := range columns {
		if i != 0 {
			stmt.WriteByte(',')
		}
		c.Build(stmt)
	}
	return db.Explain(stmt.SQL.String(), stmt.Vars...)
}

type customOrder struct{ field.Expr }

func (customOrder) Build(b clause.Builder) { b.WriteString("custom_order") }

func TestOrderColumnEquivalence(t *testing.T) {
	id := field.NewUint("records", "id")
	name := field.NewString("records", "name")
	cases := []struct {
		name   string
		fields []field.Expr
		plain  bool
	}{
		{"asc", []field.Expr{id.Asc()}, true},
		{"desc", []field.Expr{name.Desc()}, true},
		{"several", []field.Expr{id.Desc(), name.Asc(), id.Desc(), name.Asc(), id.Asc()}, true},
		{"unqualified", []field.Expr{field.NewString("", "name").Desc()}, true},
		{"escaped", []field.Expr{field.NewString("a.b", "a\"b").Desc(), field.NewString("t", "a\x60b").Asc()}, true},
		{"alias", []field.Expr{id.As("renamed").Desc()}, true},
		{"long", []field.Expr{field.NewString("records", strings.Repeat("a", 480)).Desc()}, true},
		{"unordered", []field.Expr{id}, false},
		{"mixed", []field.Expr{id.Asc(), name}, false},
		{"computed", []field.Expr{id.Add(7).Desc()}, false},
		{"nested", []field.Expr{id.Asc().Desc()}, false},
		{"custom", []field.Expr{customOrder{id.Asc()}}, false},
		{"dynamic", []field.Expr{field.NewUint(clause.CurrentTable, "id").Asc()}, false},
		{"primary", []field.Expr{field.NewUint("", clause.PrimaryKey).Asc()}, false},
		{"parameters", []field.Expr{name.Desc(), field.NewUnsafeFieldRaw("coalesce(?, ?)", 3, 5).Asc()}, false},
	}
	for _, dialect := range []gorm.Dialector{postgresDialector{}, tests.DummyDialector{}} {
		db, err := gorm.Open(dialect, &gorm.Config{DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		var d DO
		d.UseDB(db)
		d.UseModel(deleteReturningModel{})
		for _, tc := range cases {
			t.Run(dialect.Name()+"/"+tc.name, func(t *testing.T) {
				if _, ok := field.OrderColumns(d.db.Statement, tc.fields); ok != tc.plain {
					t.Fatalf("plain=%t", ok)
				}
				want := orderUsingStatement(d.db, tc.fields)
				if got := d.toOrderValue(tc.fields...); got != want {
					t.Fatalf("order %q vs %q", got, want)
				}
				a := d.db.Order(want).Limit(8).Find(&[]deleteReturningModel{})
				b := d.Order(tc.fields...).underlyingDB().Limit(8).Find(&[]deleteReturningModel{})
				if a.Error != nil || b.Error != nil || a.Statement.SQL.String() != b.Statement.SQL.String() || !reflect.DeepEqual(a.Statement.Vars, b.Statement.Vars) {
					t.Fatalf("queries differ: %q (%v), %q (%v)", a.Statement.SQL.String(), a.Error, b.Statement.SQL.String(), b.Error)
				}
			})
		}
	}
}

func BenchmarkOrderColumns(b *testing.B) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		b.Fatal(err)
	}
	var d DO
	d.UseDB(db)
	d.UseModel(deleteReturningModel{})
	id := field.NewUint("records", "id")
	ts := field.NewTime("records", "created_at")
	for _, tc := range []struct {
		name string
		cols []field.Expr
	}{
		{"single", []field.Expr{id.Asc()}},
		{"cursor", []field.Expr{ts.Desc(), id.Desc()}},
		{"mixed", []field.Expr{id.Desc(), ts}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			want := orderUsingStatement(d.db, tc.cols)
			b.Run("statement", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if orderUsingStatement(d.db, tc.cols) != want {
						b.Fatal("order changed")
					}
				}
			})
			b.Run("optimized", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if d.toOrderValue(tc.cols...) != want {
						b.Fatal("order changed")
					}
				}
			})
		})
	}
}
