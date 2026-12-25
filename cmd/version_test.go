package cmd

import (
	"bytes"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDescribe(t *testing.T) {
	t.Parallel()

	linked := build{version: "0.2.0", commit: "1111111", date: "2027-01-02T03:04:05Z"}

	// buildInfo is what a build of the version from a Git checkout carries.
	buildInfo := func(version, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{
			Main: debug.Module{Version: version},
			Settings: []debug.BuildSetting{
				{Key: "GOOS", Value: "linux"},
				{Key: "vcs.revision", Value: "2222222"},
				{Key: "vcs.time", Value: "2026-12-25T10:00:00Z"},
				{Key: "vcs.modified", Value: modified},
			},
		}
	}

	tests := []struct {
		name string
		set  build
		info *debug.BuildInfo
		want string
	}{
		{
			name: "linker flags win over build information",
			set:  linked,
			info: buildInfo("v0.1.0", "false"),
			want: "0.2.0 (commit 1111111, date 2027-01-02T03:04:05Z)",
		},
		{
			name: "linker flags without build information",
			set:  linked,
			want: "0.2.0 (commit 1111111, date 2027-01-02T03:04:05Z)",
		},
		{
			name: "build information only",
			info: buildInfo("v0.1.0", "false"),
			want: "0.1.0 (commit 2222222, date 2026-12-25T10:00:00Z)",
		},
		{
			name: "build information fills in what the flags leave empty",
			set:  build{version: "0.2.0"},
			info: buildInfo("v0.1.0", "false"),
			want: "0.2.0 (commit 2222222, date 2026-12-25T10:00:00Z)",
		},
		{
			name: "go install has a version only",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want: "0.1.0 (commit unknown, date unknown)",
		},
		{
			name: "devel build",
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: "(devel) (commit unknown, date unknown)",
		},
		{
			name: "no build information",
			want: "unknown (commit unknown, date unknown)",
		},
		{
			name: "build information without a version",
			info: &debug.BuildInfo{},
			want: "unknown (commit unknown, date unknown)",
		},
		{
			name: "modified work tree",
			info: buildInfo("v0.1.0+dirty", "true"),
			want: "0.1.0+dirty (commit 2222222 with uncommitted changes, date 2026-12-25T10:00:00Z)",
		},
		{
			name: "modified work tree with linker flags",
			set:  linked,
			info: buildInfo("(devel)", "true"),
			want: "0.2.0 (commit 1111111 with uncommitted changes, date 2027-01-02T03:04:05Z)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, describe(tt.set, tt.info))
		})
	}
}

// What the test binary was built from is unknown here, so only the shape of the
// line is checked.
func TestVersionFlag(t *testing.T) {
	t.Parallel()
	is := assert.New(t)

	var stdout, stderr bytes.Buffer

	code := Execute(t.Context(), []string{"--version"}, &stdout, &stderr)

	is.Equal(exitOK, code)
	is.Equal("sapu version "+buildVersion()+"\n", stdout.String())
	is.Regexp(`^sapu version \S+ \(commit [^,]+, date \S+\)\n$`, stdout.String())
	is.Empty(stderr.String())
}
