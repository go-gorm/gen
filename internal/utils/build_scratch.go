package utils

import (
	"database/sql"
	"reflect"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type buildScratchKey struct{}

// BuildScratch holds the private buffer owned by one SQL construction.
// Its fields are private so callers must acquire and release it through helpers.
type BuildScratch struct {
	owner *gorm.Statement
	vars  []interface{}
	busy  atomic.Bool
}

// UseBuildScratch enables a reusable, zero-filled argument prefix for a private
// statement built sequentially. The real accumulated arguments stay in stmt.Vars.
func UseBuildScratch(stmt *gorm.Statement) {
	if stmt.DB == nil || stmt.Config == nil || !appendOnlyDialector(stmt.Dialector) {
		return
	}
	stmt.Settings.Store(buildScratchKey{}, &BuildScratch{owner: stmt})
}

// A dialector also receives the temporary statement and can mutate its prefix.
// Only exact upstream implementations with append-only BindVarTo are known to
// be safe. Wrappers/custom types retain isolated buffers, even if Name matches.
func appendOnlyDialector(dialector gorm.Dialector) bool {
	typ := reflect.TypeOf(dialector)
	if typ == nil {
		return false
	}
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.PkgPath() == "gorm.io/gorm/utils/tests" && typ.Name() == "DummyDialector" {
		return true
	}
	if typ.Name() != "Dialector" {
		return false
	}
	switch typ.PkgPath() {
	case "gorm.io/driver/mysql", "gorm.io/driver/postgres", "gorm.io/driver/sqlite",
		"gorm.io/driver/sqlserver", "gorm.io/driver/clickhouse":
		return true
	default:
		return false
	}
}

// ExpressionVars preserves independent buffers for public BuildWithArgs calls.
// A copied/cloned statement cannot inherit permission to borrow the original
// statement's buffer: the marker must identify this exact statement.
func ExpressionVars(stmt *gorm.Statement, expression clause.Expression) ([]interface{}, *BuildScratch) {
	if value, ok := stmt.Settings.Load(buildScratchKey{}); ok {
		if scratch, ok := value.(*BuildScratch); ok && scratch.owner == stmt && appendOnlyExpression(expression) && scratch.busy.CompareAndSwap(false, true) {
			if scratch.vars == nil || cap(scratch.vars) < len(stmt.Vars) {
				scratch.vars = make([]interface{}, len(stmt.Vars))
			} else {
				scratch.vars = scratch.vars[:len(stmt.Vars)]
			}
			return scratch.vars, scratch
		}
	}
	// Reentrant/concurrent builds fall back to the original isolated path.
	return make([]interface{}, len(stmt.Vars)), nil
}

// Only this small, known tree can borrow scratch. Arbitrary builders, subqueries
// and GormValue hooks may mutate the prefix, so they retain isolated buffers.
func appendOnlyExpression(expression clause.Expression) bool {
	expr, ok := expression.(clause.Expr)
	if !ok {
		return false
	}
	for _, value := range expr.Vars {
		switch value := value.(type) {
		case nil, bool, string, []byte, int, int8, int16, int32, int64,
			uint, uint8, uint16, uint32, uint64, uintptr, float32, float64,
			time.Time, sql.NamedArg, clause.Column, clause.Table:
		case clause.Expr:
			if !appendOnlyExpression(value) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// ReleaseExpressionVars clears only newly appended arguments. Previous prefix
// slots are already nil, so total clearing is linear in the argument count.
func ReleaseExpressionVars(scratch *BuildScratch, stmt *gorm.Statement) {
	clear(stmt.Vars[len(scratch.vars):])
	scratch.vars = stmt.Vars[:0]
	scratch.busy.Store(false)
}
