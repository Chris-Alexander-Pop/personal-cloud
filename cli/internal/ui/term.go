package ui

import "os"

// Interactive reports whether stdout is a terminal, independent of color.
func Interactive() bool {
	return isTerminal(os.Stdout)
}

// Size is the terminal size in columns and rows. Non-terminals get 80×24.
func Size() (cols, rows int) {
	cols, rows = termSize()
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return cols, rows
}
