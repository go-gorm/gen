//go:build !unix

package gen

import "os"

// Without portable link-count and ownership metadata, preserve existing inodes.
func canReplaceOutputInode(os.FileInfo) bool { return false }
