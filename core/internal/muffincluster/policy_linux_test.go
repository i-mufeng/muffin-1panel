package muffincluster

import (
	"os"
	"syscall"
	"testing"
)

type fakeInfo struct {
	os.FileInfo
	uid  uint32
	mode os.FileMode
}

func (f fakeInfo) Sys() any          { return &syscall.Stat_t{Uid: f.uid} }
func (f fakeInfo) Mode() os.FileMode { return f.mode }

func TestPolicyOwnership(t *testing.T) {
	if !trusted(fakeInfo{uid: 0, mode: 0600}) || trusted(fakeInfo{uid: 1000, mode: 0600}) || trusted(fakeInfo{uid: 0, mode: 0620}) || trusted(fakeInfo{uid: 0, mode: 0602}) {
		t.Fatal("ownership or write permissions not enforced")
	}
}
