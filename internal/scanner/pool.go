package scanner

import (
	"context"
	"fmt"
	"runtime"
	"sync"
)

// maxWorkers limits how many folders are checked at once on a large machine.
const maxWorkers = 8

// workers is the number of folders to check at once on this machine.
func workers() int {
	return min(maxWorkers, runtime.NumCPU())
}

// checkAll gives every folder its verdict, checking at most limit folders at
// once; limit must be at least 1. The folders keep their order. One whose check
// fails is left out and becomes a Problem. It fails only if ctx is cancelled,
// and returns after every check it started has ended.
func checkAll(ctx context.Context, checker Checker, folders []Folder, limit int) ([]Folder, []Problem, error) {
	// Each worker writes only the elements of the folders it is given.
	verdicts := make([]Verdict, len(folders))
	failures := make([]error, len(folders))
	jobs := make(chan int)

	var wg sync.WaitGroup

	for range min(limit, len(folders)) {
		wg.Go(func() {
			for index := range jobs {
				// After a cancellation the remaining jobs are only drained.
				if ctx.Err() == nil {
					verdicts[index], failures[index] = checker.Check(ctx, folders[index])
				}
			}
		})
	}

	for index := range folders {
		jobs <- index
	}

	close(jobs)
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	var (
		checked  []Folder
		problems []Problem
	)

	for index, folder := range folders {
		if err := failures[index]; err != nil {
			problems = append(problems, Problem{Path: folder.Path, Err: fmt.Errorf("checking folder: %w", err)})

			continue
		}

		verdict := verdicts[index]
		folder.Status, folder.Reason = verdict.Status, verdict.Reason
		folder.Size, folder.LastChanged = verdict.Size, verdict.LastChanged
		checked = append(checked, folder)
	}

	return checked, problems, nil
}
