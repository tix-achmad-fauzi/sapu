package output

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

// jsonTime is 10:00 UTC, written in another time zone.
func jsonTime() time.Time {
	return time.Date(2026, 12, 24, 17, 0, 0, 5, time.FixedZone("WIB", 7*60*60))
}

func jsonExample() store.Scan {
	return store.Scan{
		ScannedAt: jsonTime(),
		Root:      "/home/me/projects",
		Folders: []scanner.Folder{{
			Path:        "/home/me/projects/shop/web/dist",
			Project:     "/home/me/projects/shop",
			Types:       []string{"vite"},
			Kind:        scanner.KindBuild,
			Size:        22_000_000,
			LastChanged: jsonTime().AddDate(0, 0, -5),
			Status:      scanner.StatusEligible,
		}},
	}
}

// The document of docs/v5/TECH.md.
func TestListingJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		scan store.Scan
		want string
	}{
		{
			name: "the documented example",
			scan: jsonExample(),
			want: `{
				"schema_version": 1,
				"root": "/home/me/projects",
				"scanned_at": "2026-12-24T10:00:00Z",
				"folders": [{
					"path": "/home/me/projects/shop/web/dist",
					"project": "/home/me/projects/shop",
					"types": ["vite"],
					"kind": "build",
					"size_bytes": 22000000,
					"last_changed": "2026-12-19T10:00:00Z",
					"status": "eligible",
					"reason": null
				}],
				"totals": {"build_bytes": 22000000, "dependency_bytes": 0},
				"problems": []
			}`,
		},
		{
			name: "no list is null",
			scan: store.Scan{Root: "/empty", ScannedAt: jsonTime()},
			want: `{
				"schema_version": 1,
				"root": "/empty",
				"scanned_at": "2026-12-24T10:00:00Z",
				"folders": [],
				"totals": {"build_bytes": 0, "dependency_bytes": 0},
				"problems": []
			}`,
		},
		{
			name: "dependencies, a skipped folder and a problem",
			scan: store.Scan{
				Root:      "/p",
				ScannedAt: jsonTime(),
				Folders: []scanner.Folder{
					{
						Path: "/p/node_modules", Project: "/p", Types: []string{"node"},
						Kind: scanner.KindDependency, Size: 7, LastChanged: jsonTime(),
						Status: scanner.StatusEligible,
					},
					// The scan could not measure it, so it counts for no total.
					{
						Path: "/p/build", Project: "/p", Kind: scanner.KindBuild, Size: 3,
						Status: scanner.StatusSkipped,
						Reason: scanner.Reason{Code: scanner.ReasonUnreadable, Message: "can't be read"},
					},
				},
				Problems: []store.Problem{{Path: "/p/locked", Message: "denied"}},
			},
			want: `{
				"schema_version": 1,
				"root": "/p",
				"scanned_at": "2026-12-24T10:00:00Z",
				"folders": [
					{
						"path": "/p/node_modules", "project": "/p", "types": ["node"], "kind": "dependency",
						"size_bytes": 7, "last_changed": "2026-12-24T10:00:00Z", "status": "eligible", "reason": null
					},
					{
						"path": "/p/build", "project": "/p", "types": [], "kind": "build",
						"size_bytes": 3, "last_changed": null, "status": "skipped", "reason": "can't be read"
					}
				],
				"totals": {"build_bytes": 0, "dependency_bytes": 7},
				"problems": [{"path": "/p/locked", "message": "denied"}]
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got bytes.Buffer

			require.NoError(t, ListingJSON(&got, tt.scan))
			assert.JSONEq(t, tt.want, got.String())
			assert.True(t, bytes.HasSuffix(got.Bytes(), []byte("}\n")), got.String())
		})
	}
}

func TestDeletionJSON(t *testing.T) {
	t.Parallel()

	folder := func(name string, status scanner.Status) scanner.Folder {
		return scanner.Folder{
			Path: "/p/" + name, Project: "/p", Types: []string{"maven"},
			Kind: scanner.KindBuild, Size: 10, LastChanged: jsonTime(), Status: status,
		}
	}

	skipped := folder("scan", scanner.StatusSkipped)
	skipped.Reason = scanner.Reason{Code: scanner.ReasonTracked, Message: "holds tracked files"}

	// want is one folder of the document.
	want := func(name, size, status, reason string) string {
		return `{"path": "/p/` + name + `", "project": "/p", "types": ["maven"], "kind": "build",
			"size_bytes": ` + size + `, "last_changed": "2026-12-24T10:00:00Z",
			"status": "` + status + `", "reason": ` + reason + `}`
	}
	// The size of a result is the one the second check measured.
	result := func(name string, outcome cleaner.Outcome, reason string) cleaner.Result {
		return cleaner.Result{
			Folder: folder(name, scanner.StatusEligible), Outcome: outcome, Reason: reason, Size: 4,
		}
	}

	tests := []struct {
		name   string
		folder scanner.Folder
		result []cleaner.Result
		dryRun bool
		want   string
		freed  string
		total  string
	}{
		{
			name: "deleted", folder: folder("a", scanner.StatusEligible),
			result: []cleaner.Result{result("a", cleaner.OutcomeDeleted, "")},
			want:   want("a", "4", "deleted", "null"), freed: "4", total: "10",
		},
		{
			name: "would delete", folder: folder("a", scanner.StatusEligible), dryRun: true,
			result: []cleaner.Result{result("a", cleaner.OutcomeWouldDelete, "")},
			want:   want("a", "4", "would-delete", "null"), freed: "0", total: "10",
		},
		{
			name: "not chosen", folder: folder("a", scanner.StatusEligible),
			want: want("a", "10", "kept", "null"), freed: "0", total: "10",
		},
		{
			name: "skipped by the scan", folder: skipped,
			want: want("scan", "10", "skipped", `"holds tracked files"`), freed: "0", total: "0",
		},
		{
			name: "skipped by the second check", folder: folder("a", scanner.StatusEligible),
			result: []cleaner.Result{result("a", cleaner.OutcomeSkipped, "no longer matches any type")},
			want:   want("a", "10", "skipped", `"no longer matches any type"`), freed: "0", total: "10",
		},
		{
			name: "failed", folder: folder("a", scanner.StatusEligible),
			result: []cleaner.Result{result("a", cleaner.OutcomeFailed, "denied")},
			want:   want("a", "10", "failed", `"denied"`), freed: "0", total: "10",
		},
		{
			name: "already gone", folder: folder("a", scanner.StatusEligible),
			result: []cleaner.Result{result("a", cleaner.OutcomeGone, "")},
			want:   want("a", "10", "gone", "null"), freed: "0", total: "10",
		},
		{
			name: "not reached", folder: folder("a", scanner.StatusEligible),
			result: []cleaner.Result{result("a", cleaner.OutcomeNotReached, "")},
			want:   want("a", "10", "not-reached", "null"), freed: "0", total: "10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scan := store.Scan{Root: "/p", ScannedAt: jsonTime(), Folders: []scanner.Folder{tt.folder}}
			dryRun := "false"

			if tt.dryRun {
				dryRun = "true"
			}

			var got bytes.Buffer

			require.NoError(t, DeletionJSON(&got, scan, tt.result, tt.dryRun))
			assert.JSONEq(t, `{
				"schema_version": 1,
				"root": "/p",
				"scanned_at": "2026-12-24T10:00:00Z",
				"folders": [`+tt.want+`],
				"totals": {"build_bytes": `+tt.total+`, "dependency_bytes": 0},
				"problems": [],
				"freed_bytes": `+tt.freed+`,
				"dry_run": `+dryRun+`
			}`, got.String())
		})
	}
}

func TestMappingsJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		mappings []mapping.Mapping
		want     string
	}{
		{name: "none are active", want: `[]`},
		{
			name: "built in and the user's",
			mappings: []mapping.Mapping{
				{
					Name: "maven", Markers: []string{"pom.xml"}, Outputs: []string{"target"},
					Dependencies: []string{}, Source: mapping.SourceBuiltIn,
				},
				{
					Name: "mystack", Markers: []string{"*.my"}, Dependencies: []string{"deps"},
					RequireGit: true, Source: mapping.SourceUser,
				},
			},
			want: `[
				{
					"name": "maven", "source": "built-in", "markers": ["pom.xml"],
					"outputs": ["target"], "dependencies": [], "require_git": false
				},
				{
					"name": "mystack", "source": "user", "markers": ["*.my"],
					"outputs": [], "dependencies": ["deps"], "require_git": true
				}
			]`,
		},
		{
			// A user's entry may leave a list out.
			name:     "no list is null",
			mappings: []mapping.Mapping{{Name: "bare", Source: mapping.SourceUser}},
			want: `[{
				"name": "bare", "source": "user", "markers": [],
				"outputs": [], "dependencies": [], "require_git": false
			}]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got bytes.Buffer

			require.NoError(t, MappingsJSON(&got, tt.mappings, "/c/sapu/mappings.yaml"))
			assert.JSONEq(t,
				`{"schema_version": 1, "user_file": "/c/sapu/mappings.yaml", "mappings": `+tt.want+`}`,
				got.String())
		})
	}
}

func TestJSONWriteFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write func() error
	}{
		{name: "listing", write: func() error { return ListingJSON(reportFailingWriter{}, jsonExample()) }},
		{
			name:  "deletion",
			write: func() error { return DeletionJSON(reportFailingWriter{}, jsonExample(), nil, false) },
		},
		{name: "mappings", write: func() error { return MappingsJSON(reportFailingWriter{}, nil, "") }},
		{
			name:  "a document that JSON can't hold",
			write: func() error { return writeJSON(&bytes.Buffer{}, make(chan int)) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorContains(t, tt.write(), "writing JSON: ")
		})
	}
}
