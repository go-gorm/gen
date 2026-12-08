package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFileBindingsAreIndependentAndObserveSourceChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "methods.go")
	source := `package methods
import "time"
type First interface {
 // SELECT * FROM users WHERE name=@name
 Find(name string, at time.Time) (string, error)
}
type Second interface {
 Find(id int64) (int64, error)
}
`
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []*InterfacePath{
		{Name: "First", FullName: "methods.First", Files: []string{file}},
		{Name: "Second", FullName: "methods.Second", Files: []string{file}},
		{Name: "First", FullName: "methods.First", Files: []string{file}},
	}
	set := new(InterfaceSet)
	if err := set.ParseFile(paths, []string{"User"}); err != nil {
		t.Fatal(err)
	}
	if len(set.Interfaces) != 3 {
		t.Fatalf("expected 3 bindings, got %d", len(set.Interfaces))
	}
	a, c := set.Interfaces[0].Methods[0], set.Interfaces[2].Methods[0]
	if a.Params[1].PkgPath != `"time"` || a.File != file || a.Line == 0 {
		t.Fatalf("lost source metadata: %+v", a)
	}
	a.Params[0].Type = "changed"
	a.Result[0].Type = "changed"
	a.Doc = "changed"
	if c.Params[0].Type != "string" || c.Result[0].Type != "string" || c.Doc == "changed" {
		t.Fatalf("bindings share mutable method data: %+v", c)
	}
	source = strings.ReplaceAll(source, "name string", "name int")
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	fresh := new(InterfaceSet)
	if err := fresh.ParseFile(paths[:1], []string{"User"}); err != nil {
		t.Fatal(err)
	}
	if got := fresh.Interfaces[0].Methods[0].Params[0].Type; got != "int" {
		t.Fatalf("source change hidden by cache: got %s", got)
	}
}

func TestParseFileStillRejectsMissingInterfacesAndInvalidSources(t *testing.T) {
	for _, source := range []string{"package p\ntype Present interface{}", "package p\ntype Present interface{"} {
		file := filepath.Join(t.TempDir(), "methods.go")
		if err := os.WriteFile(file, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		set := new(InterfaceSet)
		if err := set.ParseFile([]*InterfacePath{{Name: "Missing", FullName: "p.Missing", Files: []string{file}}}, nil); err == nil {
			t.Fatalf("expected source error for %q", source)
		}
	}
}

func BenchmarkParseInterfacesSameFile(b *testing.B) {
	for _, count := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("Interfaces=%d", count), func(b *testing.B) {
			var source strings.Builder
			source.WriteString("package methods\n")
			paths := make([]*InterfacePath, count)
			file := filepath.Join(b.TempDir(), "methods.go")
			for n := range paths {
				name := fmt.Sprintf("Method%d", n)
				fmt.Fprintf(&source, "type %s interface { Find(id int64) (string,error) }\n", name)
				paths[n] = &InterfacePath{Name: name, FullName: "methods." + name, Files: []string{file}}
			}
			if err := os.WriteFile(file, []byte(source.String()), 0600); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				set := new(InterfaceSet)
				if err := set.ParseFile(paths, []string{"User"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
