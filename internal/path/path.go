package path

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// MergedFiles records the identities of regular files that contributed coverage.
// A nil map disables tracking.
type MergedFiles map[string]fs.FileInfo

// Delete removes recorded inputs after the output has been committed.
// It skips the new output, including aliases, and stops on the first error.
func (files MergedFiles) Delete(output string) error {
	out, err := os.Stat(output)
	if err != nil {
		return err
	}

	for _, name := range slices.Sorted(maps.Keys(files)) {
		original := files[name]
		current, err := os.Lstat(name)
		if os.IsNotExist(err) {
			// Multiple arguments can name the same input.
			continue
		}
		if err != nil {
			return err
		}
		if current.Mode()&fs.ModeSymlink != 0 || os.SameFile(current, out) {
			continue
		}
		if !os.SameFile(original, current) || current.Size() != original.Size() || !current.ModTime().Equal(original.ModTime()) {
			return fmt.Errorf("input changed during merge: %s", name)
		}
		if err := os.Remove(name); err != nil {
			return err
		}
	}

	return nil
}

// Files walks dir recursively and returns file paths that match pattern.
//
// If pattern is non-empty it is treated as a regular expression and matched
// against the walked path. If pattern is empty, all files are returned. If
// exclude is non-empty, that path is skipped from the returned results. The
// exclusion check compares existing file identities, including links.
// Missing paths are resolved through their canonical parent when possible.
// Files rejects directories that change identity when cleaned.
func Files(dir, pattern, exclude string) ([]string, error) {
	re, err := regex(pattern)
	if err != nil {
		return nil, err
	}

	if err := validateDirectory(dir); err != nil {
		return nil, err
	}
	parent, _ := filepath.Split(exclude)
	if err := validateDirectory(parent); err != nil {
		return nil, err
	}

	output, missingOutput, err := resolve(exclude, nil)
	if err != nil {
		return nil, err
	}

	var files []string
	err = filepath.Walk(dir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if info.IsDir() {
			return nil
		}

		if exclude != "" {
			input, missingInput, err := resolve(path, info)
			if err != nil {
				return err
			}

			if os.SameFile(input, output) || (missingOutput != "" && missingInput == missingOutput) {
				return nil
			}
		}

		if re == nil || re.MatchString(path) {
			files = append(files, path)
		}

		return nil
	})

	return files, err
}

// Walk joins child names and Dir chooses the output staging directory using
// cleaned paths. Cleaning a symlink followed by .. can select a different tree.
func validateDirectory(dir string) error {
	clean := filepath.Clean(dir)
	if dir == "" || dir == clean {
		return nil
	}

	original, err := os.Stat(dir)
	if os.IsNotExist(err) {
		// Discovery and output commit report missing directories.
		return nil
	}
	if err != nil {
		return err
	}

	current, err := os.Stat(clean)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return fmt.Errorf("ambiguous directory: %s and %s refer to different locations", dir, clean)
	}

	return nil
}

// Resolve existing files by identity before constructing an absolute path.
// Abs can resolve .. against a symlinked working directory differently from
// Open. Only missing files need a canonical path for comparison.
func resolve(path string, info fs.FileInfo) (fs.FileInfo, string, error) {
	if path == "" || (info != nil && info.Mode()&fs.ModeSymlink == 0) {
		return info, "", nil
	}

	info, err := os.Stat(path)
	if !os.IsNotExist(err) {
		return info, "", err
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}

	dir, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if os.IsNotExist(err) {
		return nil, absolute, nil
	}
	if err != nil {
		return nil, "", err
	}
	return nil, filepath.Join(dir, filepath.Base(absolute)), nil
}

func regex(pattern string) (*regexp.Regexp, error) {
	if len(pattern) > 0 {
		return regexp.Compile(pattern)
	}
	return nil, nil
}
