package main

import "testing"

func TestSetRowPadsAndCuts(t *testing.T) {
	grid := newGrid()
	tests := []struct{ in, want string }{
		{"", ""},
		{"short", "short"},
		{"wide: 你好", "wide: 你好"},
		{string(make([]rune, cols+10)), string(make([]rune, cols))},
	}
	for _, tt := range tests {
		setRow(grid, 1, tt.in)
		got := []rune(string(grid[1]))
		if len(got) != cols {
			t.Fatalf("setRow(%q): row has %d runes, want %d", tt.in, len(got), cols)
		}
		if string(got[:len([]rune(tt.want))]) != tt.want {
			t.Errorf("setRow(%q) = %q, want prefix %q", tt.in, string(got), tt.want)
		}
	}
}
