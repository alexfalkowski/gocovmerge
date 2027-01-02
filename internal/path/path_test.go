package path_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexfalkowski/gocovmerge/v2/internal/path"
	"github.com/stretchr/testify/require"
)

func TestFilesFiltersNestedFilesByWalkedPath(t *testing.T) {
	dir := t.TempDir()
	selected := writeTextFile(t, filepath.Join(dir, "nested", "selected.cov"))
	writeTextFile(t, filepath.Join(dir, "ignored.cov"))

	files, err := path.Files(dir, `nested[/\\].*\.cov$`, "")
	require.NoError(t, err)
	require.Equal(t, []string{selected}, files)
}

func TestFilesExcludesRelativeOutputAcrossSymlinkedPaths(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	linkDir := filepath.Join(base, "link")
	require.NoError(t, os.Mkdir(realDir, 0o755))
	require.NoError(t, os.Symlink(realDir, linkDir))

	input := writeTextFile(t, filepath.Join(realDir, "a.out"))
	writeTextFile(t, filepath.Join(realDir, "merged.out"))

	t.Chdir(linkDir)

	files, err := path.Files(realDir, "", "merged.out")
	require.NoError(t, err)
	require.Equal(t, []string{input}, files)
}

func TestFilesAcceptsExcludedPathWithMissingParent(t *testing.T) {
	input := writeTextFile(t, filepath.Join(t.TempDir(), "a.out"))

	files, err := path.Files(filepath.Dir(input), "", filepath.Join(filepath.Dir(input), "missing", "cover.out"))
	require.NoError(t, err)
	require.Equal(t, []string{input}, files)
}

func TestFilesReportsExcludedPathSymlinkLoop(t *testing.T) {
	dir := t.TempDir()
	writeTextFile(t, filepath.Join(dir, "a.cov"))
	loop := filepath.Join(t.TempDir(), "loop")
	require.NoError(t, os.Symlink(loop, loop))

	for _, output := range []string{loop, filepath.Join(loop, "merged.cov")} {
		files, err := path.Files(dir, "", output)
		require.Error(t, err, output)
		require.Nil(t, files)
	}
}

func TestFilesRejectsMissingDirectoryAfterCleaning(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("run/work", 0o755))
	require.NoError(t, os.Mkdir("run/coverage", 0o755))
	require.NoError(t, os.Symlink("run/work", "latest"))
	require.DirExists(t, "latest/../coverage")

	files, err := path.Files("latest/../coverage", "", "")
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Nil(t, files)
}

func TestFilesReportsWalkedPathSymlinkLoop(t *testing.T) {
	dir := t.TempDir()
	loop := filepath.Join(dir, "loop")
	require.NoError(t, os.Symlink(loop, loop))

	files, err := path.Files(dir, "", filepath.Join(dir, "merged.out"))
	require.Error(t, err)
	require.Nil(t, files)
}

func TestFilesReportsInvalidPattern(t *testing.T) {
	files, err := path.Files(t.TempDir(), "[", "")
	require.Error(t, err)
	require.Nil(t, files)
}

func TestDeleteKeepsInputsWhenOutputIsMissing(t *testing.T) {
	dir := t.TempDir()
	input := writeTextFile(t, filepath.Join(dir, "input.cov"))
	original, err := os.Stat(input)
	require.NoError(t, err)
	files := path.MergedFiles{input: original}

	require.ErrorIs(t, files.Delete(filepath.Join(dir, "missing.cov")), os.ErrNotExist)
	require.FileExists(t, input)
}

func TestDeleteStopsWhenInputDirectoryCannotBeResolved(t *testing.T) {
	dir := t.TempDir()
	output := writeTextFile(t, filepath.Join(dir, "final.cov"))
	parent := filepath.Join(dir, "inputs")
	input := writeTextFile(t, filepath.Join(parent, "first.cov"))
	last := writeTextFile(t, filepath.Join(dir, "last.cov"))
	firstInfo, err := os.Stat(input)
	require.NoError(t, err)
	lastInfo, err := os.Stat(last)
	require.NoError(t, err)
	files := path.MergedFiles{input: firstInfo, last: lastInfo}

	moved := filepath.Join(dir, "moved")
	require.NoError(t, os.Rename(parent, moved))
	require.NoError(t, os.Symlink(parent, parent))

	require.ErrorContains(t, files.Delete(output), input)
	require.FileExists(t, filepath.Join(moved, "first.cov"))
	require.FileExists(t, last)
	require.FileExists(t, output)
}

func TestDeletePreservesReplacedInput(t *testing.T) {
	dir := t.TempDir()
	input := writeTextFile(t, filepath.Join(dir, "input.cov"))
	output := writeTextFile(t, filepath.Join(dir, "merged.cov"))
	original, err := os.Stat(input)
	require.NoError(t, err)
	files := path.MergedFiles{input: original}

	replacement := writeTextFile(t, filepath.Join(dir, "replacement.cov"))
	require.NoError(t, os.Chtimes(replacement, original.ModTime(), original.ModTime()))
	require.NoError(t, os.Rename(replacement, input))

	require.ErrorContains(t, files.Delete(output), "input changed during merge")
	require.FileExists(t, input)
	require.FileExists(t, output)
}

func TestDeletePreservesModifiedInput(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
		offset  time.Duration
	}{
		{name: "different size", content: "mode: count\n"},
		{name: "different modification time", content: "mode: set\n", offset: time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			input := writeTextFile(t, filepath.Join(dir, "input.cov"))
			output := writeTextFile(t, filepath.Join(dir, "merged.cov"))
			original, err := os.Stat(input)
			require.NoError(t, err)
			files := path.MergedFiles{input: original}

			require.NoError(t, os.WriteFile(input, []byte(tt.content), 0o600))
			modified := original.ModTime().Add(tt.offset)
			require.NoError(t, os.Chtimes(input, modified, modified))

			require.ErrorContains(t, files.Delete(output), "input changed during merge")
			require.FileExists(t, input)
			require.FileExists(t, output)
		})
	}
}

func writeTextFile(t *testing.T, path string) string {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("mode: set\n"), 0o600))

	return path
}
