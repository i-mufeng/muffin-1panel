//go:build !linux

package muffincluster

// Only Linux supports this collector's root-owned file contract.
func readOfficeFile(string, uint32) ([]byte, bool) { return nil, false }
