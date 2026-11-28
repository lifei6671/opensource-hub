//go:build !windows

package ops

import (
	"errors"
	"golang.org/x/sys/unix"
)

func diskUsedPercent(path string) (float64, error) {
	var s unix.Statfs_t
	if e := unix.Statfs(path, &s); e != nil {
		return 0, e
	}
	if s.Blocks == 0 {
		return 0, errors.New("filesystem capacity unknown")
	}
	return 100 * (1 - float64(s.Bavail)/float64(s.Blocks)), nil
}
