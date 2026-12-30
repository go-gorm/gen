package gen

import (
	"reflect"
	"strings"
	"testing"

	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TestSelectColumnEquivalence(t *testing.T) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var d DO
	d.UseDB(db)
	d.UseModel(deleteReturningModel{})
	id := field.NewUint("records", "id")
	name := field.NewString("records", "name")
	tests := []struct {
		name   string
		cols   []field.Expr
		simple bool
	}{
		{"one", []field.Expr{id}, true},
		{"alias", []field.Expr{id, name.As("nickname")}, true},
		{"unqualified", []field.Expr{field.NewString("", "name"), id, id}, true},
		{"escaped", []field.Expr{field.NewString("ta.ble", "a\"b"), name}, true},
		{"long", []field.Expr{id, name.As(strings.Repeat("a", 300))}, true},
		{"computed", []field.Expr{id, id.Add(7)}, false},
		{"star", []field.Expr{field.NewAsterisk("records"), id}, false},
		{"unquoted", []field.Expr{field.AssociationFields}, false},
		{"named", []field.Expr{field.NewString("records", "@label"), id}, false},
		{"placeholder", []field.Expr{field.NewString("records", "?"), id}, false},
		{"dynamic", []field.Expr{field.NewUint(clause.CurrentTable, "id")}, false},
		{"primary", []field.Expr{field.NewUint("records", clause.PrimaryKey)}, false},
		{"raw", []field.Expr{field.NewUnsafeFieldRaw("coalesce(?, ?)", 1, 3)}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := field.SelectColumns(d.db.Statement, tc.cols); ok != tc.simple {
				t.Fatalf("simple=%v", ok)
			}
			original, args := buildExpr4Select(d.db.Statement, tc.cols...)
			want := d.db.Select(original, args...)
			got := d.Select(tc.cols...).underlyingDB()
			if !reflect.DeepEqual(got.Statement.Selects, want.Statement.Selects) {
				t.Fatalf("selects %q vs %q", got.Statement.Selects, want.Statement.Selects)
			}
			got = got.Find(&[]*deleteReturningModel{})
			want = want.Find(&[]*deleteReturningModel{})
			if got.Statement.SQL.String() != want.Statement.SQL.String() || !reflect.DeepEqual(got.Statement.Vars, want.Statement.Vars) ||
				!reflect.DeepEqual(got.Error, want.Error) {
				t.Fatalf("got %s %v %v, want %s %v %v", got.Statement.SQL.String(), got.Statement.Vars, got.Error, want.Statement.SQL.String(), want.Statement.Vars, want.Error)
			}
		})
	}
}

func BenchmarkSelectColumns(b *testing.B) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		b.Fatal(err)
	}
	var d DO
	d.UseDB(db)
	d.UseModel(deleteReturningModel{})
	fields := []field.Expr{field.NewUint("items", "id"), field.NewInt16("items", "state"), field.NewTime("items", "starts_at")}
	b.Run("original", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			query, args := buildExpr4Select(d.db.Statement, fields...)
			got := d.getInstance(d.db.Select(query, args...))
			if len(got.db.Statement.Selects) != 3 {
				b.Fatal("lost column")
			}
		}
	})
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			got := d.Select(fields...)
			if len(got.underlyingDB().Statement.Selects) != 3 {
				b.Fatal("lost column")
			}
		}
	})
}
