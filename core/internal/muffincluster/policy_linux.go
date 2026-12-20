package muffincluster

import (
	"io"
	"os"
	"syscall"
)

func trusted(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && info.Mode().Perm()&0022 == 0
}

func systemPolicy() (policy, bool) {
	const dir = "/etc/muffin-panel"
	before, err := os.Lstat(dir)
	if err != nil || !before.IsDir() || !trusted(before) {
		return policy{}, false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return policy{}, false
	}
	defer root.Close()
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(before, current) || !trusted(current) {
		return policy{}, false
	}
	f, err := root.OpenFile("actions.json", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return policy{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !trusted(info) || info.Size() > maxPolicySize {
		return policy{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPolicySize+1))
	if err != nil {
		return policy{}, false
	}
	return loadPolicy(data)
}
