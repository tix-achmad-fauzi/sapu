package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

var scannedAt = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// sample has one folder of each kind and status, and a problem.
func sample() Scan {
	return Scan{
		ScannedAt: scannedAt,
		Root:      "/home/me/projects",
		Types:     []string{"rust", "node"},
		Folders: []scanner.Folder{
			{
				Path:        "/home/me/projects/parser/target",
				Module:      "/home/me/projects/parser",
				Project:     "/home/me/projects",
				Evidence:    "/home/me/projects/parser/Cargo.toml",
				Types:       []string{"rust"},
				Kind:        scanner.KindBuild,
				Size:        3_800_000_000,
				LastChanged: time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC),
				Status:      scanner.StatusEligible,
			},
			{
				Path:        "/home/me/projects/web/node_modules",
				Module:      "/home/me/projects/web",
				Project:     "/home/me/projects/web",
				Evidence:    "/home/me/projects/web/package.json",
				Types:       []string{"node"},
				Kind:        scanner.KindDependency,
				RequiresGit: true,
				Status:      scanner.StatusSkipped,
				Reason:      scanner.Reason{Code: scanner.ReasonTracked, Message: "contains files tracked by Git"},
			},
		},
		Problems: []Problem{{Path: "/home/me/projects/locked", Message: "permission denied"}},
	}
}

const sampleJSON = `{
  "version": 2,
  "scanned_at": "2026-12-24T10:00:00Z",
  "root": "/home/me/projects",
  "types": ["rust", "node"],
  "folders": [
    {
      "path": "/home/me/projects/parser/target",
      "module": "/home/me/projects/parser",
      "project": "/home/me/projects",
      "evidence": "/home/me/projects/parser/Cargo.toml",
      "types": ["rust"],
      "kind": "build",
      "requires_git": false,
      "size": 3800000000,
      "last_changed": "2026-04-20T08:00:00Z",
      "status": "eligible",
      "reason": null
    },
    {
      "path": "/home/me/projects/web/node_modules",
      "module": "/home/me/projects/web",
      "project": "/home/me/projects/web",
      "evidence": "/home/me/projects/web/package.json",
      "types": ["node"],
      "kind": "dependency",
      "requires_git": true,
      "size": 0,
      "last_changed": "0001-01-01T00:00:00Z",
      "status": "skipped",
      "reason": {"code": "tracked", "message": "contains files tracked by Git"}
    }
  ],
  "problems": [
    {"path": "/home/me/projects/locked", "message": "permission denied"}
  ]
}`

// savedFile is where the scan is kept below cacheDir.
func savedFile(cacheDir string) string {
	return filepath.Join(cacheDir, "sapu", "last-scan.json")
}

// write puts content where the saved scan is expected.
func write(t *testing.T, cacheDir, content string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(savedFile(cacheDir)), 0o700))
	require.NoError(t, os.WriteFile(savedFile(cacheDir), []byte(content), 0o600))
}

// assertOnlyScan checks that no temporary file was left behind.
func assertOnlyScan(t *testing.T, cacheDir string) {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(cacheDir, "sapu"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "last-scan.json", entries[0].Name())
}

func TestSave(t *testing.T) {
	t.Parallel()

	t.Run("writes the documented layout", func(t *testing.T) {
		t.Parallel()

		// The cache folder itself may not exist yet.
		cacheDir := filepath.Join(t.TempDir(), "cache")

		require.NoError(t, Save(cacheDir, sample()))

		data, err := os.ReadFile(savedFile(cacheDir))
		require.NoError(t, err)
		assert.JSONEq(t, sampleJSON, string(data))
		assertOnlyScan(t, cacheDir)
	})

	t.Run("writes empty lists, and times in UTC", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		at := scannedAt.In(time.FixedZone("WIB", 7*60*60))

		require.NoError(t, Save(cacheDir, Scan{ScannedAt: at, Root: "/r"}))

		data, err := os.ReadFile(savedFile(cacheDir))
		require.NoError(t, err)
		assert.JSONEq(t,
			`{"version": 2, "scanned_at": "2026-12-24T10:00:00Z", "root": "/r", "types": [], "folders": [], "problems": []}`,
			string(data))
	})

	t.Run("replaces the scan saved before", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		require.NoError(t, Save(cacheDir, sample()))

		next := Scan{ScannedAt: scannedAt.Add(time.Hour), Root: "/other"}
		require.NoError(t, Save(cacheDir, next))

		got, err := Load(cacheDir)
		require.NoError(t, err)
		assert.Equal(t, next, got)
		assertOnlyScan(t, cacheDir)
	})

	t.Run("keeps the folder and file private", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("Windows has no permission bits")
		}

		cacheDir := t.TempDir()
		dir := filepath.Join(cacheDir, "sapu")
		require.NoError(t, os.Mkdir(dir, 0o750))
		require.NoError(t, os.Chmod(dir, 0o755)) //nolint:gosec // the test needs a folder that is too open

		require.NoError(t, Save(cacheDir, sample()))

		info, err := os.Stat(dir)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o700), info.Mode().Perm())

		info, err = os.Stat(savedFile(cacheDir))
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	})
}

func TestSave_refused(t *testing.T) {
	t.Parallel()

	change := func(edit func(*Scan)) Scan {
		scan := sample()
		edit(&scan)

		return scan
	}

	tests := []struct {
		name string
		scan Scan
		want string
	}{
		{name: "no root", scan: change(func(s *Scan) { s.Root = "" }), want: "the scanned folder is missing"},
		{name: "no time", scan: change(func(s *Scan) { s.ScannedAt = time.Time{} }), want: "the time of the scan is missing"},
		{name: "no path", scan: change(func(s *Scan) { s.Folders[0].Path = "" }), want: "no path"},
		{name: "no project", scan: change(func(s *Scan) { s.Folders[0].Project = "" }), want: "no project"},
		{name: "no evidence", scan: change(func(s *Scan) { s.Folders[0].Evidence = "" }), want: "no evidence"},
		{name: "no type", scan: change(func(s *Scan) { s.Folders[0].Types = nil }), want: "no type"},
		{name: "no kind", scan: change(func(s *Scan) { s.Folders[0].Kind = 0 }), want: `unknown kind ""`},
		{name: "no verdict", scan: change(func(s *Scan) { s.Folders[0].Status = "" }), want: "does not fit its reason"},
		{name: "problem without a path", scan: change(func(s *Scan) { s.Problems[0].Path = "" }), want: "a problem has no path"},
		{name: "problem without a message", scan: change(func(s *Scan) { s.Problems[0].Message = "" }), want: "no message"},
		{
			name: "a time that JSON can't hold",
			scan: change(func(s *Scan) { s.Folders[0].LastChanged = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }),
			want: "year outside of range",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cacheDir := t.TempDir()
			require.NoError(t, Save(cacheDir, sample()))

			err := Save(cacheDir, tt.scan)

			require.ErrorContains(t, err, "saving the scan: ")
			require.ErrorContains(t, err, tt.want)

			kept, err := Load(cacheDir)
			require.NoError(t, err)
			assert.Equal(t, sample(), kept)
		})
	}
}

func TestSave_failed(t *testing.T) {
	t.Parallel()

	t.Run("no cache folder", func(t *testing.T) {
		t.Parallel()

		require.ErrorContains(t, Save("", sample()), "saving the scan: no cache folder")
	})

	t.Run("the cache folder is a file", func(t *testing.T) {
		t.Parallel()

		file := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))

		require.ErrorContains(t, Save(file, sample()), "saving the scan: ")
	})

	t.Run("the file can't be replaced", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(savedFile(cacheDir), "occupied"), 0o700))

		require.ErrorContains(t, Save(cacheDir, sample()), "saving the scan: ")
		assertOnlyScan(t, cacheDir)
	})

	t.Run("no temporary file can be made", func(t *testing.T) {
		t.Parallel()

		err := replace(filepath.Join(t.TempDir(), "gone", "last-scan.json"), nil)

		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

// Two runs of sapu can save at the same moment, and each must succeed.
func TestSave_concurrent(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()

	var group sync.WaitGroup

	for range 8 {
		group.Go(func() {
			for range 5 {
				assert.NoError(t, Save(cacheDir, sample()))
			}
		})
	}

	group.Wait()

	_, err := Load(cacheDir)
	require.NoError(t, err)
	assertOnlyScan(t, cacheDir)
}

func TestRetry(t *testing.T) {
	t.Parallel()

	errBusy, errOther := errors.New("busy"), errors.New("other")

	tests := []struct {
		name string
		// failures are returned in turn, and then nil, or the last one for ever.
		failures []error
		forever  bool
		want     error
		calls    int
	}{
		{name: "success at once", calls: 1},
		{name: "success after two tries", failures: []error{errBusy, errBusy}, calls: 3},
		{name: "another error", failures: []error{errOther}, want: errOther, calls: 1},
		{name: "another error after a try", failures: []error{errBusy, errOther}, want: errOther, calls: 2},
		{name: "never", failures: []error{errBusy}, forever: true, want: errBusy},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				start, calls := time.Now(), 0

				err := retry(func() error {
					calls++

					if tt.forever {
						return tt.failures[0]
					}

					if calls <= len(tt.failures) {
						return tt.failures[calls-1]
					}

					return nil
				}, func(err error) bool { return errors.Is(err, errBusy) })

				require.ErrorIs(t, err, tt.want)

				if tt.forever {
					assert.GreaterOrEqual(t, time.Since(start), retryLimit)
					assert.LessOrEqual(t, time.Since(start), retryLimit+retryMaxWait)
				} else {
					assert.Equal(t, tt.calls, calls)
				}
			})
		})
	}
}

func TestInUse(t *testing.T) {
	t.Parallel()

	denied := &os.LinkError{Op: "rename", Err: fs.ErrPermission}
	shared := &os.LinkError{Op: "rename", Err: errSharingViolation}

	assert.True(t, inUse("windows", denied))
	assert.True(t, inUse("windows", shared))
	assert.False(t, inUse("windows", fs.ErrNotExist))
	assert.False(t, inUse("linux", denied))
	assert.False(t, inUse("linux", shared))
}

func TestLoad(t *testing.T) {
	t.Parallel()

	t.Run("returns the saved scan", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		require.NoError(t, Save(cacheDir, sample()))

		got, err := Load(cacheDir)

		require.NoError(t, err)
		assert.Equal(t, sample(), got)
	})

	t.Run("reads the documented layout", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		write(t, cacheDir, sampleJSON)

		got, err := Load(cacheDir)

		require.NoError(t, err)
		assert.Equal(t, sample(), got)
	})

	t.Run("a scan without problems", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		write(t, cacheDir,
			`{"version": 2, "scanned_at": "2026-12-24T10:00:00Z", "root": "/r", "types": [], "folders": [], "problems": []}`)

		got, err := Load(cacheDir)

		require.NoError(t, err)
		assert.Equal(t, Scan{ScannedAt: scannedAt, Root: "/r"}, got)
	})

	t.Run("nothing saved", func(t *testing.T) {
		t.Parallel()

		got, err := Load(t.TempDir())

		require.ErrorIs(t, err, ErrNoScan)
		require.ErrorContains(t, err, "run `sapu scan`")
		assert.Zero(t, got)
	})

	t.Run("no cache folder", func(t *testing.T) {
		t.Parallel()

		got, err := Load("")

		require.ErrorContains(t, err, "loading the scan: no cache folder")
		assert.Zero(t, got)
	})

	t.Run("unreadable file", func(t *testing.T) {
		t.Parallel()

		cacheDir := t.TempDir()
		require.NoError(t, os.MkdirAll(savedFile(cacheDir), 0o700))

		got, err := Load(cacheDir)

		require.ErrorContains(t, err, "run `sapu scan` again")
		require.NotErrorIs(t, err, ErrNoScan)
		assert.Zero(t, got)
	})
}

func TestLoad_rejected(t *testing.T) {
	t.Parallel()

	const (
		head  = `{"version": 2, "scanned_at": "2026-12-24T10:00:00Z", "root": "/r", "folders": [`
		proof = `"project": "/r", "evidence": "/r/Cargo.toml"`
		entry = `"path": "/r/target", ` + proof + `, "types": ["rust"], "kind": "build"`
		why   = `"reason": {"code": "tracked", "message": "m"}`
		// whole is a scan that lacks only what follows it.
		whole = head + `]`
	)

	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "no list of problems", content: whole + `}`, want: "the list of problems is missing"},
		{name: "null problems", content: whole + `, "problems": null}`, want: "the list of problems is missing"},
		{name: "problem without a path", content: whole + `, "problems": [{"message": "m"}]}`, want: "a problem has no path"},
		{name: "problem without a message", content: whole + `, "problems": [{"path": "/r/x"}]}`, want: "no message"},
		{name: "empty file", content: "", want: "the file is damaged"},
		{name: "cut short", content: sampleJSON[:100], want: "the file is damaged"},
		{name: "trailing data", content: sampleJSON + "}", want: "the file is damaged"},
		{name: "no version", content: `null`, want: "format version 0 is not supported"},
		{name: "older version", content: `{"version": 1, "root": "/r", "folders": []}`, want: "format version 1 is not supported"},
		{name: "newer version", content: `{"version": 3, "folders": {}}`, want: "format version 3 is not supported"},
		{name: "wrong field type", content: `{"version": 2, "folders": {}}`, want: "the file is damaged"},
		{name: "nothing but a version", content: `{"version": 2}`, want: "the scanned folder is missing"},
		{name: "no project", content: head + `{"path": "/r/x", "evidence": "/r/y"}]}`, want: "no project"},
		{name: "no evidence", content: head + `{"path": "/r/x", "project": "/r"}]}`, want: "no evidence"},
		{name: "unknown kind", content: head + `{"path": "/r/x", ` + proof + `, "types": ["a"], "kind": "cache"}]}`, want: "unknown kind"},
		{name: "no status", content: head + `{` + entry + `}]}`, want: "does not fit its reason"},
		{
			name:    "eligible with a reason",
			content: head + `{` + entry + `, "status": "eligible", ` + why + `}]}`,
			want:    "does not fit its reason",
		},
		{
			name:    "skipped without a reason",
			content: head + `{` + entry + `, "status": "skipped", "reason": null}]}`,
			want:    "does not fit its reason",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cacheDir := t.TempDir()
			write(t, cacheDir, tt.content)

			got, err := Load(cacheDir)

			require.ErrorContains(t, err, tt.want)
			require.ErrorContains(t, err, savedFile(cacheDir))
			require.ErrorContains(t, err, "run `sapu scan` again")
			assert.Zero(t, got)
		})
	}
}

func TestRemoveFolders(t *testing.T) {
	t.Parallel()

	const parser, web = "/home/me/projects/parser/target", "/home/me/projects/web/node_modules"

	tests := []struct {
		name  string
		paths []string
		// kept are the indexes of the sample's folders that stay.
		kept []int
	}{
		{name: "one folder", paths: []string{parser}, kept: []int{1}},
		{name: "every folder", paths: []string{web, parser}},
		{name: "no folder", kept: []int{0, 1}},
		{name: "a folder named twice", paths: []string{web, web}, kept: []int{0}},
		{
			name:  "paths that are not in the scan",
			paths: []string{"/home/me/projects/parser", parser + "/x", "/elsewhere"},
			kept:  []int{0, 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cacheDir := t.TempDir()
			require.NoError(t, Save(cacheDir, sample()))

			require.NoError(t, RemoveFolders(cacheDir, sample(), tt.paths))

			// The time, root, types and problems stay as they were.
			want := sample()
			want.Folders = nil

			for _, index := range tt.kept {
				want.Folders = append(want.Folders, sample().Folders[index])
			}

			got, err := Load(cacheDir)
			require.NoError(t, err)
			assert.Equal(t, want, got)
			assertOnlyScan(t, cacheDir)
		})
	}
}

func TestRemoveFolders_again(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	require.NoError(t, Save(cacheDir, sample()))

	// Two runs that loaded the same scan each remove their own folder.
	require.NoError(t, RemoveFolders(cacheDir, sample(), []string{sample().Folders[0].Path}))
	require.NoError(t, RemoveFolders(cacheDir, sample(), []string{sample().Folders[1].Path}))

	data, err := os.ReadFile(savedFile(cacheDir))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"folders": []`)

	got, err := Load(cacheDir)
	require.NoError(t, err)
	assert.Empty(t, got.Folders)
	assert.Equal(t, sample().Problems, got.Problems)
}

// The scan that was just made holds its time in the local zone, with a reading
// of the monotonic clock. It is still the one that was saved.
func TestRemoveFolders_scanThatWasNotLoaded(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	used := sample()
	used.ScannedAt = time.Now()
	require.NoError(t, Save(cacheDir, used))

	require.NoError(t, RemoveFolders(cacheDir, used, []string{used.Folders[0].Path}))

	got, err := Load(cacheDir)
	require.NoError(t, err)
	assert.Len(t, got.Folders, 1)
}

func TestRemoveFolders_leavesTheSavedScan(t *testing.T) {
	t.Parallel()

	// A time that can be read, but not written again in UTC.
	const lastYear = "9999-12-31T23:00:00-05:00"

	unwritable := strings.Replace(sampleJSON, "2026-04-20T08:00:00Z", lastYear, 1)

	tests := []struct {
		name  string
		saved string
		used  func(*Scan)
		want  string
		is    error
	}{
		{
			name:  "a later scan of the same folder",
			saved: sampleJSON,
			used:  func(s *Scan) { s.ScannedAt = s.ScannedAt.Add(-time.Nanosecond) },
			want:  "updating the saved scan: ",
			is:    ErrScanChanged,
		},
		{
			name:  "a scan of another folder",
			saved: sampleJSON,
			used:  func(s *Scan) { s.Root = "/home/me" },
			want:  "updating the saved scan: ",
			is:    ErrScanChanged,
		},
		{name: "a damaged file", saved: "{", want: "the file is damaged"},
		{name: "a write that fails", saved: unwritable, want: "year outside of range"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cacheDir := t.TempDir()
			write(t, cacheDir, tt.saved)

			used := sample()
			if tt.used != nil {
				tt.used(&used)
			}

			// The first folder, with the time that can't be written, stays.
			err := RemoveFolders(cacheDir, used, []string{used.Folders[1].Path})

			require.ErrorContains(t, err, "updating the saved scan: ")
			require.ErrorContains(t, err, tt.want)

			if tt.is != nil {
				require.ErrorIs(t, err, tt.is)
			}

			data, readErr := os.ReadFile(savedFile(cacheDir))
			require.NoError(t, readErr)
			assert.Equal(t, tt.saved, string(data))
			assertOnlyScan(t, cacheDir)
		})
	}
}

func TestRemoveFolders_noSavedScan(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()

	require.ErrorIs(t, RemoveFolders(cacheDir, sample(), nil), ErrNoScan)
	assert.NoFileExists(t, savedFile(cacheDir))
	require.ErrorContains(t, RemoveFolders("", sample(), nil), "no cache folder")
}
