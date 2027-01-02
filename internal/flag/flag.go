package flag

import (
	"errors"
	"flag"
	"io"

	"github.com/alexfalkowski/gocovmerge/v2/internal/path"
)

// ErrHelp indicates that help was requested and usage was written to the flag
// output.
var ErrHelp = flag.ErrHelp

// Parse parses args and returns the resulting Values.
//
// Supported flags:
//   - `-o`: output file path (if empty, stdout is used)
//   - `-d`: directory containing coverage profiles (if empty, positional args are used)
//   - `-p`: regexp pattern to filter files when `-d` is set (if empty, all files are included)
//   - `-delete`: remove merged inputs after saving the output file (requires `-o`)
//
// Any remaining positional arguments after flags are retained for explicit-file
// mode; Values.Files ignores them when `-d` is set. When output is non-nil,
// flag usage and parse errors are written there. When output is nil, the flag
// package's default stderr output is used; pass io.Discard to suppress flag
// output.
func Parse(args []string, output io.Writer) (*Values, error) {
	set := flag.NewFlagSet("gocovmerge", flag.ContinueOnError)
	if output != nil {
		set.SetOutput(output)
	}

	out := set.String("o", "", "output file (if missing stdout)")
	dir := set.String("d", "", "directory of files (if missing paths passed in)")
	pattern := set.String("p", "", "regexp pattern to filter directory (if missing all files)")
	remove := set.Bool("delete", false, "delete merged input files after saving the output (requires -o)")

	if err := set.Parse(args); err != nil {
		return nil, err
	}

	return &Values{out: *out, dir: *dir, pattern: *pattern, args: set.Args(), remove: *remove}, nil
}

// Values holds the parsed command-line configuration returned by Parse.
type Values struct {
	out     string
	dir     string
	pattern string
	args    []string
	remove  bool
}

// Delete reports whether to delete merged input files after committing the output.
func (v *Values) Delete() bool {
	return v.remove
}

// Out returns the output file path provided via `-o`.
//
// If empty, the caller should write the merged profile to stdout.
func (v *Values) Out() string {
	return v.out
}

// Files returns the coverage profile file paths to merge.
//
// If `-d` was provided, it walks that directory recursively and returns all
// matching files; if `-p` is non-empty it is treated as a regexp filter. When
// `-o` points inside that directory, the output path is excluded from the
// returned inputs so rerunning the same command does not merge the previous
// output back into the inputs. Otherwise, Files returns the remaining
// positional arguments unchanged. It rejects -delete without -o.
func (v *Values) Files() ([]string, error) {
	if v.remove && v.out == "" {
		return nil, errors.New("-delete requires -o")
	}

	if len(v.dir) > 0 {
		return path.Files(v.dir, v.pattern, v.out)
	}
	return v.args, nil
}
