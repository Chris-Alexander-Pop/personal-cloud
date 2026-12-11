//go:build !unix

package ui

func termSize() (cols, rows int) { return 0, 0 }
