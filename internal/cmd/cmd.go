package cmd

import (
	"errors"

	"github.com/alexfalkowski/gocovmerge/v2/internal/cover"
	"github.com/alexfalkowski/gocovmerge/v2/internal/flag"
	"github.com/alexfalkowski/gocovmerge/v2/internal/io"
	"github.com/alexfalkowski/gocovmerge/v2/internal/log"
	"github.com/alexfalkowski/gocovmerge/v2/internal/parser"
	"github.com/alexfalkowski/gocovmerge/v2/internal/path"
)

// Run executes the CLI with args, writing coverage to stdout unless -o is set.
// It returns 0 for success or help and 1 for errors, with diagnostics on stderr.
// Cleanup requested with -delete starts only after the output file is committed.
func Run(stdout, stderr io.Writer, args []string) int {
	logger := log.NewLogger(stderr)

	v, err := flag.Parse(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}

		return 1
	}

	files, err := v.Files()
	if err != nil {
		logger.Error(err.Error())
		return 1
	}

	var inputs path.MergedFiles
	if v.Delete() {
		inputs = make(path.MergedFiles, len(files))
	}

	out := io.Output(v.Out(), stdout)
	if err := cover.Merge(parser.Files(files, inputs), out); err != nil {
		logger.Error(err.Error())
		return 1
	}

	if err := out.Close(); err != nil {
		logger.Error(err.Error())
		return 1
	}

	if v.Delete() {
		if err := inputs.Delete(v.Out()); err != nil {
			logger.Error("output saved but failed to delete inputs", "error", err)
			return 1
		}
	}

	return 0
}
