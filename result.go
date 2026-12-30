package gen

import (
	"reflect"

	"gorm.io/gorm"
)

// resultModel occupies the same two words as the reflect.Type it replaces.
// Generated models carry only their type, never a destination or DB handle.
type resultModel interface {
	modelType() reflect.Type
	newResult() interface{}
	find(*gorm.DB) (interface{}, error)
}

type typedModel[T any] struct{}

func (typedModel[T]) modelType() reflect.Type { return reflect.TypeFor[T]() }
func (typedModel[T]) newResult() interface{}  { return new(T) }
func (typedModel[T]) find(db *gorm.DB) (interface{}, error) {
	var rows []*T
	err := db.Find(&rows).Error
	return rows, err
}

// UseModel lets generated DAOs provide their concrete model type. DO.UseModel
// remains available for code which only knows the model at runtime.
func UseModel[T any](d *DO, model *T) {
	d.useModel(model, typedModel[T]{})
}

type dynamicModel struct{ typ reflect.Type }

func (m dynamicModel) modelType() reflect.Type { return m.typ }
func (m dynamicModel) newResult() interface{}  { return reflect.New(m.typ).Interface() }
func (m dynamicModel) find(db *gorm.DB) (interface{}, error) {
	rows := reflect.New(reflect.SliceOf(reflect.PointerTo(m.typ)))
	err := db.Find(rows.Interface()).Error
	return rows.Elem().Interface(), err
}
