package cleaner

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

// planEverything confirms both kinds.
var planEverything = Confirmed{Build: true, Dependencies: true}

// planModules are three Maven modules, one file of output in each.
var planModules = []string{
	"a/pom.xml", "a/target/x=1", "b/pom.xml", "b/target/held/x=22", "c/pom.xml", "c/target/x=333",
}

// planMappings are the built-in mappings and some whose folders lie inside each
// other.
func planMappings(t *testing.T) []mapping.Mapping {
	t.Helper()

	added := []mapping.Mapping{
		{Name: "site", Markers: []string{"site.json"}, Outputs: []string{"public"}},
		{Name: "assets", Markers: []string{"assets.json"}, Outputs: []string{"public/build"}},
		{Name: "cache", Markers: []string{"cache.json"}, Outputs: []string{"public/build/cache"}},
		{Name: "packages", Markers: []string{"packages.json"}, Dependencies: []string{"public/lib/deps"}},
		{Name: "gitonly", Markers: []string{"gitonly.json"}, Outputs: []string{"public/kept"}, RequireGit: true},
		{Name: "old", Markers: []string{"old.json"}, Outputs: []string{"public-old"}},
	}

	return append(recheckMappings(t), added...)
}

// planScan returns the folders that a scan of root finds.
func planScan(t *testing.T, root string) []scanner.Folder {
	t.Helper()

	result, err := scanner.Scan(t.Context(), root,
		scanner.Options{Mappings: planMappings(t), Checker: New()})
	require.NoError(t, err)

	return result.Folders
}

// planName is the path of a result below root.
func planName(t *testing.T, root string, result Result) string {
	t.Helper()

	name, err := filepath.Rel(root, result.Folder.Path)
	require.NoError(t, err)

	return filepath.ToSlash(name)
}

// planLines is each result as "path outcome size".
func planLines(t *testing.T, root string, results []Result) []string {
	t.Helper()

	lines := []string{}
	for _, result := range results {
		lines = append(lines, fmt.Sprintf("%s %s %d", planName(t, root, result), result.Outcome, result.Size))
	}

	return lines
}

// planReasons are the reasons given, by the path of their folder.
func planReasons(t *testing.T, root string, results []Result) map[string]string {
	t.Helper()

	reasons := map[string]string{}

	for _, result := range results {
		if result.Reason != "" {
			reasons[planName(t, root, result)] = result.Reason
		}
	}

	return reasons
}

func TestNewPlan(t *testing.T) {
	t.Parallel()

	folder := func(path string, kind scanner.Kind, status scanner.Status, types ...string) scanner.Folder {
		return scanner.Folder{Path: path, Kind: kind, Status: status, Types: types}
	}

	target := folder("target", scanner.KindBuild, scanner.StatusEligible, "maven", "rust")
	modules := folder("node_modules", scanner.KindDependency, scanner.StatusEligible, "node")
	kept := folder("build", scanner.KindBuild, scanner.StatusSkipped, "make")
	keptDependencies := folder("vendor", scanner.KindDependency, scanner.StatusSkipped, "php")
	unknownKind := folder("odd", 0, scanner.StatusEligible, "maven")
	unknownStatus := folder("new", scanner.KindBuild, "", "maven")
	all := []scanner.Folder{target, modules, kept, keptDependencies, unknownKind, unknownStatus}

	tests := []struct {
		name  string
		types []string
		want  Plan
	}{
		{
			name: "every type",
			want: Plan{
				Root: "root", Build: []scanner.Folder{target}, Dependencies: []scanner.Folder{modules},
				Skipped: []scanner.Folder{kept, keptDependencies, unknownKind, unknownStatus},
			},
		},
		{
			name:  "a folder with one of the types",
			types: []string{"rust", "php"},
			want: Plan{
				Root: "root", Build: []scanner.Folder{target}, Skipped: []scanner.Folder{keptDependencies},
				others: []scanner.Folder{modules, kept, unknownKind, unknownStatus},
			},
		},
		{
			name:  "a type that nothing has",
			types: []string{"zig"},
			want:  Plan{Root: "root", others: all},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, NewPlan("root", all, tt.types))
		})
	}
}

func TestPlan_chosen(t *testing.T) {
	t.Parallel()

	build := scanner.Folder{Path: "build", Kind: scanner.KindBuild}
	dependency := scanner.Folder{Path: "vendor", Kind: scanner.KindDependency}
	unknown := scanner.Folder{Path: "odd"}
	// Each list holds what belongs in the other one.
	plan := Plan{Build: []scanner.Folder{dependency, unknown}, Dependencies: []scanner.Folder{build}}

	tests := []struct {
		name      string
		confirmed Confirmed
		want      []scanner.Folder
	}{
		{name: "nothing", want: []scanner.Folder{}},
		{name: "build output", confirmed: Confirmed{Build: true}, want: []scanner.Folder{build}},
		{name: "dependencies", confirmed: Confirmed{Dependencies: true}, want: []scanner.Folder{dependency}},
		{name: "both", confirmed: planEverything, want: []scanner.Folder{dependency, build}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, plan.chosen(tt.confirmed))
			assert.Equal(t, []scanner.Folder{dependency, unknown}, plan.Build, "the plan was changed")
		})
	}
}

// planCase is a scanned tree, what is confirmed, and what Run then does.
type planCase struct {
	name      string
	tree      []string
	types     []string
	confirmed Confirmed
	// scanned are the types that the saved scan is of; without any, it is of all.
	scanned []string
	// dropped is a folder that is taken out of the saved scan.
	dropped string
	// change alters the files after the scan.
	change func(t *testing.T, root string)
	want   []string
	// reasons are parts of the reasons, by folder; no other folder has one.
	reasons map[string]string
}

// planSaved is what a saved scan of root holds for the case: the scan may be of
// some types only, and a folder may have been edited out of it.
func planSaved(t *testing.T, root string, tt planCase) []scanner.Folder {
	t.Helper()

	result, err := scanner.Scan(t.Context(), root,
		scanner.Options{Mappings: planMappings(t), Types: tt.scanned, Checker: New()})
	require.NoError(t, err)

	if tt.dropped == "" {
		return result.Folders
	}

	left := slices.DeleteFunc(slices.Clone(result.Folders), func(folder scanner.Folder) bool {
		return folder.Path == filepath.Join(root, filepath.FromSlash(tt.dropped))
	})
	require.Len(t, left, len(result.Folders)-1, "the scan did not find %s", tt.dropped)

	return left
}

// planUnsaved are folders inside others that the saved scan does not have.
func planUnsaved() []planCase {
	site := []string{"site.json", "public/a=aaa"}
	inner := []string{"site.json", "public/a=aaa", "assets.json", "public/build/b=bbbbbbb"}
	dependency := []string{"site.json", "public/a=aaa", "packages.json", "public/lib/deps/d=ddddddd"}

	levels := append([]string{"cache.json", "public/build/cache/c=c"}, inner...)
	kept := map[string]string{"public": "contains `build`, which is not being deleted"}
	keptDependencies := map[string]string{
		"public": "contains the dependency folder `lib/deps`, which is not being deleted",
	}

	return []planCase{
		{
			name: "a scan of one type", tree: inner, scanned: []string{"site"}, confirmed: planEverything,
			want: []string{"public skipped 0"}, reasons: kept,
		},
		{
			name: "a scan of one type, dependencies inside", tree: dependency, scanned: []string{"site"},
			confirmed: planEverything, want: []string{"public skipped 0"}, reasons: keptDependencies,
		},
		{
			name: "appeared after the scan", tree: append([]string{"assets.json"}, site...), confirmed: planEverything,
			change: func(t *testing.T, root string) { t.Helper(); write(t, root, "public/build/new=n") },
			want:   []string{"public skipped 0"}, reasons: kept,
		},
		{
			name: "dependencies that appeared after the scan", tree: append([]string{"packages.json"}, site...),
			confirmed: planEverything,
			change:    func(t *testing.T, root string) { t.Helper(); write(t, root, "public/lib/deps/new=n") },
			want:      []string{"public skipped 0"}, reasons: keptDependencies,
		},
		{
			name: "taken out of the saved scan", tree: inner, dropped: "public/build", confirmed: planEverything,
			want: []string{"public skipped 0"}, reasons: kept,
		},
		{
			name: "the middle one taken out", tree: levels, dropped: "public/build", confirmed: planEverything,
			want: []string{"public skipped 0", "public/build/cache deleted 2"}, reasons: kept,
		},
		{
			name: "a scan of the innermost type", tree: levels, scanned: []string{"cache"}, confirmed: planEverything,
			want: []string{"public/build/cache deleted 2"},
		},
	}
}

func planSelections() []planCase {
	tree := []string{
		"mvn/pom.xml", "mvn/target/a=a", "web/package.json", "web/node_modules/b=bb",
		"c/Makefile", "c/build/c=ccc",
	}

	return []planCase{
		{
			name: "both kinds", tree: tree, confirmed: planEverything,
			want: []string{"mvn/target deleted 2", "web/node_modules deleted 3"},
		},
		{name: "build output only", tree: tree, confirmed: Confirmed{Build: true}, want: []string{"mvn/target deleted 2"}},
		{
			name: "dependencies only", tree: tree, confirmed: Confirmed{Dependencies: true},
			want: []string{"web/node_modules deleted 3"},
		},
		{name: "nothing confirmed", tree: tree, want: []string{}},
		{
			name: "one type", tree: tree, types: []string{"node"}, confirmed: planEverything,
			want: []string{"web/node_modules deleted 3"},
		},
		{
			name: "changed since the plan", tree: tree, confirmed: planEverything,
			change:  func(t *testing.T, root string) { t.Helper(); recheckRemove("mvn/pom.xml")(t, root) },
			want:    []string{"mvn/target skipped 0", "web/node_modules deleted 3"},
			reasons: map[string]string{"mvn/target": "`pom.xml`, which proved its type"},
		},
	}
}

// planNested are folders that lie inside each other.
func planNested() []planCase {
	site := []string{"site.json", "public/a=aaa"}
	inner := []string{"site.json", "public/a=aaa", "assets.json", "public/build/b=bbbbbbb"}
	levels := append([]string{"cache.json", "public/build/cache/c=c"}, inner...)
	dependency := append([]string{"packages.json", "public/lib/deps/d=ddddddd"}, site...)

	return []planCase{
		{
			name: "both chosen", tree: inner, confirmed: planEverything,
			want: []string{"public deleted 4", "public/build deleted 8"},
		},
		{
			name: "three deep", tree: levels, confirmed: planEverything,
			want: []string{"public deleted 4", "public/build deleted 8", "public/build/cache deleted 2"},
		},
		{
			name: "the middle one not chosen", tree: levels, types: []string{"site", "cache"}, confirmed: planEverything,
			want:    []string{"public skipped 0", "public/build/cache deleted 2"},
			reasons: map[string]string{"public": "contains `build`, which is not being deleted"},
		},
		{
			name: "dependencies inside, confirmed", tree: dependency, confirmed: planEverything,
			want: []string{"public deleted 4", "public/lib/deps deleted 8"},
		},
		{
			name: "dependencies inside, not confirmed", tree: dependency, confirmed: Confirmed{Build: true},
			want:    []string{"public skipped 0"},
			reasons: map[string]string{"public": "contains the dependency folder `lib/deps`, which is not being deleted"},
		},
		{
			name: "dependencies inside, alone confirmed", tree: dependency, confirmed: Confirmed{Dependencies: true},
			want: []string{"public/lib/deps deleted 8"},
		},
		{
			name: "dependencies inside, of another type", tree: dependency, types: []string{"site"},
			confirmed: planEverything, want: []string{"public skipped 0"},
			reasons: map[string]string{"public": "`lib/deps`, which is not being deleted"},
		},
		{
			name: "dependencies inside, not confirmed and gone", tree: dependency, confirmed: Confirmed{Build: true},
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("public/lib")(t, root) },
			want:   []string{"public deleted 4"},
		},
		{
			name: "one that the scan skipped", tree: append([]string{"gitonly.json", "public/kept/k=k"}, site...),
			confirmed: planEverything, want: []string{"public skipped 0"},
			reasons: map[string]string{"public": "contains `kept`, which the scan skipped"},
		},
		{
			name: "of a type not asked for", tree: inner, types: []string{"site"}, confirmed: planEverything,
			want:    []string{"public skipped 0"},
			reasons: map[string]string{"public": "contains `build`, which is not being deleted"},
		},
		{
			name: "kept at its turn", tree: inner, confirmed: planEverything,
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("assets.json")(t, root) },
			want:   []string{"public skipped 0", "public/build skipped 0"},
			reasons: map[string]string{
				"public":       "contains `build`, which is kept",
				"public/build": "`assets.json`",
			},
		},
		{
			name: "gone at its turn", tree: inner, confirmed: planEverything,
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("public/build")(t, root) },
			want:   []string{"public deleted 4", "public/build gone 0"},
		},
		{
			name: "both gone", tree: inner, confirmed: planEverything,
			change: func(t *testing.T, root string) { t.Helper(); recheckRemove("public")(t, root) },
			want:   []string{"public gone 0", "public/build gone 0"},
		},
		{
			name: "a name that starts like the outer one", tree: append([]string{"old.json", "public-old/o=o"}, site...),
			types: []string{"site"}, confirmed: planEverything, want: []string{"public deleted 4"},
		},
	}
}

// A preview and a real run, given the same tree, choose the same folders and
// judge them alike, and only the run removes any.
func TestPreview(t *testing.T) {
	t.Parallel()

	runPlanCases(t, slices.Concat(planSelections(), planNested(), planUnsaved()))
}

func runPlanCases(t *testing.T, cases []planCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			write(t, root, tt.tree...)
			plan := NewPlan(root, planSaved(t, root, tt), tt.types)

			if tt.change != nil {
				tt.change(t, root)
			}

			before := deleteSnapshot(t, root)

			preview, err := New().Preview(t.Context(), plan, tt.confirmed, planMappings(t))
			require.NoError(t, err)
			require.Equal(t, before, deleteSnapshot(t, root), "the preview changed the tree")

			results, err := New().Run(t.Context(), plan, tt.confirmed, planMappings(t))
			require.NoError(t, err)

			assert.Equal(t, tt.want, planLines(t, root, results))

			left, would := before, []string{}

			for _, result := range results {
				if result.Outcome == OutcomeDeleted {
					left = deleteWithout(left, planName(t, root, result))
					result.Outcome = OutcomeWouldDelete
				}

				would = append(would, planLines(t, root, []Result{result})...)
			}

			assert.Equal(t, left, deleteSnapshot(t, root))
			assert.Equal(t, would, planLines(t, root, preview), "the preview differs from the run")
			assert.Equal(t, planReasons(t, root, results), planReasons(t, root, preview))
			planAssertReasons(t, tt.reasons, planReasons(t, root, results))
		})
	}
}

// planAssertReasons requires a reason for the folders of want only, holding the
// text given there.
func planAssertReasons(t *testing.T, want, got map[string]string) {
	t.Helper()

	assert.Len(t, got, len(want), "reasons: %v", got)

	for folder, part := range want {
		assert.Contains(t, got[folder], part, folder)
	}
}

// An inner folder that can't be looked at is in doubt, so it keeps the outer one.
func TestKeptInside_unreadable(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	root := tempDir(t)
	write(t, root, "public/sub/build/")
	require.NoError(t, os.Chmod(filepath.Join(root, "public", "sub"), 0))
	t.Cleanup(func() {
		assert.NoError(t, os.Chmod(filepath.Join(root, "public", "sub"), 0o700)) //nolint:gosec // G302: restores it.
	})

	inner := []scanner.Folder{{
		Path: filepath.Join(root, "public", "sub", "build"), Kind: scanner.KindBuild, Status: scanner.StatusEligible,
	}}

	got := keptInside(filepath.Join(root, "public"), inner, map[string]Result{})

	assert.Equal(t, "contains `sub/build`, which is not being deleted", got)
}

// A folder that can't be searched may hold anything, so it is kept.
func TestKeptOnDisk_unsearchable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		cancelled bool
		locked    bool
	}{
		{name: "unreadable", locked: true},
		{name: "cancelled", cancelled: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.locked {
				skipWithoutPermissions(t)
			}

			root := tempDir(t)
			write(t, root, "site.json", "assets.json", "public/a=a")

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			if tt.cancelled {
				cancel()
			}

			if tt.locked {
				lock(t, filepath.Join(root, "public"))
			}

			got := keptOnDisk(ctx, root, planMappings(t), filepath.Join(root, "public"), map[string]Result{})

			assert.Contains(t, got, "can't be searched for folders inside it: ")
		})
	}
}

// The search fails and the second check, a moment later, passes: the folder is
// still kept.
func TestPreview_searchFailed(t *testing.T) {
	t.Parallel()
	skipWithoutPermissions(t)

	root := tempDir(t)
	write(t, root, "site.json", "assets.json", "public/a=a")
	plan := NewPlan(root, planScan(t, root), nil)
	public := filepath.Join(root, "public")
	lock(t, public)

	// The first two questions come from take and the search; then Recheck.
	ctx := &recheckHook{Context: t.Context(), at: 3, run: func() {
		assert.NoError(t, os.Chmod(public, 0o700)) //nolint:gosec // G302: restores a test folder.
	}}

	results, err := New().Preview(ctx, plan, planEverything, planMappings(t))

	require.NoError(t, err)
	assert.Equal(t, []string{"public skipped 0"}, planLines(t, root, results))
	planAssertReasons(t, map[string]string{"public": "can't be searched for folders inside it"},
		planReasons(t, root, results))
}

// plan.go holds the preview, so it must not reach anything that removes.
func TestPreview_cannotRemove(t *testing.T) {
	t.Parallel()

	file, err := parser.ParseFile(token.NewFileSet(), "plan.go", nil, 0)
	require.NoError(t, err)

	removing := map[string]bool{
		"Remove": true, "RemoveAll": true, "removeFolder": true, "removeWatched": true,
		"removeBelow": true, "removeEligible": true,
	}

	ast.Inspect(file, func(node ast.Node) bool {
		if name, ok := node.(*ast.Ident); ok {
			assert.False(t, removing[name.Name], "plan.go names %s", name.Name)
		}

		return true
	})
}
