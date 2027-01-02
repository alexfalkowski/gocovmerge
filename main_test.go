package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexfalkowski/gocovmerge/v2/internal/cmd"
	"github.com/alexfalkowski/gocovmerge/v2/internal/test"
	"github.com/stretchr/testify/require"
)

var errWriteFailed = errors.New("write failed")

const (
	deleteFlag          = "-delete"
	failedParseProfiles = "failed to parse profiles"
)

func TestRunScenarios(t *testing.T) {
	for _, tt := range runScenarioCases {
		t.Run(tt.Name, func(t *testing.T) {
			test.RunScenarioCase(t, cmd.Run, tt)
		})
	}
}

func TestMainEntrypoint(t *testing.T) {
	t.Helper()

	if os.Getenv("GO_WANT_MAIN") == "1" {
		os.Args = []string{"gocovmerge", os.Getenv("GO_WANT_MAIN_ARG")}
		main()
		return
	}

	dir := t.TempDir()
	profilePath := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
		test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
	))

	executable, err := os.Executable()
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	cases := []struct {
		name               string
		arg                string
		wantStdout         string
		wantStderrContains []string
		wantExit           int
	}{
		{
			name:       "success",
			arg:        profilePath,
			wantExit:   0,
			wantStdout: test.TextProfile("set", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)),
		},
		{
			name:     "failure",
			arg:      filepath.Join(dir, "missing.out"),
			wantExit: 1,
			wantStderrContains: []string{
				failedParseProfiles,
				"missing.out",
			},
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr := executeMainEntrypoint(t, ctx, executable, tt.arg, tt.wantExit)

			require.Equal(t, tt.wantStdout, stdout.String())
			for _, want := range tt.wantStderrContains {
				require.Contains(t, stderr.String(), want)
			}
			if len(tt.wantStderrContains) == 0 {
				require.Empty(t, stderr.String())
			}
		})
	}
}

func TestMainReportsEarlierErrorWithoutWaitingForNamedPipe(t *testing.T) {
	t.Setenv("GOMAXPROCS", "2")
	dir := t.TempDir()
	test.WriteProfileFile(t, dir, "a.cov", "invalid header\n")
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "b.cov"), 0o600))

	// There is no writer. A speculative open would wait indefinitely.
	executable, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	stdout, stderr := executeMainEntrypoint(t, ctx, executable, "-d="+dir, 1)
	require.Empty(t, stdout.String())
	require.Contains(t, stderr.String(), failedParseProfiles)
	require.Contains(t, stderr.String(), "invalid header")
}

func executeMainEntrypoint(t *testing.T, ctx context.Context, executable, arg string, wantExit int) (bytes.Buffer, bytes.Buffer) {
	t.Helper()

	process := exec.CommandContext(ctx, executable, "-test.run=^TestMainEntrypoint$")
	process.Env = append(os.Environ(),
		"GO_WANT_MAIN=1",
		"GO_WANT_MAIN_ARG="+arg,
	)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	process.Stdout = &stdout
	process.Stderr = &stderr

	err := process.Run()
	if wantExit == 0 {
		require.NoErrorf(t, err, "expected main to succeed with stderr %q", stderr.String())
	} else {
		var exitError *exec.ExitError
		require.ErrorAs(t, err, &exitError)
		require.Equal(t, wantExit, exitError.ExitCode())
	}

	return stdout, stderr
}

var runScenarioCases = []test.RunScenario{
	{
		Name:            "help exits zero",
		Setup:           func(_ *testing.T, _ string) []string { return []string{"-help"} },
		WantExit:        0,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"Usage of gocovmerge:",
			deleteFlag,
		},
		WantStderrExcludes: []string{
			"flag: help requested",
		},
	},
	{
		Name:            "invalid flag writes a single diagnostic",
		Setup:           func(_ *testing.T, _ string) []string { return []string{"-nope"} },
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"Usage of gocovmerge:",
			"flag provided but not defined: -nope",
		},
		WantStderrExcludes: []string{
			"level=ERROR",
		},
		Check: func(t *testing.T, _, _, stderr string) {
			t.Helper()

			require.Equal(t, 1, strings.Count(stderr, "flag provided but not defined: -nope"))
		},
	},
	{
		Name: "delete requires file output",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			input := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			return []string{deleteFlag, input}
		},
		WantExit:           1,
		WantStderrContains: []string{"-delete requires -o"},
		Check: func(t *testing.T, dir, _, _ string) {
			t.Helper()

			require.FileExists(t, filepath.Join(dir, "a.out"))
		},
	},
	{
		Name:            "empty input fails without writing stdout",
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"failed to write profile: empty profiles",
		},
	},
	{
		Name: "missing input files report the first parse error in argument order",
		Setup: func(_ *testing.T, dir string) []string {
			return []string{filepath.Join(dir, "missing.out"), filepath.Join(dir, "another.out")}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			failedParseProfiles,
			"missing.out",
		},
		WantStderrExcludes: []string{"another.out"},
	},
	{
		Name: "invalid directory pattern reports discovery error",
		Setup: func(_ *testing.T, dir string) []string {
			return []string{"-d", dir, "-p", "["}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"error parsing regexp",
		},
	},
	{
		Name: "missing directory reports discovery error",
		Setup: func(_ *testing.T, dir string) []string {
			return []string{"-d", filepath.Join(dir, "missing")}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"missing",
			"no such file or directory",
		},
	},
	{
		Name: "single file merges to stdout",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			file := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{file}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("set", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)),
		WantStderrEmpty: true,
	},
	{
		Name: "set mode merges counts with bitwise or",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 0),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{first, second}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("set", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)),
		WantStderrEmpty: true,
	},
	{
		Name: "merge a pipe between regular profiles",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			reader, writer, err := os.Pipe()
			require.NoError(t, err)
			t.Cleanup(func() {
				require.NoError(t, reader.Close())
			})

			_, err = writer.WriteString(test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 2)))
			require.NoError(t, writer.Close())
			require.NoError(t, err)

			first := test.WriteProfileFile(t, dir, "a.cov", test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)))
			last := test.WriteProfileFile(t, dir, "b.cov", test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 4)))
			return []string{first, fmt.Sprintf("/dev/fd/%d", reader.Fd()), last}
		},
		WantStdout:      test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 7)),
		WantStderrEmpty: true,
	},
	{
		Name: "count mode accepts a sum at the largest representable count",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, math.MaxInt-1),
			))

			return []string{first, second}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, math.MaxInt)),
		WantStderrEmpty: true,
	},
	{
		Name: "atomic mode merges counts by addition",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("atomic",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("atomic",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 2),
			))

			return []string{first, second}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("atomic", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 3)),
		WantStderrEmpty: true,
	},
	{
		Name: "non overlapping blocks are inserted in order",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
				test.TextBlock("foo.go", 3, 1, 3, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("set",
				test.TextBlock("foo.go", 2, 1, 2, 2, 1, 1),
			))

			return []string{first, second}
		},
		WantExit: 0,
		WantStdout: test.TextProfile("set",
			test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			test.TextBlock("foo.go", 2, 1, 2, 2, 1, 1),
			test.TextBlock("foo.go", 3, 1, 3, 2, 1, 1),
		),
		WantStderrEmpty: true,
	},
	{
		Name: "directory input filters files by pattern",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("a.go", 1, 1, 1, 2, 1, 1),
			))
			test.WriteProfileFile(t, dir, "b.out", test.TextProfile("set",
				test.TextBlock("b.go", 2, 1, 2, 2, 1, 1),
			))
			test.WriteTextFile(t, filepath.Join(dir, "ignored.txt"), "not a coverage profile\n")

			return []string{"-d", dir, "-p", `\.out$`}
		},
		WantExit: 0,
		WantStdout: test.TextProfile("set",
			test.TextBlock("a.go", 1, 1, 1, 2, 1, 1),
			test.TextBlock("b.go", 2, 1, 2, 2, 1, 1),
		),
		WantStderrEmpty: true,
	},
	{
		Name: "directory input filters nested files by walked path",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			test.WriteProfileFile(t, filepath.Join(dir, "nested"), "selected.cov", test.TextProfile("set",
				test.TextBlock("nested.go", 1, 1, 1, 2, 1, 1),
			))
			test.WriteProfileFile(t, dir, "ignored.cov", test.TextProfile("set",
				test.TextBlock("ignored.go", 2, 1, 2, 2, 1, 1),
			))

			return []string{"-d", dir, "-p", `nested[/\\].*\.cov$`}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("set", test.TextBlock("nested.go", 1, 1, 1, 2, 1, 1)),
		WantStderrEmpty: true,
	},
	{
		Name: "directory input ignores positional args",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("dir.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{"-d", dir, filepath.Join(dir, "missing.out")}
		},
		WantExit:        0,
		WantStdout:      test.TextProfile("set", test.TextBlock("dir.go", 1, 1, 1, 2, 1, 1)),
		WantStderrEmpty: true,
	},
	{
		Name: "mixed modes fail during merge",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("atomic",
				test.TextBlock("bar.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{first, second}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"failed to add profile: invalid profiles merge with different modes",
		},
	},
	{
		Name: "overlapping blocks fail during merge",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 5, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 4, 1, 10, 1, 1),
			))

			return []string{first, second}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"failed to add profile",
			"overlap before",
		},
	},
	{
		Name: "same block with different numstmt fails during merge",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 2, 1),
			))

			return []string{first, second}
		},
		WantExit:        1,
		WantStdout:      "",
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"failed to add profile",
			"inconsistent NumStmt",
		},
	},
	{
		Name: "stdout write failure is reported",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			file := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{file}
		},
		Stdout:          test.FailingWriter{Err: errWriteFailed},
		WantExit:        1,
		SkipStdoutCheck: true,
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"failed to write profile",
			errWriteFailed.Error(),
		},
	},
}

func TestRunFileOutputScenarios(t *testing.T) {
	for _, tt := range fileOutputScenarioCases {
		t.Run(tt.Name, func(t *testing.T) {
			test.RunFileOutputScenarioCase(t, cmd.Run, tt)
		})
	}
}

var fileOutputScenarioCases = []test.FileOutputScenario{
	{
		Name: "delete removes only contributing regular files in the selected directory",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			profile := test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1))
			test.WriteProfileFile(t, dir, "a.out", profile)
			test.WriteProfileFile(t, filepath.Join(dir, "nested"), "b.out", profile)
			test.WriteProfileFile(t, dir, "empty.out", "")
			test.WriteProfileFile(t, dir, "header.out", "mode: count\n")
			other := test.WriteProfileFile(t, dir, "other.cov", profile)
			require.NoError(t, os.Symlink(other, filepath.Join(dir, "link.out")))
			out := test.WriteProfileFile(t, dir, "merged.out", "previous result\n")
			alias := filepath.Join(dir, "previous.out")
			require.NoError(t, os.Link(out, alias))
			require.NoError(t, os.Symlink(alias, filepath.Join(dir, "previous-link.out")))

			return []string{deleteFlag, "-d", dir, "-p", `\.out$`, "-o", out, other}
		},
		WantStderrEmpty: true,
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)
			got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
			require.NoError(t, err)
			require.Equal(t, test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 3)), string(got))
			require.NoFileExists(t, filepath.Join(dir, "a.out"))
			require.NoFileExists(t, filepath.Join(dir, "nested", "b.out"))
			for _, name := range []string{"other.cov", "link.out", "empty.out", "header.out", "previous.out", "previous-link.out"} {
				require.FileExists(t, filepath.Join(dir, name))
			}
		},
	},
	{
		Name: "partial cleanup failure leaves the complete output and reports the remaining input",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			if os.Geteuid() <= 0 {
				t.Skip("requires unprivileged Unix directory permissions")
			}

			locked := filepath.Join(dir, "locked")
			test.WriteProfileFile(t, dir, "a.cov", test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 4)))
			test.WriteProfileFile(t, locked, "b.cov", test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 5)))
			require.NoError(t, os.Chmod(locked, 0o500))
			t.Cleanup(func() {
				require.NoError(t, os.Chmod(locked, 0o700))
			})

			return []string{deleteFlag, "-d", dir, "-o", filepath.Join(dir, "final.cov")}
		},
		WantExit:           1,
		WantStderrContains: []string{"output saved but failed to delete inputs", "b.cov"},
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)
			got, err := os.ReadFile(filepath.Join(dir, "final.cov"))
			require.NoError(t, err)
			require.Equal(t, test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 9)), string(got))
			require.NoFileExists(t, filepath.Join(dir, "a.cov"))
			require.FileExists(t, filepath.Join(dir, "locked", "b.cov"))
		},
	},
	{
		Name: "delete preserves an in-place output and counts repeated inputs",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			t.Chdir(dir)
			profile := test.TextProfile("atomic", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1))
			out := test.WriteProfileFile(t, dir, "merged.out", profile)
			input := test.WriteProfileFile(t, dir, "a.out", profile)

			return []string{deleteFlag, "-o", "merged.out", out, input, input, "a.out"}
		},
		WantStderrEmpty: true,
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)
			got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
			require.NoError(t, err)
			require.Equal(t, test.TextProfile("atomic", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 4)), string(got))
			require.NoFileExists(t, filepath.Join(dir, "a.out"))
		},
	},
	{
		Name: "delete preserves inputs and reports an earlier merge error before a later parse error",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			block := test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)
			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count", block))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("atomic", block))
			out := test.WriteProfileFile(t, dir, "merged.out", "previous result\n")

			return []string{deleteFlag, "-o", out, first, second, filepath.Join(dir, "missing.out")}
		},
		WantExit:           1,
		WantStderrContains: []string{"failed to add profile: invalid profiles merge with different modes"},
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)
			require.FileExists(t, filepath.Join(dir, "a.out"))
			require.FileExists(t, filepath.Join(dir, "b.out"))
			got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
			require.NoError(t, err)
			require.Equal(t, "previous result\n", string(got))
		},
	},
	{
		Name: "parse errors do not truncate the output file",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			out := filepath.Join(dir, "merged.out")
			test.WriteTextFile(t, out, "previous data\n")

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)))
			return []string{deleteFlag, "-o", out, first, filepath.Join(dir, "missing.out")}
		},
		WantExit:        1,
		WantStderrEmpty: false,
		WantStderrContains: []string{
			failedParseProfiles,
		},
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)

			got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
			require.NoError(t, err)
			require.Equal(t, "previous data\n", string(got))
			require.FileExists(t, filepath.Join(dir, "a.out"))
		},
	},
	{
		Name: "the same path can be used as both input and output",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			cover := test.WriteProfileFile(t, dir, "cover.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{"-o", cover, cover}
		},
		WantExit:        0,
		WantStderrEmpty: true,
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)

			got, err := os.ReadFile(filepath.Join(dir, "cover.out"))
			require.NoError(t, err)

			want := test.TextProfile("set", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1))
			require.Equal(t, want, string(got))
		},
	},
	{
		Name: "successful file output is committed on close",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			first := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))
			second := test.WriteProfileFile(t, dir, "b.out", test.TextProfile("count",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 2),
			))

			return []string{"-o", filepath.Join(dir, "merged.out"), first, second}
		},
		WantExit:        0,
		WantStderrEmpty: true,
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)

			got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
			require.NoError(t, err)

			want := test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 3))
			require.Equal(t, want, string(got))
		},
	},
	{
		Name: "output close failures are reported after a successful merge",
		Setup: func(t *testing.T, dir string) []string {
			t.Helper()

			input := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("set",
				test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
			))

			return []string{deleteFlag, "-o", filepath.Join(dir, "missing", "merged.out"), input}
		},
		WantExit:        1,
		WantStderrEmpty: false,
		WantStderrContains: []string{
			"no such file or directory",
		},
		Check: func(t *testing.T, dir, stdout, _ string) {
			t.Helper()

			require.Empty(t, stdout)

			_, err := os.Stat(filepath.Join(dir, "missing", "merged.out"))
			require.ErrorIs(t, err, os.ErrNotExist)
			require.FileExists(t, filepath.Join(dir, "a.out"))
		},
	},
}

func TestRunRejectsAmbiguousDirectoriesBeforeCleanup(t *testing.T) {
	for _, tt := range []struct {
		name   string
		root   string
		output string
	}{
		{name: "input directory", root: "latest/../coverage", output: "run/coverage/final.cov"},
		{name: "output directory", root: "run/coverage", output: "latest/../coverage/final.cov"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			require.NoError(t, os.MkdirAll("run/work", 0o755))
			require.NoError(t, os.Symlink("run/work", "latest"))
			profile := test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1))
			selected := test.WriteProfileFile(t, "run/coverage", "shard.cov", profile)
			outside := test.WriteProfileFile(t, "coverage", "shard.cov", profile)
			output := test.WriteProfileFile(t, "run/coverage", "final.cov", profile)
			other := test.WriteProfileFile(t, "coverage", "final.cov", profile)

			args := []string{deleteFlag, "-d", tt.root, "-o", tt.output}
			code, stdout, stderr := test.ExecuteRun(t, cmd.Run, args, nil)
			require.Equal(t, 1, code, "stderr: %s", stderr)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "ambiguous directory")
			for _, name := range []string{selected, outside, output, other} {
				got, err := os.ReadFile(name)
				require.NoError(t, err)
				require.Equal(t, profile, string(got), name)
			}
		})
	}
}

func TestRunPreservesFilesOnCountOverflow(t *testing.T) {
	maximum := test.TextBlock("foo.go", 1, 1, 1, 2, 1, math.MaxInt)
	one := test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1)
	for _, tt := range []struct {
		name   string
		inputs []string
	}{
		{name: "across files", inputs: []string{test.TextProfile("count", maximum), test.TextProfile("count", one)}},
		{name: "within a file", inputs: []string{test.TextProfile("atomic", maximum, one)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			output := test.WriteProfileFile(t, dir, "merged.out", "previous result\n")
			var inputs []string
			for i, data := range tt.inputs {
				inputs = append(inputs, test.WriteProfileFile(t, dir, strconv.Itoa(i)+".cov", data))
			}

			args := append([]string{deleteFlag, "-o", output}, inputs...)
			code, stdout, stderr := test.ExecuteRun(t, cmd.Run, args, nil)
			require.Equal(t, 1, code, "stderr: %s", stderr)
			require.Empty(t, stdout)
			require.Contains(t, stderr, "count overflow")
			got, err := os.ReadFile(output)
			require.NoError(t, err)
			require.Equal(t, "previous result\n", string(got))
			for _, input := range inputs {
				require.FileExists(t, input)
			}
		})
	}
}

func TestRunMergesManyProfiles(t *testing.T) {
	dir := t.TempDir()
	for i := range 35 {
		test.WriteProfileFile(t, dir, strconv.Itoa(i)+".cov", test.TextProfile("count",
			test.TextBlock("z.go", 2, 1, 2, 2, 1, 1),
			test.TextBlock("a.go", 1, 1, 1, 2, 1, i),
		))
	}

	code, stdout, stderr := test.ExecuteRun(t, cmd.Run, []string{"-d", dir}, nil)
	require.Empty(t, stderr)
	require.Zero(t, code)
	require.Equal(t, test.TextProfile("count",
		test.TextBlock("a.go", 1, 1, 1, 2, 1, 595),
		test.TextBlock("z.go", 2, 1, 2, 2, 1, 35),
	), stdout)
}

func TestRunDirectoryInputExcludesExistingOutputFile(t *testing.T) {
	dir := t.TempDir()
	input := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count",
		test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
	))
	output := filepath.Join(dir, "merged.out")

	for i := range 2 {
		exitCode, stdout, stderr := test.ExecuteRun(t, cmd.Run, []string{"-d", dir, "-o", output}, nil)
		require.Equalf(t, 0, exitCode, "run %d stderr: %q", i+1, stderr)
		require.Emptyf(t, stdout, "run %d expected file output to keep stdout empty", i+1)
	}

	got, err := os.ReadFile(output)
	require.NoError(t, err)

	want, err := os.ReadFile(input)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

func TestRunDirectoryInputExcludesRelativeOutputFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	input := test.WriteProfileFile(t, dir, "a.out", test.TextProfile("count",
		test.TextBlock("foo.go", 1, 1, 1, 2, 1, 1),
	))

	for i := range 2 {
		exitCode, stdout, stderr := test.ExecuteRun(t, cmd.Run, []string{"-d", dir, "-o", "merged.out"}, nil)
		require.Equalf(t, 0, exitCode, "run %d stderr: %q", i+1, stderr)
		require.Emptyf(t, stdout, "run %d expected file output to keep stdout empty", i+1)
	}

	got, err := os.ReadFile(filepath.Join(dir, "merged.out"))
	require.NoError(t, err)

	want, err := os.ReadFile(input)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

func TestRunExcludesParentOutputFromSymlinkedWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "run", "work")
	link := filepath.Join(dir, "latest")
	require.NoError(t, os.MkdirAll(work, 0o755))
	require.NoError(t, os.Symlink(work, link))
	t.Chdir(link)

	root := filepath.Join(dir, "run", "coverage")
	profile := test.TextProfile("count", test.TextBlock("foo.go", 1, 1, 1, 2, 1, 4))
	input := test.WriteProfileFile(t, root, "shard.cov", profile)
	output := test.WriteProfileFile(t, root, "final.cov", profile)

	args := []string{deleteFlag, "-d", root, "-o", "../coverage/final.cov"}
	code, stdout, stderr := test.ExecuteRun(t, cmd.Run, args, nil)
	require.Empty(t, stderr)
	require.Zero(t, code)
	require.Empty(t, stdout)
	got, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Equal(t, profile, string(got))
	require.NoFileExists(t, input)
}
