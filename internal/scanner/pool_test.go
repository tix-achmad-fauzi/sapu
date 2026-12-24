package scanner

import (
	"context"
	"io/fs"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkFunc is a Checker made of a function.
type checkFunc func(ctx context.Context, f Folder) (Verdict, error)

func (c checkFunc) Check(ctx context.Context, f Folder) (Verdict, error) {
	return c(ctx, f)
}

// numbered returns folders named after their position.
func numbered(count int) []Folder {
	var folders []Folder
	for i := range count {
		folders = append(folders, Folder{Path: strconv.Itoa(i)})
	}

	return folders
}

// running counts the checks in progress and remembers the highest count.
type running struct {
	mu                 sync.Mutex
	now, peak, started int
}

func (r *running) start() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.now++
	r.started++
	r.peak = max(r.peak, r.now)
}

func (r *running) end() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.now--
}

func TestWorkers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, min(8, runtime.NumCPU()), workers())
}

// The tests of checkAll run in a synctest bubble, which fails if a goroutine
// is still blocked when the test ends.
func TestCheckAll_limit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		folders  int
		limit    int
		wantPeak int
	}{
		{name: "no folders", folders: 0, limit: 4, wantPeak: 0},
		{name: "fewer folders than workers", folders: 2, limit: 8, wantPeak: 2},
		{name: "one worker", folders: 5, limit: 1, wantPeak: 1},
		{name: "more folders than workers", folders: 20, limit: 3, wantPeak: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				var count running

				checker := checkFunc(func(_ context.Context, f Folder) (Verdict, error) {
					count.start()
					defer count.end()

					// Later folders finish sooner, so the order of completion
					// differs from the order of the folders.
					index, err := strconv.Atoi(f.Path)
					time.Sleep(time.Duration(tt.folders-index) * time.Second)

					return Verdict{Status: StatusEligible, Size: int64(index)}, err
				})

				checked, problems, err := checkAll(t.Context(), checker, numbered(tt.folders), tt.limit)

				require.NoError(t, err)
				assert.Empty(t, problems)
				assert.Equal(t, tt.wantPeak, count.peak)
				assert.Equal(t, tt.folders, count.started)
				require.Len(t, checked, tt.folders)

				for i, folder := range checked {
					assert.Equal(t, strconv.Itoa(i), folder.Path)
					assert.Equal(t, int64(i), folder.Size)
				}
			})
		})
	}
}

func TestCheckAll_verdict(t *testing.T) {
	t.Parallel()

	changed := time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC)
	reason := Reason{Code: ReasonTracked, Message: "contains files tracked by Git"}
	folder := Folder{
		Path:        "/p/target",
		Module:      "/p",
		Types:       []string{"rust"},
		Kind:        KindBuild,
		RequiresGit: true,
	}

	checker := checkFunc(func(_ context.Context, f Folder) (Verdict, error) {
		assert.Equal(t, folder, f)

		return Verdict{Status: StatusSkipped, Reason: reason, Size: 12, LastChanged: changed}, nil
	})
	folders := []Folder{folder}

	checked, problems, err := checkAll(t.Context(), checker, folders, 1)

	require.NoError(t, err)
	assert.Empty(t, problems)

	want := folder
	want.Status, want.Reason, want.Size, want.LastChanged = StatusSkipped, reason, 12, changed
	assert.Equal(t, []Folder{want}, checked)
	assert.Equal(t, []Folder{folder}, folders, "the folders passed in are not changed")
}

func TestCheckAll_failures(t *testing.T) {
	t.Parallel()

	checker := checkFunc(func(_ context.Context, f Folder) (Verdict, error) {
		if f.Path == "1" || f.Path == "3" {
			// A verdict that comes with an error is not used.
			return Verdict{Status: StatusEligible}, fs.ErrNotExist
		}

		return Verdict{Status: StatusEligible}, nil
	})

	checked, problems, err := checkAll(t.Context(), checker, numbered(5), 2)

	require.NoError(t, err)
	require.Len(t, checked, 3)
	assert.Equal(t, []string{"0", "2", "4"}, []string{checked[0].Path, checked[1].Path, checked[2].Path})
	require.Len(t, problems, 2)
	assert.Equal(t, "1", problems[0].Path)
	assert.Equal(t, "3", problems[1].Path)

	for _, problem := range problems {
		require.ErrorIs(t, problem.Err, fs.ErrNotExist)
		require.ErrorContains(t, problem.Err, "checking folder")
	}
}

func TestCheckAll_cancelled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// before cancels before any check, rather than during the first ones.
		before bool
		// obeys makes the checker fail with the context's error.
		obeys bool
		want  int
	}{
		{name: "before the checks", before: true, want: 0},
		{name: "during the checks", obeys: true, want: 3},
		{name: "a checker that answers anyway", want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				if tt.before {
					cancel()
				}

				var count running

				checker := checkFunc(func(ctx context.Context, _ Folder) (Verdict, error) {
					count.start()
					defer count.end()

					<-ctx.Done()

					if tt.obeys {
						return Verdict{}, ctx.Err()
					}

					return Verdict{Status: StatusEligible}, nil
				})

				var (
					checked  []Folder
					problems []Problem
					err      error
				)

				done := make(chan struct{})
				go func() {
					defer close(done)

					checked, problems, err = checkAll(ctx, checker, numbered(20), 3)
				}()

				// Every worker is now held in a check.
				synctest.Wait()
				cancel()
				<-done

				require.ErrorIs(t, err, context.Canceled)
				assert.Empty(t, checked)
				assert.Empty(t, problems)
				assert.Equal(t, tt.want, count.started, "checks started")
				assert.Zero(t, count.now, "checks still running")
			})
		})
	}
}
