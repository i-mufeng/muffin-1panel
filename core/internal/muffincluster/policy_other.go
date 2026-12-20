//go:build !linux

package muffincluster

// The root-owned K3s configuration is only supported on Linux.
func systemPolicy() (policy, bool) { return policy{}, false }
