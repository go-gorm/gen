package gen

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAtomicOutputPreservesCompleteFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.gen.go")
	before := bytes.Repeat([]byte("old"), 4096)
	after := bytes.Repeat([]byte("new"), 8192)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !canReplaceOutputInode(info) || !canReplaceOutputMetadata(path) {
		t.Skip("existing output requires in-place writes on this platform")
	}
	stop := make(chan struct{})
	readerErrors := make(chan error, 1)
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			content, err := os.ReadFile(path)
			if err != nil {
				readerErrors <- err
				return
			}
			if !bytes.Equal(content, before) && !bytes.Equal(content, after) {
				readerErrors <- &os.PathError{Op: "read incomplete output", Path: path, Err: os.ErrInvalid}
				return
			}
		}
	}()
	for i := 0; i < 20; i++ {
		content := before
		if i%2 == 0 {
			content = after
		}
		if err := writeFileAtomic(path, content, 0640); err != nil {
			close(stop)
			readers.Wait()
			t.Fatal(err)
		}
	}
	close(stop)
	readers.Wait()
	select {
	case err := <-readerErrors:
		t.Fatal(err)
	default:
	}
	info, err = os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions changed: info=%v error=%v", info, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary files left behind: entries=%v error=%v", entries, err)
	}
}

func TestAtomicOutputPreservesHardLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "model.gen.go")
	alias := filepath.Join(dir, "alias.go")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := writeFileAtomic(path, []byte("new"), 0640); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, alias} {
		content, err := os.ReadFile(name)
		if err != nil || string(content) != "new" {
			t.Fatalf("hard-linked output %s = %q, error=%v", name, content, err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	aliasInfo, err := os.Stat(alias)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(info, aliasInfo) || info.Mode().Perm() != 0600 {
		t.Fatal("in-place output changed its inode or permissions")
	}
}

func TestAtomicOutputFollowsSymlinks(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new-target", true: "existing-target"}[existing], func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "target.go")
			if existing {
				if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(dir, "model.gen.go")
			if err := os.Symlink("target.go", link); err != nil {
				t.Fatal(err)
			}
			if err := writeFileAtomic(link, []byte("new"), 0640); err != nil {
				t.Fatal(err)
			}
			info, err := os.Lstat(link)
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("symlink replaced: info=%v error=%v", info, err)
			}
			content, err := os.ReadFile(target)
			if err != nil || string(content) != "new" {
				t.Fatalf("target = %q, error=%v", content, err)
			}
		})
	}
}

func TestAtomicOutputFailureLeavesExistingOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cannot-replace-directory")
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new"), 0640); err == nil {
		t.Fatal("expected error replacing directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("existing output changed: entries=%v error=%v", entries, err)
	}
	if err := writeFileAtomic(filepath.Join(dir, "missing", "model.go"), nil, 0640); err == nil {
		t.Fatal("expected error for missing parent")
	}
	link := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", link); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(link, nil, 0640); err == nil {
		t.Fatal("expected error for symlink loop")
	}
}

func TestAtomicOutputDoesNotOverwriteReadOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "protected.gen.go")
	if err := os.WriteFile(path, []byte("original"), 0400); err != nil {
		t.Fatal(err)
	}
	probe, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		_ = probe.Close()
		t.Skip("process can write read-only files")
	}
	if err := writeFileAtomic(path, []byte("replacement"), 0640); err == nil {
		t.Fatal("expected write permission error")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "original" {
		t.Fatalf("read-only output changed: content=%q error=%v", content, err)
	}
}

func TestAtomicOutputResolvesParentSymlinksBeforeDotDot(t *testing.T) {
	dir := t.TempDir()
	physical := filepath.Join(dir, "other")
	if err := os.MkdirAll(filepath.Join(physical, "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other/deep", filepath.Join(dir, "jump")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked.go")
	if err := os.Symlink("jump/../target.go", link); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(link, []byte("target"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(dir+"/jump/../direct.go", []byte("direct"), 0640); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"target.go", "direct.go"} {
		if _, err := os.Stat(filepath.Join(physical, name)); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("wrote wrong path for %s: error=%v", name, err)
		}
	}
}
