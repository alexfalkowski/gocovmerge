# Accepted design for the CLI

Part of the [accepted-design index](../accepted-design.md).

## Input selection and output exclusion

Directory mode (`-d`) takes precedence over positional paths. It discovers
files recursively and uses `-p`, when supplied, as a Go regular expression
against each walked path. Callers use that filter to keep unrelated files out
of the merge.

With `-d` and `-o`, discovery compares existing file identities to keep reruns from consuming the previous result through a relative path, case variant, symlink or hard link. Look up the original path first because resolving `..` from a symlinked working directory can produce a different absolute path. For a missing path, discovery uses the absolute path and resolves symlinks in its parent when possible. Other resolution errors abort discovery because skipping a file could silently produce incomplete coverage.

Output exclusion applies to the file present during discovery. After replacement, symlinks to the output path follow the new file. Hard links to the previous result can become inputs on the next run.

Directory discovery rejects input and output directories whose cleaned path identifies a different directory. For example, removing a symlink followed by `..` can redirect a walk to unrelated files. Rejecting these paths protects the original file selection and prevents cleanup outside the requested directory.

[Flag handling](../../../internal/flag/flag.go) ·
[Path discovery and exclusion](../../../internal/path/path.go) ·
[Path tests](../../../internal/path/path_test.go) ·
[CLI tests](../../../main_test.go)

## Optional input cleanup

By default callers retain all inputs. With `-delete`, callers must specify `-o` because only a successful file commit gives the CLI a safe point to start cleanup. A successful write to stdout cannot confirm that the receiving process saved the result.

Remove only selected regular files that contributed coverage blocks. Keep the committed output even when a positional input names it. Skip symlinks and check the input identity, size and modification time before removal. Callers must keep the working directory stable during the merge. After a cleanup error, keep the complete result and remove remaining inputs separately. A retry with only the surviving inputs can overwrite the result with partial coverage.

[CLI orchestration](../../../internal/cmd/cmd.go) ·
[Input tracking](../../../internal/parser/parser.go) ·
[Input cleanup](../../../internal/path/path.go)

## Output and diagnostics

Stdout carries merged coverage data. Stderr carries diagnostics and flag usage.
Help exits successfully. Flag parse and runtime errors exit with status `1`.

File output (`-o`) buffers the merged profile until the merge succeeds. The
writer then stages the data in a temporary file in the existing destination
directory and renames it over the destination. Staging protects an existing
result from truncation or partial writes during a failed merge or write. In
positional mode, callers can use an input path as the output path because the
merge finishes reading the inputs before file replacement.

[CLI entry point](../../../main.go) ·
[CLI orchestration](../../../internal/cmd/cmd.go) ·
[File writer](../../../internal/io/io.go) ·
[File writer tests](../../../internal/io/io_test.go) ·
[CLI tests](../../../main_test.go)
