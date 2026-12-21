package muffincluster

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func validOfficeFile(s *unix.Stat_t, owner uint32) bool {
	return s.Uid == owner && s.Nlink == 1 && s.Mode&unix.S_IFMT == unix.S_IFREG &&
		s.Mode&07777 == 0600 && s.Size > 0 && s.Size <= maxOfficeBytes
}

func readOfficeFile(dir string, owner uint32) ([]byte, bool) {
	d, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, false
	}
	defer unix.Close(d)
	var directory, before, opened unix.Stat_t
	if unix.Fstat(d, &directory) != nil || directory.Uid != owner || directory.Mode&07777 != 0700 {
		return nil, false
	}
	// Never open a known device or FIFO. Check again on the open descriptor
	// in case the collector atomically replaced the file during lookup.
	if unix.Fstatat(d, officeName, &before, unix.AT_SYMLINK_NOFOLLOW) != nil || !validOfficeFile(&before, owner) {
		return nil, false
	}
	fd, err := unix.Openat(d, officeName, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), officeName)
	defer f.Close()
	if unix.Fstat(fd, &opened) != nil || !validOfficeFile(&opened, owner) ||
		opened.Dev != before.Dev || opened.Ino != before.Ino {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxOfficeBytes+1))
	if err != nil || int64(len(data)) != opened.Size {
		return nil, false
	}
	return data, true
}
