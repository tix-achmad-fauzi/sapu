package output

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const reportGB = 1_000_000_000

var (
	reportHome = filepath.Join(string(filepath.Separator)+"home", "ann")
	errReport  = errors.New("disk full")
)

type reportFailingWriter struct{}

func (reportFailingWriter) Write([]byte) (int, error) { return 0, errReport }

// reportFolder is a folder of the given kind, below the home folder.
func reportFolder(name string, kind scanner.Kind, size int64) scanner.Folder {
	return scanner.Folder{Path: filepath.Join(reportHome, name), Kind: kind, Size: size}
}

func reportBuild(name string, size int64) scanner.Folder {
	return reportFolder(name, scanner.KindBuild, size)
}

func reportDependency(name string, size int64) scanner.Folder {
	return reportFolder(name, scanner.KindDependency, size)
}

// reportShown is how the report writes a folder below the home folder.
func reportShown(name string) string {
	return filepath.Join("~", name)
}

func reportResult(folder scanner.Folder, outcome cleaner.Outcome, reason string) cleaner.Result {
	return cleaner.Result{Folder: folder, Outcome: outcome, Reason: reason, Size: folder.Size}
}

func TestReportQuestions(t *testing.T) {
	t.Parallel()

	builds := []scanner.Folder{
		reportBuild("a", 4*reportGB), reportBuild("b", reportGB/2), reportBuild("c", 2*reportGB/5),
	}
	dependencies := []scanner.Folder{
		reportDependency("d", 700_000_000), reportDependency("e", 35_000_000),
	}

	tests := []struct {
		name     string
		question func(cleaner.Plan) string
		plan     cleaner.Plan
		want     string
	}{
		{
			name:     "build output",
			question: BuildQuestion,
			plan:     cleaner.Plan{Build: builds, Dependencies: dependencies},
			want:     "Delete 3 build output folders (4.9 GB)? [y/N]",
		},
		{
			name:     "one build output folder",
			question: BuildQuestion,
			plan:     cleaner.Plan{Build: builds[:1]},
			want:     "Delete 1 build output folder (4.0 GB)? [y/N]",
		},
		{
			name:     "both at once",
			question: CombinedQuestion,
			plan:     cleaner.Plan{Build: builds, Dependencies: dependencies},
			want: "Delete 3 build output folders (4.9 GB) and 2 dependency folders (735 MB)? " +
				"You will need to download the dependencies again. [y/N]",
		},
		{
			name:     "one folder of each at once",
			question: CombinedQuestion,
			plan:     cleaner.Plan{Build: builds[:1], Dependencies: dependencies[:1]},
			want: "Delete 1 build output folder (4.0 GB) and 1 dependency folder (700 MB)? " +
				"You will need to download the dependencies again. [y/N]",
		},
		{
			name:     "dependencies after build output",
			question: DependencyQuestion,
			plan:     cleaner.Plan{Build: builds, Dependencies: dependencies},
			want:     "Also delete 2 dependency folders (735 MB)? You will need to download them again. [y/N]",
		},
		{
			name:     "one dependency folder after build output",
			question: DependencyQuestion,
			plan:     cleaner.Plan{Build: builds, Dependencies: dependencies[:1]},
			want:     "Also delete 1 dependency folder (700 MB)? You will need to download it again. [y/N]",
		},
		{
			name:     "only dependencies",
			question: DependencyQuestion,
			plan:     cleaner.Plan{Dependencies: dependencies},
			want:     "Delete 2 dependency folders (735 MB)? You will need to download them again. [y/N]",
		},
		{
			name:     "only one dependency folder",
			question: DependencyQuestion,
			plan:     cleaner.Plan{Dependencies: dependencies[1:]},
			want:     "Delete 1 dependency folder (35 MB)? You will need to download it again. [y/N]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.question(tt.plan))
		})
	}
}

func TestReport(t *testing.T) {
	t.Parallel()

	first := reportBuild("first", 4*reportGB)
	second := reportBuild("second", 9*reportGB/10)
	modules := reportDependency("modules", 700_000_000)
	vendor := reportDependency("vendor", 35_000_000)

	// Skipped by the scan itself, which Table shows and Report leaves out.
	tracked := reportBuild("tracked", 1)
	tracked.Reason = scanner.Reason{Message: "Git tracks files in it"}

	tests := []struct {
		name    string
		plan    cleaner.Plan
		results []cleaner.Result
		want    string
	}{
		{
			name: "dependencies not chosen",
			plan: cleaner.Plan{
				Build:        []scanner.Folder{first, second},
				Dependencies: []scanner.Folder{modules, vendor},
			},
			results: []cleaner.Result{
				reportResult(first, cleaner.OutcomeDeleted, ""),
				reportResult(second, cleaner.OutcomeDeleted, ""),
			},
			want: "Freed 4.9 GB. Kept 2 dependency folders.\n",
		},
		{
			name: "nothing chosen",
			plan: cleaner.Plan{
				Build:        []scanner.Folder{first},
				Dependencies: []scanner.Folder{modules},
			},
			want: "Freed 0 B. Kept 1 build output folder and 1 dependency folder.\n",
		},
		{
			name: "everything deleted",
			plan: cleaner.Plan{Dependencies: []scanner.Folder{modules}},
			results: []cleaner.Result{
				reportResult(modules, cleaner.OutcomeDeleted, ""),
			},
			want: "Freed 700 MB.\n",
		},
		{
			name: "the size of the second check counts",
			plan: cleaner.Plan{Build: []scanner.Folder{first}},
			results: []cleaner.Result{
				{Folder: first, Outcome: cleaner.OutcomeDeleted, Size: 2 * reportGB},
			},
			want: "Freed 2.0 GB.\n",
		},
		{
			name: "every way not to delete",
			plan: cleaner.Plan{
				Build:   []scanner.Folder{first, second, reportBuild("gone", 5), reportBuild("later", 6)},
				Skipped: []scanner.Folder{tracked},
			},
			results: []cleaner.Result{
				reportResult(first, cleaner.OutcomeFailed, "permission denied"),
				reportResult(second, cleaner.OutcomeSkipped, "a link now"),
				reportResult(reportBuild("gone", 5), cleaner.OutcomeGone, ""),
				reportResult(reportBuild("later", 6), cleaner.OutcomeNotReached, ""),
			},
			want: "SKIPPED\n" +
				"  " + reportShown("second") + ": a link now\n" +
				"\n" +
				"FAILED (these folders may be partly deleted)\n" +
				"  " + reportShown("first") + ": permission denied\n" +
				"\n" +
				"ALREADY GONE\n" +
				"  " + reportShown("gone") + "\n" +
				"\n" +
				"NOT REACHED (interrupted first)\n" +
				"  " + reportShown("later") + "\n" +
				"\n" +
				"Freed 0 B.\n",
		},
		{
			name: "only skips of the scan",
			plan: cleaner.Plan{Skipped: []scanner.Folder{tracked}},
			want: "Freed 0 B.\n",
		},
		{
			name: "names and reasons can't alter the terminal",
			plan: cleaner.Plan{Build: []scanner.Folder{reportBuild("a\x1b[2J\nb", 1)}},
			results: []cleaner.Result{
				reportResult(reportBuild("a\x1b[2J\nb", 1), cleaner.OutcomeFailed, "open a\r\u202eb: denied"),
			},
			want: "FAILED (these folders may be partly deleted)\n" +
				"  " + reportShown(`a\x1b[2J\nb`) + `: open a\r\u202eb: denied` + "\n" +
				"\n" +
				"Freed 0 B.\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder

			require.NoError(t, Report(&out, tt.plan, tt.results, reportHome))
			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestReportPreview(t *testing.T) {
	t.Parallel()

	first := reportBuild("first", 4*reportGB)
	second := reportBuild("second", 9*reportGB/10)
	modules := reportDependency("modules", 735_000_000)

	tests := []struct {
		name    string
		results []cleaner.Result
		want    string
	}{
		{
			name: "both kinds",
			results: []cleaner.Result{
				reportResult(first, cleaner.OutcomeWouldDelete, ""),
				reportResult(second, cleaner.OutcomeWouldDelete, ""),
				reportResult(modules, cleaner.OutcomeWouldDelete, ""),
			},
			want: "Would free 4.9 GB from 2 build output folders and 735 MB from 1 dependency folder. " +
				"Nothing was deleted.\n",
		},
		{
			name: "build output only",
			results: []cleaner.Result{
				reportResult(first, cleaner.OutcomeWouldDelete, ""),
				reportResult(second, cleaner.OutcomeSkipped, "a link now"),
			},
			want: "SKIPPED\n  " + reportShown("second") + ": a link now\n\n" +
				"Would free 4.0 GB from 1 build output folder. Nothing was deleted.\n",
		},
		{
			name: "dependencies only",
			results: []cleaner.Result{
				reportResult(modules, cleaner.OutcomeWouldDelete, ""),
			},
			want: "Would free 735 MB from 1 dependency folder. Nothing was deleted.\n",
		},
		{
			name: "nothing",
			want: "Would free 0 B. Nothing was deleted.\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder

			require.NoError(t, Preview(&out, tt.results, reportHome))
			assert.Equal(t, tt.want, out.String())
		})
	}
}

func TestReport_writeFails(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]func() error{
		"report":  func() error { return Report(reportFailingWriter{}, cleaner.Plan{}, nil, "") },
		"preview": func() error { return Preview(reportFailingWriter{}, nil, "") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := write()

			require.ErrorIs(t, err, errReport)
			require.ErrorContains(t, err, "writing report")
		})
	}
}
