package gen

import (
	"context"
	"testing"

	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Use the same value receivers, interface results and DO copy as generated methods.
type benchQuery interface {
	WithContext(context.Context) benchQuery
	Where(...Condition) benchQuery
	Select(...field.Expr) benchQuery
	Order(...field.Expr) benchQuery
	Limit(int) benchQuery
}

type benchQueryDo struct{ DO }

func (b *benchQueryDo) withDO(q Dao) *benchQueryDo {
	b.DO = *q.(*DO)
	return b
}

func (b benchQueryDo) WithContext(ctx context.Context) benchQuery {
	return b.withDO(b.DO.WithContext(ctx))
}

func (b benchQueryDo) Where(filters ...Condition) benchQuery {
	return b.withDO(b.DO.Where(filters...))
}

func (b benchQueryDo) Select(columns ...field.Expr) benchQuery {
	return b.withDO(b.DO.Select(columns...))
}

func (b benchQueryDo) Order(columns ...field.Expr) benchQuery {
	return b.withDO(b.DO.Order(columns...))
}

func (b benchQueryDo) Limit(n int) benchQuery { return b.withDO(b.DO.Limit(n)) }

func TestQueryChainNoOpAndError(t *testing.T) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var root DO
	root.UseDB(db)
	root.UseModel(deleteReturningModel{})
	if root.Where() != &root || root.Where(nil) != &root || root.Order() != &root {
		t.Fatal("empty chain should return the same receiver")
	}
	bad := root.Where(Cond(clause.Expr{SQL: "?"})...)
	if bad == &root || bad.underlyingDB().Error == nil || root.db.Error != nil {
		t.Fatal("invalid condition did not produce a local error")
	}
	id := field.NewInt64(root.TableName(), "id")
	for _, key := range []int64{12, 31, 104} {
		q := root.Where(nil, id.Eq(key)).Select(id).Order(id.Asc())
		got := q.underlyingDB().Find(&[]deleteReturningModel{})
		if got.Error != nil || len(got.Statement.Vars) != 1 || got.Statement.Vars[0] != key {
			t.Fatalf("unexpected query variables %v, error %v", got.Statement.Vars, got.Error)
		}
	}
	if len(root.db.Statement.Clauses) != 0 || len(root.db.Statement.Selects) != 0 {
		t.Fatal("derived query changed the root")
	}
}

func BenchmarkGeneratedOrderChain(b *testing.B) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		b.Fatal(err)
	}
	var q benchQueryDo
	q.UseDB(db)
	q.UseModel(deleteReturningModel{})
	id, other := field.NewUint(q.TableName(), "id"), field.NewString(q.TableName(), "label")
	base := context.Background()
	b.Run("where", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			v := q.WithContext(base).Where(id.Eq(uint(i))).(*benchQueryDo)
			if _, ok := v.db.Statement.Clauses["WHERE"]; !ok {
				b.Fatal("missing filter")
			}
		}
	})
	b.Run("select", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			v := q.WithContext(base).Select(id, other).Where(id.Eq(uint(i))).(*benchQueryDo)
			if len(v.db.Statement.Selects) != 2 {
				b.Fatal("missing projection")
			}
		}
	})
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			v := q.WithContext(base).Select(id, other).Where(id.Gt(uint(i))).Order(id.Asc()).Limit(12).(*benchQueryDo)
			if len(v.db.Statement.Clauses) != 3 {
				b.Fatal("missing clauses")
			}
		}
	})
}
