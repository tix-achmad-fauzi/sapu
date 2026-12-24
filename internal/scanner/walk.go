package scanner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// listers is how many folders the walk lists at once. Listing is what the walk
// waits for, and on the machine where it was measured more than this many got in
// each other's way.
const listers = 6

// listing is what one lister found in a folder.
type listing struct {
	dir     string
	entries []fs.DirEntry
	err     error
}

// walk matches the folder at root and every folder below it, except inside
// links, Git's own folders and matched folders, listing up to limit folders at
// once; limit must be at least 1. It fails if root can't be read or ctx is
// cancelled, and returns after every goroutine it started has ended.
//
// The other goroutines only list folders. This one does the matching, and hands
// out a folder only once the folder holding it has been matched, so the result
// does not depend on how they are scheduled.
func (m *matcher) walk(ctx context.Context, root string, limit int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	// The trailing separator makes a root that is a Windows junction, which
	// resolve leaves as it is, be listed as the folder that it leads to.
	entries, err := os.ReadDir(strings.TrimSuffix(root, string(filepath.Separator)) + string(filepath.Separator))
	if err != nil {
		return err
	}

	m.listed[root] = entries

	jobs := make(chan string)
	// One place for each lister. dispatch never hands out more folders than
	// this holds.
	results := make(chan listing, limit)

	var wg sync.WaitGroup

	for range limit {
		wg.Go(func() {
			for dir := range jobs {
				entries, err := os.ReadDir(dir)
				results <- listing{dir: dir, entries: entries, err: err}
			}
		})
	}

	defer wg.Wait()
	defer close(jobs)

	return m.dispatch(ctx, m.pass(root), jobs, results)
}

// dispatch matches the pending folders and those below them, having the listers
// read the ones that have not been listed yet.
func (m *matcher) dispatch(ctx context.Context, pending []string, jobs chan<- string, results <-chan listing) error {
	busy := 0

	for len(pending) > 0 || busy > 0 {
		var (
			send chan<- string
			next string
		)

		// The last folder is taken first, which keeps the list short.
		if len(pending) > 0 {
			next = pending[len(pending)-1]

			// Never more folders are out than results has room for, so a
			// lister can always hand one in and end, even after the walk has
			// stopped listening.
			if busy < cap(results) {
				send = jobs
			}
		}

		// A folder that matching has already listed needs no lister.
		if _, ok := m.listed[next]; ok {
			if err := ctx.Err(); err != nil {
				return err
			}

			pending = append(pending[:len(pending)-1], m.pass(next)...)

			continue
		}

		select {
		case send <- next:
			pending = pending[:len(pending)-1]
			busy++
		case found := <-results:
			busy--

			if err := ctx.Err(); err != nil {
				return err
			}

			m.keep(found.dir, found.entries, found.err)
			pending = append(pending, m.pass(found.dir)...)
		}
	}

	return nil
}

// pass matches the folder at dir and returns the folders in it that the walk
// has to enter.
func (m *matcher) pass(dir string) []string {
	entries := m.read(dir)
	m.matchDir(dir)
	delete(m.listed, dir)

	return m.children(dir, entries)
}

// children returns the folders in dir that are to be walked.
func (m *matcher) children(dir string, entries []fs.DirEntry) []string {
	var children []string

	for _, entry := range entries {
		// A symbolic link or a Windows junction is not a directory here.
		if !entry.IsDir() || entry.Name() == gitDir {
			continue
		}

		if child := filepath.Join(dir, entry.Name()); !m.matched(child) {
			children = append(children, child)
		}
	}

	return children
}
