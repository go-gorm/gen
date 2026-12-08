//go:build linux

package gen

import (
	"path/filepath"
	"syscall"
)

// Linux exposes ACLs as extended attributes. Avoid inode replacement if either
// the file or its parent has attributes, or if metadata cannot be inspected.
// Parent attributes may include a default ACL inherited by a temporary file.
func canReplaceOutputMetadata(path string) bool {
	for _, name := range []string{path, filepath.Dir(path)} {
		size, err := syscall.Listxattr(name, nil)
		if err != nil || size != 0 {
			return false
		}
	}
	return true
}
