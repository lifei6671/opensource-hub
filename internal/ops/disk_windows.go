package ops

import (
	"errors"
	"golang.org/x/sys/windows"
)

func diskUsedPercent(path string) (float64, error) {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return 0, e
	}
	var available, total, free uint64
	if e = windows.GetDiskFreeSpaceEx(p, &available, &total, &free); e != nil {
		return 0, e
	}
	if total == 0 {
		return 0, errors.New("filesystem capacity unknown")
	}
	return 100 * (1 - float64(available)/float64(total)), nil
}
