//go:build unix

package gen

import (
	"os"
	"syscall"
)

// In-place writes preserve hard links and ownership that a new inode would lose.
// Be conservative when the platform cannot provide the expected stat metadata.
func canReplaceOutputInode(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1 &&
		uint64(stat.Uid) == uint64(os.Geteuid()) &&
		uint64(stat.Gid) == uint64(os.Getegid()) &&
		info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0
}
