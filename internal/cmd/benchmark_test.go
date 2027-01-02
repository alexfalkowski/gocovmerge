package cmd_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexfalkowski/gocovmerge/v2/internal/cmd"
	"github.com/alexfalkowski/gocovmerge/v2/internal/test"
	"github.com/stretchr/testify/require"
)

func BenchmarkRun(b *testing.B) {
	const (
		sources = 128
		lines   = 30
	)

	blocks := make([]string, 0, sources*lines)
	for i := range sources {
		name := fmt.Sprintf("example.org/service/internal/pkg%d/source.go", i)
		for line := 1; line <= lines; line++ {
			blocks = append(blocks, test.TextBlock(name, line, 1, line, 10, 1, 1))
		}
	}

	data := []byte(test.TextProfile("atomic", blocks...))
	dir := b.TempDir()
	files := make([]string, 256)
	for i := range files {
		files[i] = filepath.Join(dir, fmt.Sprintf("%d.cov", i))
		require.NoError(b, os.WriteFile(files[i], data, 0o600))
	}

	for _, n := range []int{1, 16, len(files)} {
		b.Run(fmt.Sprintf("%d-files", n), func(b *testing.B) {
			var stderr bytes.Buffer
			b.SetBytes(int64(n * len(data)))
			for b.Loop() {
				if code := cmd.Run(io.Discard, &stderr, files[:n]); code != 0 {
					b.Fatalf("merge exited with status %d: %s", code, stderr.String())
				}
			}
		})
	}
}
