package generation_test

import (
	"path/filepath"
	"testing"

	"gorm.io/gen/tests/internal/golden"
	"gorm.io/gen/tests/internal/runtimefixture"
)

func TestRuntimeFixtureMatchesGenerator(t *testing.T) {
	for _, test := range []struct {
		name     string
		generate func(string)
	}{
		{"query", runtimefixture.Generate},
		{"querygeneric", runtimefixture.GenerateGeneric},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotDir := filepath.Join(t.TempDir(), test.name)
			test.generate(gotDir)
			wantDir := filepath.Join("..", "fixture", test.name)
			if err := golden.CompareDirs(wantDir, gotDir); err != nil {
				t.Fatalf("runtime query fixture is stale: %v", err)
			}
		})
	}
}
