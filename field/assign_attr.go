package field

import (
	"reflect"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/utils/tests"
)

var testDB, _ = gorm.Open(tests.DummyDialector{}, nil)

// IValues exposes the assignment value represented by a field expression.
type IValues interface {
	// Values returns a model, map, or filtered map suitable for a GORM assignment.
	Values() interface{}
}

type attrs struct {
	expr
	value        interface{}
	db           *gorm.DB
	selectFields []IColumnName
	omitFields   []IColumnName
}

func (att *attrs) AssignExpr() expression {
	return att
}

func (att *attrs) BeCond() interface{} {
	return att.db.Statement.BuildCondition(att.Values())
}

func (att *attrs) Values() interface{} {
	if att == nil || att.value == nil {
		return nil
	}
	if len(att.selectFields) == 0 && len(att.omitFields) == 0 {
		return att.value
	}
	values := make(map[string]interface{})
	if value, ok := att.value.(map[string]interface{}); ok {
		values = value
	} else if value, ok := att.value.(*map[string]interface{}); ok {
		values = *value
	} else {
		reflectValue := reflect.Indirect(reflect.ValueOf(att.value))
		for reflectValue.Kind() == reflect.Ptr || reflectValue.Kind() == reflect.Interface {
			reflectValue = reflect.Indirect(reflectValue)
		}
		switch reflectValue.Kind() {
		case reflect.Struct:
			if err := att.db.Statement.Parse(att.value); err == nil {
				ignoreZero := len(att.selectFields) == 0
				for _, f := range att.db.Statement.Schema.Fields {
					if f.Readable {
						if v, isZero := f.ValueOf(att.db.Statement.Context, reflectValue); !isZero || !ignoreZero {
							values[f.DBName] = v
						}
					}
				}
			}
		}
	}
	if len(att.selectFields) > 0 {
		fm, all := toFieldMap(att.selectFields)
		if all {
			return values
		}
		tvs := make(map[string]interface{}, len(fm))
		for fn, vl := range values {
			if fm[fn] {
				tvs[fn] = vl
			}
		}
		return tvs
	}
	fm, all := toFieldMap(att.omitFields)
	if all {
		return map[string]interface{}{}
	}
	// The map may belong to the caller (Attrs(map) or Attrs(&map)), so omit from
	// a copy instead of deleting from it.
	cp := make(map[string]interface{}, len(values))
	for fn, vl := range values {
		cp[fn] = vl
	}
	for fn := range fm {
		delete(cp, fn)
	}
	return cp
}

func toFieldMap(fields []IColumnName) (fieldsMap map[string]bool, all bool) {
	fieldsMap = make(map[string]bool, len(fields))
	for _, f := range fields {
		if strings.HasSuffix(string(f.ColumnName()), "*") {
			all = true
			return
		}
		fieldsMap[string(f.ColumnName())] = true
	}
	return
}

func (att *attrs) Select(fields ...IColumnName) *attrs {
	if att == nil || att.db == nil {
		return att
	}
	att.selectFields = fields
	return att
}

func (att *attrs) Omit(fields ...IColumnName) *attrs {
	if att == nil || att.db == nil {
		return att
	}
	att.omitFields = fields
	return att
}

// Attrs wraps a model or map as an assignment expression.
// Call Select or Omit on the result to restrict which fields are included.
func Attrs(attr interface{}) *attrs {
	res := &attrs{db: testDB.Debug()}
	if attr != nil {
		res.value = attr
	}
	return res
}
