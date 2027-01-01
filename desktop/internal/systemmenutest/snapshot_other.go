//go:build !darwin || !cgo

package systemmenutest

func LocalizedSnapshot() (string, bool) { return "", false }
