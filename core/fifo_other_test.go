//go:build !unix

package core

func mkfifo(string) error { return nil }
