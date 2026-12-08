package gen

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gen/internal/generate"
	"gorm.io/gen/internal/model"
	"gorm.io/gen/internal/parser"
)

func newPreflightGenerator(t *testing.T) (*Generator, string, string) {
	t.Helper()
	dir := t.TempDir()
	modelDir := filepath.Join(dir, "model")
	g := NewGenerator(Config{
		OutPath:      filepath.Join(dir, "query"),
		ModelPkgPath: modelDir,
		Mode:         WithDefaultQuery,
		Incremental:  true,
	})
	meta := &generate.QueryStructMeta{
		Generated:       true,
		Source:          model.Object,
		FileName:        "preflight_fixture",
		TableName:       "preflight_fixtures",
		S:               "p",
		ModelStructName: "PreflightFixture",
		QueryStructName: "preflightFixture",
		StructInfo:      parser.Param{Package: "model", Type: "PreflightFixture"},
		Fields:          []*model.Field{{Name: "ID", ColumnName: "id", Type: "int64"}},
	}
	g.models[meta.ModelStructName] = meta
	g.ApplyBasic(meta)
	if err := os.MkdirAll(modelDir, 0750); err != nil {
		t.Fatal(err)
	}
	modelFile := filepath.Join(modelDir, meta.FileName+".gen.go")
	if err := os.WriteFile(modelFile, []byte("existing model output"), 0640); err != nil {
		t.Fatal(err)
	}
	return g, modelDir, modelFile
}

func TestExecutePreflightPreservesModelOutput(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *Generator, string)
	}{
		{"corrupt_query_manifest", func(t *testing.T, g *Generator, _ string) {
			if err := os.MkdirAll(g.OutPath, 0750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(g.OutPath, manifestFileName), []byte("{"), 0640); err != nil {
				t.Fatal(err)
			}
		}},
		{"query_mode_mismatch", func(t *testing.T, g *Generator, _ string) {
			g.MergeQuery = true
			if err := os.MkdirAll(g.OutPath, 0750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(g.OutPath, manifestFileName), []byte(`{"version":1,"mode":4}`), 0640); err != nil {
				t.Fatal(err)
			}
		}},
		{"corrupt_model_manifest", func(t *testing.T, _ *Generator, modelDir string) {
			if err := os.WriteFile(filepath.Join(modelDir, manifestFileName), []byte("{"), 0640); err != nil {
				t.Fatal(err)
			}
		}},
		{"missing_unit_template", func(t *testing.T, g *Generator, _ string) {
			g.WithUnitTest = true
			g.UnitTestTemplate = filepath.Join(t.TempDir(), "missing.tmpl")
		}},
		{"invalid_unit_template", func(t *testing.T, g *Generator, _ string) {
			g.WithUnitTest = true
			g.UnitTestTemplate = filepath.Join(t.TempDir(), "invalid.tmpl")
			if err := os.WriteFile(g.UnitTestTemplate, []byte("{{if}}"), 0640); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, modelDir, modelFile := newPreflightGenerator(t)
			tt.setup(t, g, modelDir)
			wantPanic := "generate query code fail"
			if tt.name == "corrupt_model_manifest" {
				wantPanic = "generate model struct fail"
			}
			if got := executePanic(g); got != wantPanic {
				t.Fatalf("Execute panic = %v (%T), want stage string %q", got, got, wantPanic)
			}
			got, err := os.ReadFile(modelFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "existing model output" {
				t.Fatal("preflight failure replaced existing model output")
			}
			if _, err := os.Stat(filepath.Join(g.OutPath, "gen.go")); !os.IsNotExist(err) {
				t.Fatalf("preflight failure created aggregate query output: %v", err)
			}
		})
	}
}

func TestExecutePreflightIgnoresUnusedInputs(t *testing.T) {
	dir := t.TempDir()
	modelDir := filepath.Join(dir, "model")
	if err := os.MkdirAll(modelDir, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, manifestFileName), []byte("{"), 0640); err != nil {
		t.Fatal(err)
	}
	g := NewGenerator(Config{
		OutPath:          filepath.Join(dir, "query"),
		ModelPkgPath:     modelDir,
		Incremental:      true,
		WithUnitTest:     true,
		UnitTestTemplate: filepath.Join(dir, "missing.tmpl"),
	})
	if got := executePanic(g); got != nil {
		t.Fatalf("empty generation inspected unused inputs: %v", got)
	}
	if _, err := os.Stat(g.OutPath); !os.IsNotExist(err) {
		t.Fatalf("empty generation created query directory: %v", err)
	}
}

func TestExecutePropagatesUnitTestGenerationFailures(t *testing.T) {
	for _, stage := range []string{"template_execution", "table_output", "aggregate_output"} {
		t.Run(stage, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "query")
			g := NewGenerator(Config{OutPath: outPath, WithUnitTest: true, Incremental: true, Mode: WithDefaultQuery})
			g.ApplyBasic(ManifestUserFixture{})
			g.UnitTestTemplate = filepath.Join(t.TempDir(), "custom.tmpl")
			content := "// custom tests\n"
			if stage == "template_execution" {
				content = "{{.MissingField}}"
			}
			if err := os.WriteFile(g.UnitTestTemplate, []byte(content), 0640); err != nil {
				t.Fatal(err)
			}
			if stage != "template_execution" {
				fileName := "gen_test.go"
				if stage == "table_output" {
					fileName = g.Data["ManifestUserFixture"].FileName + ".gen_test.go"
				}
				if err := os.MkdirAll(filepath.Join(outPath, fileName), 0750); err != nil {
					t.Fatal(err)
				}
			}
			var captured bytes.Buffer
			g.SetLogger(log.New(&captured, "", 0))
			if got := executePanic(g); got == nil {
				t.Fatal("Execute did not propagate unit-test generation failure")
			}
			if strings.Contains(captured.String(), "Generate code done.") {
				t.Fatal("failed generation logged success")
			}
			if _, err := os.Stat(filepath.Join(outPath, manifestFileName)); !os.IsNotExist(err) {
				t.Fatalf("failed generation persisted its manifest: %v", err)
			}
		})
	}
}
