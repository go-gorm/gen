package gen

import (
	"errors"
	"reflect"
	"testing"

	"gorm.io/gorm"
)

type resultRow struct {
	ID int
}

func TestQueryResultStorage(t *testing.T) {
	for _, tc := range []struct {
		name string
		bind func(*DO)
	}{
		{"dynamic", func(d *DO) { d.UseModel(&resultRow{}) }},
		{"generated", func(d *DO) { UseModel(d, &resultRow{}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			var d DO
			d.UseDB(db)
			tc.bind(&d)
			one, err := d.Take()
			if err != nil {
				t.Fatal(err)
			}
			other, err := d.First()
			if err != nil || one == other {
				t.Fatalf("destinations must be independent: %v", err)
			}
			if _, ok := one.(*resultRow); !ok {
				t.Fatalf("got %T", one)
			}
			rows, err := d.Find()
			if err != nil || !reflect.DeepEqual(rows, []*resultRow(nil)) {
				t.Fatalf("dry run: %#v, %v", rows, err)
			}
			known := new(resultRow)
			got, err := d.Returning(known).Last()
			if err != nil || got != known {
				t.Fatalf("returning: %v, %v", got, err)
			}

			wantErr := errors.New("read rejected")
			if err := db.Callback().Query().Before("gorm:query").Register("test:reject", func(tx *gorm.DB) {
				if xs, ok := tx.Statement.Dest.(*[]*resultRow); ok {
					*xs = append(*xs, &resultRow{ID: 4})
				}
				tx.AddError(wantErr)
			}); err != nil {
				t.Fatal(err)
			}
			if row, err := d.Take(); row != nil || !errors.Is(err, wantErr) {
				t.Fatalf("Take: %#v %v", row, err)
			}
			if rows, err := d.Find(); !reflect.DeepEqual(rows, []*resultRow{{ID: 4}}) || !errors.Is(err, wantErr) {
				t.Fatalf("Find: %#v %v", rows, err)
			}
		})
	}
}

func TestUseModelRebind(t *testing.T) {
	db, err := gorm.Open(postgresDialector{}, &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var d DO
	d.UseDB(db)
	UseModel(&d, &resultRow{})
	cloned := d
	d.UseModel(deleteReturningModel{})
	if got := d.newResultPointer(); reflect.TypeOf(got) != reflect.TypeOf(&deleteReturningModel{}) {
		t.Fatalf("got %T", got)
	}
	if got := cloned.newResultPointer(); reflect.TypeOf(got) != reflect.TypeOf(&resultRow{}) {
		t.Fatalf("got %T", got)
	}
}

func BenchmarkNewResult(b *testing.B) {
	for _, tc := range []struct {
		name  string
		model resultModel
	}{
		{"dynamic", dynamicModel{reflect.TypeFor[resultRow]()}},
		{"generated", typedModel[resultRow]{}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			d := DO{model: tc.model}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if d.newResultPointer() == nil {
					b.Fatal("nil result")
				}
			}
		})
	}
}
