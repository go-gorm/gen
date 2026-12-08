package gen

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"text/template"

	"gorm.io/gen/internal/generate"
	"gorm.io/gen/internal/model"
	"gorm.io/gen/internal/parser"
	tmpl "gorm.io/gen/internal/template"
)

func templateBenchmarkMeta() *generate.QueryStructMeta {
	return &generate.QueryStructMeta{
		S:               "u",
		FileName:        "template_users",
		TableName:       "template_users",
		ModelStructName: "TemplateUser",
		QueryStructName: "templateUser",
		StructInfo:      parser.Param{Package: "model", Type: "TemplateUser"},
		Fields: []*model.Field{
			{Name: "ID", ColumnName: "id", Type: "int64"},
			{Name: "Name", ColumnName: "name", Type: "string"},
			{Name: "Email", ColumnName: "email", Type: "string"},
			{Name: "Age", ColumnName: "age", Type: "int32"},
			{Name: "Active", ColumnName: "active", Type: "bool"},
			{Name: "Score", ColumnName: "score", Type: "float64"},
			{Name: "TeamID", ColumnName: "team_id", Type: "uint64"},
			{Name: "CreatedAt", ColumnName: "created_at", Type: "time.Time"},
			{Name: "UpdatedAt", ColumnName: "updated_at", Type: "time.Time"},
			{Name: "Payload", ColumnName: "payload", Type: "[]byte"},
		},
	}
}

func TestRenderBuiltinMatchesUncached(t *testing.T) {
	for source := range loadBuiltinTemplates() {
		if _, err := template.New(source).Parse(source); err != nil {
			t.Fatalf("invalid built-in template: %v", err)
		}
	}
	tests := []struct {
		name   string
		source string
	}{
		{"struct_context", tmpl.TableQueryStructWithContext + tmpl.DefineMethodStruct},
		{"struct_without_context", tmpl.TableQueryStruct + tmpl.DefineMethodStruct},
		{"generic_context", tmpl.TableQueryStructWithContext + tmpl.DefineGenericsMethodStruct},
		{"generic_without_context", tmpl.TableQueryStruct + tmpl.DefineGenericsMethodStruct},
		{"crud", tmpl.CRUDMethod},
		{"generic_crud", tmpl.CRUDGenericMethod},
		{"model", tmpl.Model},
		{"unit_tests", tmpl.CRUDMethodTest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := templateBenchmarkMeta().IfaceMode(true).GenericMode(true)
			parsed, err := template.New(tt.source).Parse(tt.source)
			if err != nil {
				t.Fatal(err)
			}
			var want, got bytes.Buffer
			if err := parsed.Execute(&want, data); err != nil {
				t.Fatal(err)
			}
			if err := render(tt.source, &got, data); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(want.Bytes(), got.Bytes()) {
				t.Fatal("cached rendering changed generated output")
			}
		})
	}
}

func TestRenderBuiltinConcurrent(t *testing.T) {
	const workers = 16
	source := tmpl.TableQueryStructWithContext + tmpl.DefineMethodStruct
	data := templateBenchmarkMeta()
	parsed, err := template.New(source).Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	var expected bytes.Buffer
	if err := parsed.Execute(&expected, data); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got bytes.Buffer
			if err := render(source, &got, data); err != nil {
				t.Error(err)
				return
			}
			if !bytes.Equal(expected.Bytes(), got.Bytes()) {
				t.Error("concurrent rendering changed generated output")
			}
		}()
	}
	wg.Wait()
}

func TestRenderCustomDoesNotGrowBuiltinCache(t *testing.T) {
	size := len(loadBuiltinTemplates())
	for i := 0; i < 100; i++ {
		var got bytes.Buffer
		source := fmt.Sprintf("custom %d: {{.}}", i)
		if err := render(source, &got, "value"); err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("custom %d: value", i); got.String() != want {
			t.Fatalf("rendered %q, want %q", got.String(), want)
		}
	}
	if len(loadBuiltinTemplates()) != size {
		t.Fatal("custom templates grew the process-wide cache")
	}
	if err := render("{{if}}", &bytes.Buffer{}, nil); err == nil {
		t.Fatal("custom template syntax error was not returned")
	}
}

// This isolates parsing and rendering; it does not measure full generation.
func BenchmarkRenderBuiltin(b *testing.B) {
	source := tmpl.TableQueryStructWithContext + tmpl.DefineMethodStruct
	data := templateBenchmarkMeta()
	b.Run("ParseAndExecute", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var output bytes.Buffer
			parsed, err := template.New(source).Parse(source)
			if err != nil {
				b.Fatal(err)
			}
			if err := parsed.Execute(&output, data); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CachedRender", func(b *testing.B) {
		if err := render(source, &bytes.Buffer{}, data); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var output bytes.Buffer
			if err := render(source, &output, data); err != nil {
				b.Fatal(err)
			}
		}
	})
}
