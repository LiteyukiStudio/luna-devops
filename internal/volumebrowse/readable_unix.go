//go:build unix

package volumebrowse

import (
	"io/fs"
	"os"
	"slices"
	"syscall"
)

func isEntryReadable(info fs.FileInfo) bool {
	if info == nil {
		return false
	}
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return mode.Perm()&0o444 != 0
	}
	euid := uint32(os.Geteuid())
	if euid == 0 {
		return true
	}
	neededOwner := fs.FileMode(0o400)
	neededGroup := fs.FileMode(0o040)
	neededOther := fs.FileMode(0o004)
	if mode.IsDir() {
		neededOwner = 0o500
		neededGroup = 0o050
		neededOther = 0o005
	}
	perm := mode.Perm()
	if st.Uid == euid {
		return perm&neededOwner == neededOwner
	}
	egid := uint32(os.Getegid())
	if st.Gid == egid {
		return perm&neededGroup == neededGroup
	}
	if groups, err := os.Getgroups(); err == nil {
		if slices.Contains(groups, int(st.Gid)) {
			return perm&neededGroup == neededGroup
		}
	}
	return perm&neededOther == neededOther
}
