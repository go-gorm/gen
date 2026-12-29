package generate

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"gorm.io/gen/field"
	"gorm.io/gen/internal/model"
	"gorm.io/gen/internal/parser"
)

// FieldParser lets a model override the generated field type for schema fields.
type FieldParser interface {
	// GetFieldGenType returns the field type name to emit, or an empty string to use automatic mapping.
	GetFieldGenType(f *schema.Field) string
}

type dummyFieldParser struct{}

func (dummyFieldParser) GetFieldGenType(*schema.Field) string { return "" }

// QueryStructMeta struct info in generated code
type QueryStructMeta struct {
	db *gorm.DB

	Generated             bool             // whether to generate db model
	FileName              string           // generated file name
	S                     string           // the first letter(lower case)of simple Name (receiver)
	QueryStructName       string           // internal query struct name
	ModelStructName       string           // origin/model struct name
	TableName             string           // table name in db server
	MultilineTableComment bool             // indicator that table comment consists of multiple rows
	TableComment          string           // table comment in db server
	StructInfo            parser.Param     // model type and package metadata
	Fields                []*model.Field   // normalized model and relationship fields
	Source                model.SourceCode // generated model source, when model generation is enabled
	// ImportPkgPaths contains additional quoted imports required by generated code.
	ImportPkgPaths  []string
	ModelMethods    []*parser.Method // user custom method bind to db base struct
	CustomTemplates []string         // custom template text

	interfaceMode bool

	UseGenericMode bool // use generic mode
}

// parseStruct get all elements of struct with gorm's Parse, ignore unexported elements
func (b *QueryStructMeta) parseStruct(st interface{}) error {
	stmt := gorm.Statement{DB: b.db}

	err := stmt.Parse(st)
	if err != nil {
		return err
	}
	b.TableName = stmt.Table
	b.FileName = strings.ToLower(stmt.Table)

	var fp FieldParser = dummyFieldParser{}
	if fps, ok := st.(FieldParser); ok && fps != nil {
		fp = fps
	}
	for _, f := range stmt.Schema.Fields {
		fieldType := b.getFieldRealType(f.FieldType)
		customGenType := fp.GetFieldGenType(f)
		if customGenType == "" && f.Serializer != nil && fieldType != "serializer" {
			customGenType = fmt.Sprintf("SerializerField[%s]", f.FieldType.String())
		}
		gf := &model.Field{
			Name:          f.Name,
			Type:          fieldType,
			ColumnName:    f.DBName,
			CustomGenType: customGenType,
			ColumnComment: f.Comment,
			Tag:           f.TagSettings,
		}
		if len(f.EmbeddedBindNames) > 1 {
			gf.Name = strings.Join(f.EmbeddedBindNames, "")
		}
		if gf.ColumnComment == "" {
			gf.ColumnComment = f.TagSettings["COMMENT"]
		}

		gf.MultilineComment = strings.Contains(gf.ColumnComment, "\n")

		if gf.MultilineComment {
			gf.ColumnComment = strings.Replace(gf.ColumnComment, "*/", "* /", -1)
		}

		b.appendOrUpdateField(gf)
	}
	for _, r := range ParseStructRelationShip(&stmt.Schema.Relationships) {
		r := r
		b.appendOrUpdateField(&model.Field{Relation: &r})
	}
	return nil
}

// getFieldRealType  get basic type of field
func (b *QueryStructMeta) getFieldRealType(f reflect.Type) string {
	serializerInterface := reflect.TypeOf((*schema.SerializerInterface)(nil)).Elem()
	if f.Implements(serializerInterface) || reflect.New(f).Type().Implements(serializerInterface) {
		return "serializer"
	}
	scanValuer := reflect.TypeOf((*field.ScanValuer)(nil)).Elem()
	if f.Implements(scanValuer) || reflect.New(f).Type().Implements(scanValuer) {
		return "field"
	}

	if f.Kind() == reflect.Ptr {
		f = f.Elem()
	}
	if f.String() == "time.Time" {
		return "time.Time"
	}
	if f.String() == "[]uint8" || f.String() == "json.RawMessage" {
		return "bytes"
	}
	return f.Kind().String()
}

// ReviseFieldName revise field name
func (b *QueryStructMeta) ReviseFieldName() {
	b.ReviseFieldNameFor(model.GormKeywords)
}

// ReviseFieldNameFor revise field name for keywords
func (b *QueryStructMeta) ReviseFieldNameFor(keywords model.KeyWord) {
	for _, m := range b.Fields {
		m.EscapeKeywordFor(keywords)
	}
}

// check field if in BaseStruct update else append
func (b *QueryStructMeta) appendOrUpdateField(f *model.Field) {
	if f.IsRelation() {
		b.appendField(f)
	}
	if f.ColumnName == "" {
		return
	}
	for i, m := range b.Fields {
		if m.Name == f.Name {
			b.Fields[i] = f
			return
		}
	}
	b.appendField(f)
}

func (b *QueryStructMeta) appendField(f *model.Field) { b.Fields = append(b.Fields, f) }

// HasUniqueIndex reports whether any field carries a GORM uniqueIndex tag.
func (b *QueryStructMeta) HasUniqueIndex() bool {
	for _, f := range b.Fields {
		if f == nil {
			continue
		}
		if len(f.GORMTag[field.TagKeyGormUniqueIndex]) > 0 {
			return true
		}
		// parseStruct stores GORM's uppercased tag settings in Tag.
		if b.Source == model.Struct && f.Tag["UNIQUEINDEX"] != "" {
			return true
		}
	}
	return false
}

// HasField check if BaseStruct has fields
func (b *QueryStructMeta) HasField() bool { return len(b.Fields) > 0 }

// check if struct is exportable and if struct in main package and if field's type is regular
func (b *QueryStructMeta) check() (err error) {
	if b.StructInfo.InMainPkg() {
		return fmt.Errorf("can't generated data object for struct in main package, ignore:%s", b.ModelStructName)
	}
	if !isCapitalize(b.ModelStructName) {
		return fmt.Errorf("can't generated data object for non-exportable struct, ignore:%s", b.QueryStructName)
	}
	return nil
}

// Relations related field
func (b *QueryStructMeta) Relations() (result []field.Relation) {
	for _, f := range b.Fields {
		if f.IsRelation() {
			result = append(result, *f.Relation)
		}
	}
	return result
}

// StructComment struct comment
func (b *QueryStructMeta) StructComment() string {
	if b.TableComment != "" {
		return strings.Replace(b.TableComment, "*/", "* /", -1)
	}
	if b.TableName != "" {
		return fmt.Sprintf(`mapped from table <%s>`, b.TableName)
	}
	return `mapped from object`
}

// QueryStructComment query struct comment
func (b *QueryStructMeta) QueryStructComment() string {

	if b.TableComment != "" {

		if b.MultilineTableComment {
			c := strings.Replace(b.TableComment, "*/", "* /", -1)

			return fmt.Sprintf("/*\n%s %s\n*/", b.QueryStructName, c)
		}

		return fmt.Sprintf(`// %s %s`, b.QueryStructName, b.TableComment)
	}

	return ``
}

// ReviseDIYMethod check diy method duplication name
func (b *QueryStructMeta) ReviseDIYMethod() error {
	var duplicateMethodName []string
	var tableName *parser.Method
	methods := make([]*parser.Method, 0, len(b.ModelMethods))
	methodMap := make(map[string]bool, len(b.ModelMethods))
	for _, method := range b.ModelMethods {
		if methodMap[method.MethodName] {
			duplicateMethodName = append(duplicateMethodName, method.MethodName)
			continue
		}
		if method.MethodName == "TableName" {
			tableName = method
		}
		method.Receiver.Package = ""
		method.Receiver.Type = b.ModelStructName
		b.pasreTableName(method)
		methods = append(methods, method)
		methodMap[method.MethodName] = true
	}
	if tableName == nil {
		methods = append(methods, parser.DefaultMethodTableName(b.ModelStructName))
	}
	b.ModelMethods = methods

	if len(duplicateMethodName) > 0 {
		return fmt.Errorf("can't generate struct with duplicated method, please check method name: %s", strings.Join(duplicateMethodName, ","))
	}
	return nil
}
func (b *QueryStructMeta) pasreTableName(method *parser.Method) {
	if method == nil || method.Body == "" || !strings.Contains(method.Body, "@@table") {
		return
	}
	// e.g. return "@@table" => return TableNameUser
	method.Body = strings.ReplaceAll(method.Body, "\"@@table\"", "TableName"+b.ModelStructName)
	// e.g. return "t_@@table" => return "t_user"
	method.Body = strings.ReplaceAll(method.Body, "@@table", b.TableName)

}
func (b *QueryStructMeta) addMethodFromAddMethodOpt(methods ...interface{}) *QueryStructMeta {
	for _, method := range methods {
		modelMethods, err := parser.GetModelMethod(method)
		if err != nil {
			panic("add diy method err:" + err.Error())
		}
		b.ModelMethods = append(b.ModelMethods, modelMethods.Methods...)
	}

	err := b.ReviseDIYMethod()
	if err != nil {
		b.db.Logger.Warn(context.Background(), err.Error())
	}
	return b
}

func (b *QueryStructMeta) addCustomTemplateFromOpt(templates ...string) *QueryStructMeta {
	b.CustomTemplates = append(b.CustomTemplates, templates...)
	return b
}

// IfaceMode object mode
func (b QueryStructMeta) IfaceMode(on bool) *QueryStructMeta {
	b.interfaceMode = on
	return &b
}

// GenericMode object mode
func (b QueryStructMeta) GenericMode(on bool) *QueryStructMeta {
	b.UseGenericMode = on
	return &b
}

// ReturnObject return object in generated code
func (b *QueryStructMeta) ReturnObject() string {
	if b.interfaceMode {
		return fmt.Sprint("I", b.ModelStructName, "Do")
	}
	return fmt.Sprint("*", b.QueryStructName, "Do")
}

func isStructType(data reflect.Value) bool {
	return data.Kind() == reflect.Struct ||
		(data.Kind() == reflect.Ptr && data.Elem().Kind() == reflect.Struct)
}

func pullRelationShip(cache map[string][]field.Relation, relationships []*schema.Relationship) []field.Relation {
	if len(relationships) == 0 {
		return nil
	}
	result := make([]field.Relation, len(relationships))

	for _, relationship := range relationships {
		varType := strings.TrimLeft(relationship.Field.FieldType.String(), "[]*")
		_, ok := cache[varType]
		if !ok {
			cache[varType] = []field.Relation{}
			childRelations := pullRelationShip(cache, append(append(append(append(
				make([]*schema.Relationship, 0, 4),
				relationship.FieldSchema.Relationships.BelongsTo...),
				relationship.FieldSchema.Relationships.HasOne...),
				relationship.FieldSchema.Relationships.HasMany...),
				relationship.FieldSchema.Relationships.Many2Many...),
			)
			cache[varType] = childRelations
		}
	}

	for i, relationship := range relationships {
		varType := strings.TrimLeft(relationship.Field.FieldType.String(), "[]*")
		cached := cache[varType]
		result[i] = *field.NewRelationWithType(field.RelationshipType(relationship.Type), relationship.Name, varType, cached...)
	}
	return result
}
