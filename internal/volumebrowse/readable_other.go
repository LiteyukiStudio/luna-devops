//go:build !unix

package volumebrowse

import (
	"io/fs"
	"os"
)

func isEntryReadable(info fs.FileInfo) bool {
	if info == nil || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	return info.Mode().Perm()&0o444 != 0
}
