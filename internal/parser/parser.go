package parser

import (
	"iter"
	"os"
	"runtime"
	"sync"

	"github.com/alexfalkowski/gocovmerge/v2/internal/cover"
	"github.com/alexfalkowski/gocovmerge/v2/internal/path"
)

// Limit the number of complete, unmerged profiles held in memory on large hosts.
const maxParsers = 4

// Files yields each file's profiles in order and stops at the first parse
// error. It reads regular files in bounded batches and opens other inputs
// individually after the caller has consumed all earlier profiles.
//
// If inputs is non-nil, Files records regular files whose profiles were consumed
// for cleanup after a successful merge and output commit.
func Files(files []string, inputs path.MergedFiles) iter.Seq2[*cover.Profile, error] {
	p := parser{trackInputs: inputs != nil}

	return func(yield func(*cover.Profile, error) bool) {
		workers := min(runtime.GOMAXPROCS(0), maxParsers)
		for remaining := files; len(remaining) > 0; {
			batch := nextBatch(remaining, workers)
			for i, file := range p.parseBatch(batch) {
				if file.err != nil {
					yield(nil, file.err)
					return
				}

				for _, profile := range file.profiles {
					if !yield(profile, nil) {
						return
					}
				}

				if file.info != nil && file.info.Mode().IsRegular() && len(file.profiles) > 0 {
					inputs[batch[i]] = file.info
				}
			}
			remaining = remaining[len(batch):]
		}
	}
}

type parser struct {
	trackInputs bool
}

type parsedFile struct {
	err      error
	info     os.FileInfo
	profiles []*cover.Profile
}

func (p parser) parseBatch(files []string) []parsedFile {
	parsed := make([]parsedFile, len(files))
	var group sync.WaitGroup
	for i := 1; i < len(files); i++ {
		group.Go(func() { parsed[i] = p.parseFile(files[i]) })
	}

	parsed[0] = p.parseFile(files[0])
	group.Wait()
	return parsed
}

func (p parser) parseFile(name string) parsedFile {
	file, err := os.Open(name)
	if err != nil {
		return parsedFile{err: err}
	}
	defer file.Close()

	var parsed parsedFile
	if p.trackInputs {
		parsed.info, parsed.err = file.Stat()
		if parsed.err != nil {
			return parsed
		}
	}

	parsed.profiles, parsed.err = cover.ParseProfiles(file)
	return parsed
}

func nextBatch(files []string, workers int) []string {
	batch := files[:min(workers, len(files))]
	if len(batch) == 1 {
		return batch
	}

	// Opening a pipe can block before we report an earlier error. Finish
	// preceding files first, then open the unknown or nonregular input alone.
	for i, name := range batch {
		info, err := os.Stat(name)
		if err != nil || !info.Mode().IsRegular() {
			return batch[:max(1, i)]
		}
	}

	return batch
}
