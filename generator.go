package gen

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"text/template"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/imports"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"gorm.io/gen/helper"
	"gorm.io/gen/internal/generate"
	"gorm.io/gen/internal/model"
	"gorm.io/gen/internal/parser"
	tmpl "gorm.io/gen/internal/template"
	"gorm.io/gen/internal/utils/pools"
)

// T generic type
type T interface{}

// M map[string]interface{}
type M map[string]interface{}

// SQLResult sql.result
type SQLResult sql.Result

// SQLRow sql.Row
type SQLRow sql.Row

// SQLRows sql.Rows
type SQLRows sql.Rows

// RowsAffected execute affected raws
type RowsAffected int64

var concurrent = runtime.NumCPU()

// NewGenerator create a new generator
func NewGenerator(cfg Config) *Generator {
	if err := cfg.Revise(); err != nil {
		panic(fmt.Errorf("create generator fail: %w", err))
	}

	return &Generator{
		Config: cfg,
		Data:   make(map[string]*genInfo),
		models: make(map[string]*generate.QueryStructMeta),

		logger: log.Default(),
	}
}

// genInfo info about generated code
type genInfo struct {
	*generate.QueryStructMeta
	Interfaces []*generate.InterfaceMethod
}

func (i *genInfo) appendMethods(methods []*generate.InterfaceMethod) {
	for _, newMethod := range methods {
		if i.methodInGenInfo(newMethod) {
			continue
		}
		i.Interfaces = append(i.Interfaces, newMethod)
	}
}

func (i *genInfo) methodInGenInfo(m *generate.InterfaceMethod) bool {
	for _, method := range i.Interfaces {
		if method.IsRepeatFromSameInterface(m) {
			return true
		}
	}
	return false
}

// Logger  gen logger interface
type Logger interface {
	Println(v ...any)
}

// Generator code generator
type Generator struct {
	Config
	Data   map[string]*genInfo                  // gen query data
	models map[string]*generate.QueryStructMeta // gen model data

	logger Logger
}

// SetLogger  set gen logger
func (g *Generator) SetLogger(logger Logger) {
	g.logger = logger
}

// UseDB set db connection
func (g *Generator) UseDB(db *gorm.DB) {
	if db != nil {
		g.db = db
	}
}

/*
** The feature of mapping table from database server to Golang struct
** Provided by @qqxhb
 */

// GenerateModel catch table info from db, return a BaseStruct
func (g *Generator) GenerateModel(tableName string, opts ...ModelOpt) *generate.QueryStructMeta {
	return g.GenerateModelAs(tableName, g.db.Config.NamingStrategy.SchemaName(tableName), opts...)
}

// GenerateModelAs catch table info from db, return a BaseStruct
func (g *Generator) GenerateModelAs(tableName string, modelName string, opts ...ModelOpt) *generate.QueryStructMeta {
	meta, err := generate.GetQueryStructMeta(g.db, g.genModelConfig(tableName, modelName, opts))
	if err != nil {
		g.db.Logger.Error(context.Background(), "generate struct from table fail: %s", err)
		panic("generate struct fail")
	}
	if meta == nil {
		g.info(fmt.Sprintf("ignore table <%s>", tableName))
		return nil
	}
	g.models[meta.ModelStructName] = meta

	g.info(fmt.Sprintf("got %d columns from table <%s>", len(meta.Fields), meta.TableName))
	return meta
}

// GenerateAllTable generate all tables in db
func (g *Generator) GenerateAllTable(opts ...ModelOpt) (tableModels []interface{}) {
	tableList, err := g.db.Migrator().GetTables()
	if err != nil {
		panic(fmt.Errorf("get all tables fail: %w", err))
	}

	g.info(fmt.Sprintf("find %d table from db: %s", len(tableList), tableList))

	tableModels = make([]interface{}, len(tableList))
	for i, tableName := range tableList {
		tableModels[i] = g.GenerateModel(tableName, opts...)
	}
	return tableModels
}

// GenerateModelFrom generate model from object
func (g *Generator) GenerateModelFrom(obj helper.Object) *generate.QueryStructMeta {
	s, err := generate.GetQueryStructMetaFromObject(obj, g.genModelObjConfig())
	if err != nil {
		panic(fmt.Errorf("generate struct from object fail: %w", err))
	}
	g.models[s.ModelStructName] = s

	g.info(fmt.Sprintf("parse object %s", obj.StructName()))
	return s
}

func (g *Generator) genModelConfig(tableName string, modelName string, modelOpts []ModelOpt) *model.Config {
	if modelOpts == nil {
		modelOpts = g.modelOpts
	} else {
		modelOpts = append(modelOpts, g.modelOpts...)
	}
	return &model.Config{
		ModelPkg:       g.Config.ModelPkgPath,
		TablePrefix:    g.getTablePrefix(),
		TableName:      tableName,
		ModelName:      modelName,
		ImportPkgPaths: g.importPkgPaths,
		ModelOpts:      modelOpts,
		NameStrategy: model.NameStrategy{
			SchemaNameOpts: g.dbNameOpts,
			TableNameNS:    g.tableNameNS,
			ModelNameNS:    g.modelNameNS,
			FileNameNS:     g.fileNameNS,
		},
		FieldConfig: model.FieldConfig{
			DataTypeMap: g.dataTypeMap,

			FieldSignable:       g.FieldSignable,
			FieldNullable:       g.FieldNullable,
			FieldCoverable:      g.FieldCoverable,
			FieldWithIndexTag:   g.FieldWithIndexTag,
			FieldWithTypeTag:    g.FieldWithTypeTag,
			FieldWithDefaultTag: g.FieldWithDefaultTag,

			FieldJSONTagNS: g.fieldJSONTagNS,
		},
	}
}

func (g *Generator) getTablePrefix() string {
	if ns, ok := g.db.NamingStrategy.(schema.NamingStrategy); ok {
		return ns.TablePrefix
	}
	return ""
}

func (g *Generator) genModelObjConfig() *model.Config {
	return &model.Config{
		ModelPkg:       g.Config.ModelPkgPath,
		ImportPkgPaths: g.importPkgPaths,
		NameStrategy: model.NameStrategy{
			TableNameNS: g.tableNameNS,
			ModelNameNS: g.modelNameNS,
			FileNameNS:  g.fileNameNS,
		},
	}
}

// ApplyBasic specify models which will implement basic .diy_method
func (g *Generator) ApplyBasic(models ...interface{}) {
	g.ApplyInterface(func() {}, models...)
}

// ApplyInterface specifies .diy_method interfaces on structures, implement codes will be generated after calling g.Execute()
// eg: g.ApplyInterface(func(model.Method){}, model.User{}, model.Company{})
func (g *Generator) ApplyInterface(fc interface{}, models ...interface{}) {
	structs, err := generate.ConvertStructs(g.db, models...)
	if err != nil {
		g.db.Logger.Error(context.Background(), "check struct fail: %v", err)
		panic("check struct fail")
	}
	g.apply(fc, structs)
}

func (g *Generator) apply(fc interface{}, structs []*generate.QueryStructMeta) {
	interfacePaths, err := parser.GetInterfacePath(fc)
	if err != nil {
		g.db.Logger.Error(context.Background(), "get interface name or file fail: %s", err)
		panic("check interface fail")
	}

	readInterface := new(parser.InterfaceSet)
	err = readInterface.ParseFile(interfacePaths, generate.GetStructNames(structs))
	if err != nil {
		g.db.Logger.Error(context.Background(), "parser interface file fail: %s", err)
		panic("parser interface file fail")
	}

	for _, interfaceStructMeta := range structs {
		if g.judgeMode(WithoutContext) {
			interfaceStructMeta.ReviseFieldNameFor(model.GormKeywords)
		}
		interfaceStructMeta.ReviseFieldNameFor(model.DOKeywords)

		genInfo, err := g.pushQueryStructMeta(interfaceStructMeta)
		if err != nil {
			g.db.Logger.Error(context.Background(), "gen struct fail: %v", err)
			panic("gen struct fail")
		}

		functions, err := generate.BuildDIYMethod(readInterface, interfaceStructMeta, genInfo.Interfaces)
		if err != nil {
			g.db.Logger.Error(context.Background(), "check interface fail: %v", err)
			panic("check interface fail")
		}
		genInfo.appendMethods(functions)
	}
}

// Execute generate code to output path
func (g *Generator) Execute() {
	g.info("Start generating code.")

	if err := g.preflightModels(); err != nil {
		g.db.Logger.Error(context.Background(), "generate model struct fail: %s", err)
		panic("generate model struct fail")
	}
	unitTestTemplate, err := g.preflightQuery()
	if err != nil {
		g.db.Logger.Error(context.Background(), "generate query code fail: %s", err)
		panic("generate query code fail")
	}

	if err := g.generateModelFile(); err != nil {
		g.db.Logger.Error(context.Background(), "generate model struct fail: %s", err)
		panic("generate model struct fail")
	}

	if err := g.generateQueryFile(unitTestTemplate); err != nil {
		g.db.Logger.Error(context.Background(), "generate query code fail: %s", err)
		panic("generate query code fail")
	}

	g.info("Generate code done.")
}

// Check shared inputs before writing either stage. Report failures through the
// same stage and string panic values as generation errors. Manifests are checked
// again when consumed so later read failures are still reported.
func (g *Generator) preflightModels() error {
	if len(g.models) > 0 {
		modelOutPath, err := g.getModelOutputPath()
		if err != nil {
			return err
		}
		if g.Incremental {
			if _, _, err := loadManifest(modelOutPath); err != nil {
				return fmt.Errorf("read model manifest: %w", err)
			}
		}
	}
	return nil
}

func (g *Generator) preflightQuery() (*template.Template, error) {
	if len(g.Data) == 0 {
		return nil, nil
	}
	if g.Incremental || g.MergeQuery {
		manifest, _, err := loadManifest(g.OutPath)
		if err != nil {
			return nil, fmt.Errorf("read query manifest: %w", err)
		}
		if g.MergeQuery && manifest.Mode != 0 && manifest.Mode != uint(g.Mode) {
			return nil, fmt.Errorf("cannot merge query tables with different mode: previous=%d current=%d", manifest.Mode, g.Mode)
		}
	}
	if !g.WithUnitTest || g.UnitTestTemplate == "" {
		return nil, nil
	}
	content, err := os.ReadFile(g.UnitTestTemplate)
	if err != nil {
		return nil, fmt.Errorf("read unit test template: %w", err)
	}
	parsed, err := template.New(string(content)).Parse(string(content))
	if err != nil {
		return nil, fmt.Errorf("parse unit test template: %w", err)
	}
	return parsed, nil
}

// info logger
func (g *Generator) info(logInfos ...string) {
	for _, l := range logInfos {
		g.db.Logger.Info(context.Background(), l)
		g.logger.Println(l)
	}
}

// generateQueryFile generate query code and save to file
func (g *Generator) generateQueryFile(unitTestTemplate *template.Template) (err error) {
	if len(g.Data) == 0 {
		return nil
	}

	if err = os.MkdirAll(g.OutPath, os.ModePerm); err != nil {
		return fmt.Errorf("make dir outpath(%s) fail: %s", g.OutPath, err)
	}

	manifestEnabled := g.Incremental || g.MergeQuery
	var manifest *genManifest
	var manifestPath string
	var manifestMu sync.Mutex
	if manifestEnabled {
		manifest, manifestPath, err = loadManifest(g.OutPath)
		if err != nil {
			return err
		}
		prevMode := manifest.Mode
		if g.MergeQuery && prevMode != 0 && prevMode != uint(g.Mode) {
			return fmt.Errorf("cannot merge query tables with different mode: previous=%d current=%d", prevMode, g.Mode)
		}
		manifest.Mode = uint(g.Mode)
	}

	errs := newAbortGroup()
	pool := pools.NewPool(concurrent)
	// generate query code for all struct, stopping as soon as any table fails
queryLoop:
	for _, info := range g.Data {
		select {
		case <-errs.Aborted(): // stop scheduling further tables
			break queryLoop
		default:
		}
		pool.Wait()
		go func(info *genInfo) {
			defer pool.Done()
			select {
			case <-errs.Aborted(): // a sibling already failed; skip wasted work
				return
			default:
			}

			if err := g.generateSingleQueryFile(info, manifest, &manifestMu); err != nil {
				errs.Abort(err)
				return
			}

			if g.WithUnitTest {
				if err := g.generateQueryUnitTestFile(info, manifest, &manifestMu, unitTestTemplate); err != nil {
					errs.Abort(err)
					return
				}
			}
		}(info)
	}
	// wait for in-flight workers to wind down before draining the failure
	<-pool.AsyncWaitAll()
	if err := errs.Err(); err != nil {
		return err
	}

	genForRoot := *g
	if g.MergeQuery {
		mergedTables, dataForGenGo := g.buildMergedQueryData(manifest)
		manifest.Tables = mergedTables
		genForRoot.Data = dataForGenGo
	}

	// generate query file
	var buf bytes.Buffer
	err = render(tmpl.Header, &buf, map[string]interface{}{
		"Package":        g.queryPkgName,
		"ImportPkgPaths": importList.Add(g.importPkgPaths...).Paths(),
	})
	if err != nil {
		return err
	}

	if g.judgeMode(WithDefaultQuery) {
		err = render(tmpl.DefaultQuery, &buf, &genForRoot)
		if err != nil {
			return err
		}
	}
	err = render(tmpl.QueryMethod, &buf, &genForRoot)
	if err != nil {
		return err
	}

	if manifestEnabled {
		err = g.outputWithManifest(g.OutFile, buf.Bytes(), manifest, filepath.Base(g.OutFile), &manifestMu)
	} else {
		err = g.output(g.OutFile, buf.Bytes())
	}
	if err != nil {
		return err
	}
	g.info("generate query file: " + g.OutFile)

	// generate query unit test file
	if g.WithUnitTest {
		buf.Reset()

		err = render(tmpl.Header, &buf, map[string]interface{}{
			"Package":        g.queryPkgName,
			"ImportPkgPaths": unitTestImportList.Add(g.importPkgPaths...).Paths(),
		})
		if err != nil {
			return err
		}
		err = render(tmpl.DIYMethodTestBasic, &buf, nil)
		if err != nil {
			return err
		}
		err = render(tmpl.QueryMethodTest, &buf, &genForRoot)
		if err != nil {
			return err
		}
		fileName := strings.TrimSuffix(g.OutFile, ".go") + "_test.go"
		if manifestEnabled {
			err = g.outputWithManifest(fileName, buf.Bytes(), manifest, filepath.Base(fileName), &manifestMu)
		} else {
			err = g.output(fileName, buf.Bytes())
		}
		if err != nil {
			return err
		}
		g.info("generate unit test file: " + fileName)
	}

	if manifestEnabled {
		if err := saveManifest(manifestPath, manifest); err != nil {
			return err
		}
	}
	return nil
}

func (g *Generator) buildMergedQueryData(manifest *genManifest) (map[string]genManifestTable, map[string]*genInfo) {
	currentTables := make(map[string]genManifestTable, len(g.Data))
	for _, d := range g.Data {
		currentTables[d.ModelStructName] = genManifestTable{
			ModelStructName: d.ModelStructName,
			QueryStructName: d.QueryStructName,
			FileName:        d.FileName,
		}
	}

	mergedTables := currentTables
	if g.MergeQuery {
		mergedTables = make(map[string]genManifestTable, len(manifest.Tables)+len(currentTables))
		for k, v := range manifest.Tables {
			mergedTables[k] = v
		}
		for k, v := range currentTables {
			mergedTables[k] = v
		}
		for k, v := range mergedTables {
			if _, err := os.Stat(filepath.Join(g.OutPath, v.FileName+".gen.go")); err != nil && errors.Is(err, os.ErrNotExist) {
				if _, ok := currentTables[k]; !ok {
					delete(mergedTables, k)
				}
			}
		}
	}

	dataForGenGo := g.Data
	if g.MergeQuery {
		dataForGenGo = make(map[string]*genInfo, len(mergedTables))
		for k, v := range g.Data {
			dataForGenGo[k] = v
		}
		for k, v := range mergedTables {
			if _, ok := dataForGenGo[k]; ok {
				continue
			}
			meta := (&generate.QueryStructMeta{
				ModelStructName: v.ModelStructName,
				QueryStructName: v.QueryStructName,
				FileName:        v.FileName,
			}).IfaceMode(g.judgeMode(WithQueryInterface) || g.judgeMode(WithGeneric)).GenericMode(g.judgeMode(WithGeneric))
			dataForGenGo[k] = &genInfo{QueryStructMeta: meta}
		}
	}

	return mergedTables, dataForGenGo
}

// generateSingleQueryFile generate query code and save to file
func (g *Generator) generateSingleQueryFile(data *genInfo, m *genManifest, mu *sync.Mutex) (err error) {
	var buf bytes.Buffer

	structPkgPath := data.StructInfo.PkgPath
	if structPkgPath == "" {
		structPkgPath = g.modelPkgPath
	}
	err = render(tmpl.Header, &buf, map[string]interface{}{
		"Package":        g.queryPkgName,
		"ImportPkgPaths": importList.Add(g.importPkgPaths...).Add(structPkgPath).Add(getImportPkgPaths(data)...).Paths(),
	})
	if err != nil {
		return err
	}

	data.QueryStructMeta = data.QueryStructMeta.
		IfaceMode(g.judgeMode(WithQueryInterface) || g.judgeMode(WithGeneric)).
		GenericMode(g.judgeMode(WithGeneric))

	structTmpl := tmpl.TableQueryStructWithContext
	crudTmpl := tmpl.CRUDMethod
	ifaceTmpl := ""

	if g.judgeMode(WithQueryInterface) {
		ifaceTmpl = tmpl.TableQueryIface
	}
	if g.judgeMode(WithoutContext) {
		structTmpl = tmpl.TableQueryStruct
	}
	if g.judgeMode(WithGeneric) {
		structTmpl += tmpl.DefineGenericsMethodStruct
		crudTmpl = tmpl.CRUDGenericMethod
		ifaceTmpl = tmpl.TableGenericQueryIface
	} else {
		structTmpl += tmpl.DefineMethodStruct
	}
	err = render(structTmpl, &buf, data.QueryStructMeta)
	if err != nil {
		return err
	}
	err = render(ifaceTmpl, &buf, data)
	if err != nil {
		return err
	}

	for _, method := range data.Interfaces {
		if method.Section == nil || method.Section.IsNull() {
			// Do not generate method when Section is nil or isNull,
			// which indicates SkipImpl is true.
			continue
		}
		err = render(tmpl.DIYMethod, &buf, method)
		if err != nil {
			return err
		}
	}

	err = render(crudTmpl, &buf, data.QueryStructMeta)
	if err != nil {
		return err
	}

	defer g.info(fmt.Sprintf("generate query file: %s%s%s.gen.go", g.OutPath, string(os.PathSeparator), data.FileName))
	fileName := fmt.Sprintf("%s%s%s.gen.go", g.OutPath, string(os.PathSeparator), data.FileName)
	if m == nil {
		return g.output(fileName, buf.Bytes())
	}
	return g.outputWithManifest(fileName, buf.Bytes(), m, filepath.Base(fileName), mu)
}

// generateQueryUnitTestFile generate unit test file for query
func (g *Generator) generateQueryUnitTestFile(data *genInfo, m *genManifest, mu *sync.Mutex, unitTestTemplate *template.Template) (err error) {
	var buf bytes.Buffer

	structPkgPath := data.StructInfo.PkgPath
	if structPkgPath == "" {
		structPkgPath = g.modelPkgPath
	}
	err = render(tmpl.Header, &buf, map[string]interface{}{
		"Package":        g.queryPkgName,
		"ImportPkgPaths": unitTestImportList.Add(structPkgPath).Add(data.ImportPkgPaths...).Paths(),
	})
	if err != nil {
		return err
	}

	if unitTestTemplate != nil {
		err = unitTestTemplate.Execute(&buf, data.QueryStructMeta)
	} else {
		err = render(tmpl.CRUDMethodTest, &buf, data.QueryStructMeta)
	}
	if err != nil {
		return err
	}

	for _, method := range data.Interfaces {
		err = render(tmpl.DIYMethodTest, &buf, method)
		if err != nil {
			return err
		}
	}

	defer g.info(fmt.Sprintf("generate unit test file: %s%s%s.gen_test.go", g.OutPath, string(os.PathSeparator), data.FileName))
	fileName := fmt.Sprintf("%s%s%s.gen_test.go", g.OutPath, string(os.PathSeparator), data.FileName)
	if m == nil {
		return g.output(fileName, buf.Bytes())
	}
	return g.outputWithManifest(fileName, buf.Bytes(), m, filepath.Base(fileName), mu)
}

// generateModelFile generate model structures and save to file
func (g *Generator) generateModelFile() error {
	if len(g.models) == 0 {
		return nil
	}

	modelOutPath, err := g.getModelOutputPath()
	if err != nil {
		return err
	}

	if err = os.MkdirAll(modelOutPath, os.ModePerm); err != nil {
		return fmt.Errorf("create model pkg path(%s) fail: %s", modelOutPath, err)
	}

	manifestEnabled := g.Incremental
	var manifest *genManifest
	var manifestPath string
	var manifestMu sync.Mutex
	if manifestEnabled {
		manifest, manifestPath, err = loadManifest(modelOutPath)
		if err != nil {
			return err
		}
		manifest.Mode = uint(g.Mode)
	}

	errs := newAbortGroup()
	pool := pools.NewPool(concurrent)
modelLoop:
	for _, data := range g.models {
		if data == nil || !data.Generated {
			continue
		}
		select {
		case <-errs.Aborted(): // stop scheduling further tables
			break modelLoop
		default:
		}
		pool.Wait()
		go func(data *generate.QueryStructMeta) {
			defer pool.Done()
			select {
			case <-errs.Aborted(): // a sibling already failed; skip wasted work
				return
			default:
			}

			var buf bytes.Buffer
			if err := render(tmpl.Model, &buf, data); err != nil {
				errs.Abort(err)
				return
			}

			for _, customTemplate := range data.CustomTemplates {
				if err := render(customTemplate, &buf, data); err != nil {
					errs.Abort(err)
					return
				}
			}

			for _, method := range data.ModelMethods {
				if err := render(tmpl.ModelMethod, &buf, method); err != nil {
					errs.Abort(err)
					return
				}
			}

			modelFile := modelOutPath + data.FileName + ".gen.go"
			var err error
			if manifestEnabled {
				err = g.outputWithManifest(modelFile, buf.Bytes(), manifest, filepath.Base(modelFile), &manifestMu)
			} else {
				err = g.output(modelFile, buf.Bytes())
			}
			if err != nil {
				errs.Abort(err)
				return
			}

			g.info(fmt.Sprintf("generate model file(table <%s> -> {%s.%s}): %s", data.TableName, data.StructInfo.Package, data.StructInfo.Type, modelFile))
		}(data)
	}
	// wait for in-flight workers to wind down before draining the failure
	<-pool.AsyncWaitAll()
	if err := errs.Err(); err != nil {
		// the round failed; skip manifest persistence and pkg path detection
		return err
	}
	if manifestEnabled {
		if err := saveManifest(manifestPath, manifest); err != nil {
			return err
		}
	}
	g.fillModelPkgPath(modelOutPath)
	return nil
}

func (g *Generator) getModelOutputPath() (outPath string, err error) {
	if strings.Contains(g.ModelPkgPath, string(os.PathSeparator)) {
		outPath, err = filepath.Abs(g.ModelPkgPath)
		if err != nil {
			return "", fmt.Errorf("cannot parse model pkg path: %w", err)
		}
	} else {
		outPath = filepath.Join(filepath.Dir(g.OutPath), g.ModelPkgPath)
	}
	return outPath + string(os.PathSeparator), nil
}

func (g *Generator) fillModelPkgPath(filePath string) {
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName,
		Dir:  filePath,
	})
	if err != nil {
		g.db.Logger.Warn(context.Background(), "parse model pkg path fail: %s", err)
		return
	}
	if len(pkgs) == 0 {
		g.db.Logger.Warn(context.Background(), "parse model pkg path fail: got 0 packages")
		return
	}
	g.Config.modelPkgPath = pkgs[0].PkgPath
}

func (g *Generator) format(fileName string, content []byte) ([]byte, error) {
	result, err := imports.Process(fileName, content, nil)
	if err == nil {
		if g.UseAny {
			// Rewrite the empty interface onto its "any" alias as the last step,
			// after gofmt normalization: the formatted text spells every empty
			// interface exactly "interface{}", so a plain ReplaceAll cannot miss
			// occurrences or touch non-empty interfaces like "interface{ M() }".
			// Doing it here also lets the incremental manifest hash cover the
			// final bytes. Literal "interface{}" inside comments and string
			// literals is rewritten too.
			result = []byte(strings.ReplaceAll(string(result), "interface{}", "any"))
		}
		return result, nil
	}

	lines := strings.Split(string(content), "\n")
	errLine, _ := strconv.Atoi(strings.Split(err.Error(), ":")[1])
	startLine, endLine := errLine-5, errLine+5
	fmt.Println("Format fail:", errLine, err)
	if startLine < 0 {
		startLine = 0
	}
	if endLine > len(lines)-1 {
		endLine = len(lines) - 1
	}
	for i := startLine; i <= endLine; i++ {
		fmt.Println(i, lines[i])
	}
	return nil, fmt.Errorf("cannot format file: %w", err)
}

// output format and output
func (g *Generator) output(fileName string, content []byte) error {
	result, err := g.format(fileName, content)
	if err != nil {
		return err
	}
	return os.WriteFile(fileName, result, 0640)
}

func (g *Generator) outputWithManifest(fileName string, content []byte, m *genManifest, key string, mu *sync.Mutex) error {
	result, err := g.format(fileName, content)
	if err != nil {
		return err
	}

	hash := sha256Hex(result)
	if g.Incremental {
		mu.Lock()
		old := m.Files[key]
		mu.Unlock()
		if old == hash {
			if _, err := os.Stat(fileName); err == nil {
				return nil
			}
		}
	} else {
		// always write
	}

	if err := os.WriteFile(fileName, result, 0640); err != nil {
		return err
	}

	mu.Lock()
	m.Files[key] = hash
	mu.Unlock()
	return nil
}

func (g *Generator) pushQueryStructMeta(meta *generate.QueryStructMeta) (*genInfo, error) {
	structName := meta.ModelStructName
	if g.Data[structName] == nil {
		g.Data[structName] = &genInfo{QueryStructMeta: meta}
	}
	if g.Data[structName].Source != meta.Source {
		return nil, fmt.Errorf("cannot generate struct with the same name from different source:%s.%s and %s.%s",
			meta.StructInfo.Package, meta.ModelStructName, g.Data[structName].StructInfo.Package, g.Data[structName].ModelStructName)
	}
	return g.Data[structName], nil
}

var builtinTemplateCache struct {
	once      sync.Once
	templates map[string]*parsedBuiltinTemplate
}

// Built-in template strings form a fixed, bounded set. Custom template text is
// deliberately not retained. Initialize on the generation path so applications
// using only the runtime DAO need neither this map nor the template strings.
func loadBuiltinTemplates() map[string]*parsedBuiltinTemplate {
	builtinTemplateCache.once.Do(func() {
		sources := []string{
			tmpl.Header, tmpl.DefaultQuery, tmpl.QueryMethod,
			tmpl.DIYMethodTestBasic, tmpl.QueryMethodTest,
			tmpl.TableQueryStructWithContext + tmpl.DefineMethodStruct,
			tmpl.TableQueryStruct + tmpl.DefineMethodStruct,
			tmpl.TableQueryStructWithContext + tmpl.DefineGenericsMethodStruct,
			tmpl.TableQueryStruct + tmpl.DefineGenericsMethodStruct,
			tmpl.TableQueryIface, tmpl.TableGenericQueryIface,
			tmpl.DIYMethod, tmpl.CRUDMethod, tmpl.CRUDGenericMethod,
			tmpl.CRUDMethodTest, tmpl.DIYMethodTest, tmpl.Model, tmpl.ModelMethod,
		}
		cache := make(map[string]*parsedBuiltinTemplate, len(sources))
		for _, source := range sources {
			cache[source] = new(parsedBuiltinTemplate)
		}
		builtinTemplateCache.templates = cache
	})
	return builtinTemplateCache.templates
}

type parsedBuiltinTemplate struct {
	once     sync.Once
	template *template.Template
	err      error
}

func render(source string, wr io.Writer, data interface{}) error {
	if source == "" {
		return nil
	}
	if cached := loadBuiltinTemplates()[source]; cached != nil {
		cached.once.Do(func() {
			cached.template, cached.err = template.New(source).Parse(source)
		})
		if cached.err != nil {
			return cached.err
		}
		return cached.template.Execute(wr, data)
	}
	t, err := template.New(source).Parse(source)
	if err != nil {
		return err
	}
	return t.Execute(wr, data)
}

func getImportPkgPaths(data *genInfo) []string {
	importPathMap := make(map[string]struct{})
	for _, path := range data.ImportPkgPaths {
		importPathMap[path] = struct{}{}
	}
	// imports.Process (called in Generator.output) will guess missing imports, and will be
	// much faster if import path is already specified. So add all imports from DIY interface package.
	for _, method := range data.Interfaces {
		for _, param := range method.Params {
			importPathMap[param.PkgPath] = struct{}{}
		}
	}
	importPkgPaths := make([]string, 0, len(importPathMap))
	for importPath := range importPathMap {
		importPkgPaths = append(importPkgPaths, importPath)
	}
	return importPkgPaths
}
