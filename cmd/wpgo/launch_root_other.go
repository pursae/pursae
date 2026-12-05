//go:build !linux

package main

// dropRoot and dropPrivileges only apply to the Linux container image (launch_root_linux.go).
func dropRoot(string) error { return nil }

func dropPrivileges() error { return nil }
