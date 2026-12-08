package gitscan

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiff(t *testing.T) {
	dir, _ := repo(t)
	write(t, dir, "clean.txt", "c\n", t0)
	run(t, dir, "add", "clean.txt")
	commit(t, dir)
	write(t, dir, "a.txt", "1\nTWO\n3\n", t0) // committed as "1\n2\n3\n"
	write(t, dir, "new.txt", "x\n", t0)

	tests := []struct {
		name string
		file string
		want []string // lines the diff must contain; nil for no diff
	}{
		{"tracked, changed", "a.txt", []string{"-2", "+TWO"}},
		{"untracked: all added", "new.txt", []string{"+x"}},
		{"tracked, unchanged", "clean.txt", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Diff(context.Background(), dir, filepath.Join(dir, tt.file))
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == nil && got != "" {
				t.Errorf("diff = %q, want none", got)
			}
			for _, l := range tt.want {
				if !strings.Contains(got, "\n"+l+"\n") {
					t.Errorf("diff lacks %q:\n%s", l, got)
				}
			}
		})
	}
}
