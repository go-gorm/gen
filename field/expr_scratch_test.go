package field

import (
	"reflect"
	"sync"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/utils/tests"

	"gorm.io/gen/internal/utils"
)

type scratchPrefixExpression struct {
	t     *testing.T
	value int
	build func()
}

type scratchMutatingExpression struct{}

func (scratchMutatingExpression) Build(builder clause.Builder) {
	stmt := builder.(*gorm.Statement)
	stmt.Vars[0] = "mutation"
	builder.AddVar(builder, 9)
}

func TestBuildWithArgsCustomNestedPrefixMutationRemainsIsolated(t *testing.T) {
	db, err := gorm.Open(tests.DummyDialector{}, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	owner := &gorm.Statement{DB: db, Vars: []interface{}{"real argument"}}
	utils.UseBuildScratch(owner)
	custom := expr{e: clause.Expr{SQL: "?", Vars: []interface{}{scratchMutatingExpression{}}}}
	_, args := custom.BuildWithArgs(owner)
	if !reflect.DeepEqual(args, []interface{}{9}) || owner.Vars[0] != "real argument" {
		t.Fatalf("custom expression changed shared state: args=%v owner=%v", args, owner.Vars)
	}
	known := NewInt("", "id").Add(1)
	_, args = known.BuildWithArgs(owner)
	if !reflect.DeepEqual(args, []interface{}{1}) {
		t.Fatalf("subsequent expression args=%v", args)
	}
}

func (e scratchPrefixExpression) Build(builder clause.Builder) {
	stmt := builder.(*gorm.Statement)
	for _, value := range stmt.Vars {
		if value != nil {
			e.t.Errorf("BuildWithArgs prefix must remain nil, got %v", stmt.Vars)
			break
		}
	}
	if e.build != nil {
		e.build()
	}
	builder.AddVar(builder, e.value)
}

func TestBuildWithArgsScratchPreservesPrefixAndReturnedArguments(t *testing.T) {
	db, err := gorm.Open(tests.DummyDialector{}, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	owner := &gorm.Statement{DB: db, Vars: []interface{}{"existing", 42}}
	utils.UseBuildScratch(owner)
	first := NewInt("", "id").Add(3)
	_, firstArgs := first.BuildWithArgs(owner)
	owner.Vars = append(owner.Vars, firstArgs...)
	second := NewInt("", "id").Add(4)
	_, secondArgs := second.BuildWithArgs(owner)
	if !reflect.DeepEqual(firstArgs, []interface{}{3}) || !reflect.DeepEqual(secondArgs, []interface{}{4}) {
		t.Fatalf("returned argument slices were reused: first=%v second=%v", firstArgs, secondArgs)
	}
	if !reflect.DeepEqual(owner.Vars, []interface{}{"existing", 42, 3}) {
		t.Fatalf("owner arguments changed: %v", owner.Vars)
	}
	_, emptyArgs := (expr{e: clause.Expr{SQL: "NOW()"}}).BuildWithArgs(owner)
	if emptyArgs == nil || len(emptyArgs) != 0 {
		t.Fatalf("preserve nonnil empty arguments, got %#v", emptyArgs)
	}
}

func TestBuildWithArgsScratchRecursionAndConcurrentCalls(t *testing.T) {
	db, err := gorm.Open(tests.DummyDialector{}, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	owner := &gorm.Statement{DB: db, Vars: []interface{}{"existing"}}
	utils.UseBuildScratch(owner)
	inner := expr{e: scratchPrefixExpression{t: t, value: 7}}
	outer := expr{e: scratchPrefixExpression{t: t, value: 8, build: func() {
		_, args := inner.BuildWithArgs(owner)
		if !reflect.DeepEqual(args, []interface{}{7}) {
			t.Errorf("recursive args=%v", args)
		}
	}}}
	_, args := outer.BuildWithArgs(owner)
	if !reflect.DeepEqual(args, []interface{}{8}) {
		t.Fatalf("outer args=%v", args)
	}
	var wg sync.WaitGroup
	safe := NewInt("", "id").Add(8)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 20; n++ {
				_, args := safe.BuildWithArgs(owner)
				if !reflect.DeepEqual(args, []interface{}{8}) {
					t.Errorf("concurrent args=%v", args)
				}
			}
		}()
	}
	wg.Wait()
}

func TestBuildWithArgsPublicCallsRemainIndependent(t *testing.T) {
	db, err := gorm.Open(tests.DummyDialector{}, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	stmt := &gorm.Statement{DB: db, Vars: make([]interface{}, 1, 20)}
	stmt.Vars[0] = "untouched"
	first := NewInt("", "id").Add(1)
	_, args := first.BuildWithArgs(stmt)
	second := NewInt("", "id").Add(2)
	_, otherArgs := second.BuildWithArgs(stmt)
	if !reflect.DeepEqual(args, []interface{}{1}) || !reflect.DeepEqual(otherArgs, []interface{}{2}) || stmt.Vars[0] != "untouched" {
		t.Fatalf("public buffers are not independent: args=%v other=%v stmt=%v", args, otherArgs, stmt.Vars)
	}
}
