package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"gorm.io/gen"
	fixture "gorm.io/gen/tests/fixture/model"
	"gorm.io/gen/tests/fixture/querygeneric"
)

func TestGeneratedGroupPreservesExpressionArguments(t *testing.T) {
	db, q := newSQLiteDB(t)
	qg := querygeneric.Use(db)
	for _, mode := range []string{"ordinary", "generic"} {
		t.Run(mode, func(t *testing.T) {
			var groups []struct {
				Bucket uint
				Total  int64
			}
			var err error
			if mode == "ordinary" {
				u := q.User
				err = u.WithContext(context.Background()).
					Select(u.ID.Add(10).As("bucket"), u.ID.Count().As("total")).
					Where(u.Age.Gte(20)).Group(u.ID.Add(10)).
					Having(u.ID.Count().Gt(0)).Order(u.ID).Scan(&groups)
			} else {
				u := qg.User
				err = u.WithContext(context.Background()).
					Select(u.ID.Add(10).As("bucket"), u.ID.Count().As("total")).
					Where(u.Age.Gte(20)).Group(u.ID.Add(10)).
					Having(u.ID.Count().Gt(0)).Order(u.ID).Scan(&groups)
			}
			if err != nil {
				t.Fatalf("group parameterized expression: %v", err)
			}
			if len(groups) != 3 {
				t.Fatalf("groups = %#v, want three groups", groups)
			}
			for i, group := range groups {
				if group.Bucket != uint(i+11) || group.Total != 1 {
					t.Fatalf("group[%d] = %#v, want bucket=%d total=1", i, group, i+11)
				}
			}
		})
	}
}

func TestGeneratedFindInBatchRejectsInvalidSize(t *testing.T) {
	db, q := newSQLiteDB(t)
	qg := querygeneric.Use(db)
	for _, test := range []struct {
		name string
		find func(int, func(gen.Dao, int) error) ([]*fixture.User, error)
	}{
		{"ordinary", q.User.WithContext(context.Background()).FindInBatch},
		{"generic", qg.User.WithContext(context.Background()).FindInBatch},
	} {
		for _, size := range []int{0, -1} {
			t.Run(fmt.Sprintf("%s/%d", test.name, size), func(t *testing.T) {
				called := false
				rows, err := test.find(size, func(gen.Dao, int) error {
					called = true
					return nil
				})
				want := fmt.Sprintf("gen: invalid batchSize %d, must be > 0", size)
				if err == nil || err.Error() != want || rows != nil || called {
					t.Fatalf("FindInBatch(%d) rows=%v err=%v callback=%t", size, rows, err, called)
				}
			})
		}
	}
}

func TestGenericBatchResultsAndCallbackError(t *testing.T) {
	db, _ := newSQLiteDB(t)
	q := querygeneric.Use(db)
	u := q.User.WithContext(context.Background()).Order(q.User.ID)
	var batches []int
	rows, err := u.FindInBatch(2, func(_ gen.Dao, batch int) error {
		batches = append(batches, batch)
		return nil
	})
	assertUsers(t, rows, err, "alice", "bob", "carol")
	if !reflect.DeepEqual(batches, []int{1, 2}) || rows[0].ID != 1 || rows[1].ID != 2 || rows[2].ID != 3 {
		t.Fatalf("batched results=%#v batches=%v", rows, batches)
	}

	stopErr := errors.New("stop generic batches")
	batches = nil
	rows, err = u.FindInBatch(1, func(_ gen.Dao, batch int) error {
		batches = append(batches, batch)
		return stopErr
	})
	if !errors.Is(err, stopErr) || len(rows) != 1 || rows[0].ID != 1 || !reflect.DeepEqual(batches, []int{1}) {
		t.Fatalf("callback stop: rows=%#v batches=%v err=%v", rows, batches, err)
	}
	all, err := u.Find()
	assertUsers(t, all, err, "alice", "bob", "carol")
}

func TestGeneratedSharedDAOQueryIsolation(t *testing.T) {
	db, q := newSQLiteDB(t)
	qg := querygeneric.Use(db)
	ctx := context.Background()
	u := q.User.WithContext(ctx)
	ug := qg.User.WithContext(ctx)
	for _, mode := range []string{"ordinary", "generic"} {
		t.Run(mode, func(t *testing.T) {
			const workers = 12
			errs := make(chan error, workers)
			var wg sync.WaitGroup
			for worker := 0; worker < workers; worker++ {
				wg.Add(1)
				go func(id uint) {
					defer wg.Done()
					for attempt := 0; attempt < 8; attempt++ {
						var rows []*fixture.User
						var err error
						if mode == "ordinary" {
							rows, err = u.Where(q.User.ID.Eq(id)).Limit(1).Find()
						} else {
							rows, err = ug.Where(qg.User.ID.Eq(id)).Limit(1).Find()
						}
						if err != nil || len(rows) != 1 || rows[0].ID != id {
							errs <- fmt.Errorf("branch id=%d rows=%#v err=%v", id, rows, err)
							return
						}
					}
				}(uint(worker%3 + 1))
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
			var all []*fixture.User
			var err error
			if mode == "ordinary" {
				all, err = u.Find()
			} else {
				all, err = ug.Find()
			}
			assertUsers(t, all, err, "alice", "bob", "carol")
		})
	}
}

func TestGenericContextCancellation(t *testing.T) {
	db, _ := newSQLiteDB(t)
	q := querygeneric.Use(db)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.User.WithContext(ctx).Find(); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled generic query error=%v, want context.Canceled", err)
	}
}
