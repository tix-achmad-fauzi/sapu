package output

// This file is the machine-readable form of what the commands print. Its types
// are a format that scripts read, so they are kept apart from those of the
// saved scan, which may change without breaking a script.

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/tix-achmad-fauzi/sapu/internal/cleaner"
	"github.com/tix-achmad-fauzi/sapu/internal/mapping"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

// schemaVersion is the version of every JSON document. Later changes only add
// fields, or raise it.
const schemaVersion = 1

// The values of "kind" in a JSON document.
const (
	jsonBuild      = "build"
	jsonDependency = "dependency"
)

// jsonKept is the status of a folder that a deletion found eligible and nobody
// chose to delete. A scan's folders are "eligible" or "skipped", and a chosen
// folder of a deletion has its cleaner.Outcome as its status.
const jsonKept = "kept"

// jsonListing is the document of "scan" and "list".
type jsonListing struct {
	SchemaVersion int           `json:"schema_version"`
	Root          string        `json:"root"`
	ScannedAt     string        `json:"scanned_at"`
	Folders       []jsonFolder  `json:"folders"`
	Totals        jsonTotals    `json:"totals"`
	Problems      []jsonProblem `json:"problems"`
}

// jsonDeletion is the document of "delete".
type jsonDeletion struct {
	jsonListing

	FreedBytes int64 `json:"freed_bytes"`
	DryRun     bool  `json:"dry_run"`
}

type jsonFolder struct {
	Path      string   `json:"path"`
	Project   string   `json:"project"`
	Types     []string `json:"types"`
	Kind      string   `json:"kind"`
	SizeBytes int64    `json:"size_bytes"`
	// LastChanged is null when the scan could not measure the folder.
	LastChanged *string `json:"last_changed"`
	Status      string  `json:"status"`
	Reason      *string `json:"reason"`
}

// jsonTotals are the sizes of the folders that the scan found eligible.
type jsonTotals struct {
	BuildBytes      int64 `json:"build_bytes"`
	DependencyBytes int64 `json:"dependency_bytes"`
}

type jsonProblem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// jsonMappings is the document of "mappings".
type jsonMappings struct {
	SchemaVersion int           `json:"schema_version"`
	UserFile      string        `json:"user_file"`
	Mappings      []jsonMapping `json:"mappings"`
}

// jsonMapping has the field names of mappings.yaml.
type jsonMapping struct {
	Name         string   `json:"name"`
	Source       string   `json:"source"`
	Markers      []string `json:"markers"`
	Outputs      []string `json:"outputs"`
	Dependencies []string `json:"dependencies"`
	RequireGit   bool     `json:"require_git"`
}

// MappingsJSON writes the active mappings as one JSON document, with the path of
// the user's file, which need not exist.
func MappingsJSON(w io.Writer, mappings []mapping.Mapping, userFile string) error {
	document := jsonMappings{
		SchemaVersion: schemaVersion,
		UserFile:      userFile,
		Mappings:      make([]jsonMapping, 0, len(mappings)),
	}

	for _, m := range mappings {
		document.Mappings = append(document.Mappings, jsonMapping{
			Name:   m.Name,
			Source: string(m.Source),
			// Copied onto an empty list: a user's entry may leave one out.
			Markers:      append([]string{}, m.Markers...),
			Outputs:      append([]string{}, m.Outputs...),
			Dependencies: append([]string{}, m.Dependencies...),
			RequireGit:   m.RequireGit,
		})
	}

	return writeJSON(w, document)
}

// ListingJSON writes a scan as one JSON document. The folders of the scan are
// those to show, in the order to show them.
func ListingJSON(w io.Writer, scan store.Scan) error {
	return writeJSON(w, listing(scan))
}

// DeletionJSON writes how a deletion ended, or with dryRun how it would end, as
// one JSON document. The folders of the scan are those the deletion was about,
// and results are those of the ones it chose.
func DeletionJSON(w io.Writer, scan store.Scan, results []cleaner.Result, dryRun bool) error {
	document := jsonDeletion{jsonListing: listing(scan), DryRun: dryRun}

	byPath := make(map[string]cleaner.Result, len(results))
	for _, result := range results {
		byPath[result.Folder.Path] = result

		if result.Outcome == cleaner.OutcomeDeleted {
			document.FreedBytes += result.Size
		}
	}

	// The listing has the folders of the scan, in the scan's order.
	for i, folder := range scan.Folders {
		entry := &document.Folders[i]

		result, chosen := byPath[folder.Path]

		switch {
		case chosen:
			entry.Status, entry.Reason = string(result.Outcome), optional(result.Reason)

			// Measured again just before, without what was deleted from inside it
			// first.
			if result.Outcome == cleaner.OutcomeDeleted || result.Outcome == cleaner.OutcomeWouldDelete {
				entry.SizeBytes = result.Size
			}
		// One that the scan found eligible and nobody chose to delete.
		case folder.Status == scanner.StatusEligible:
			entry.Status = jsonKept
		}
	}

	return writeJSON(w, document)
}

// listing turns a scan into its document. No list in it is nil, so that an empty
// one is written as [].
func listing(scan store.Scan) jsonListing {
	document := jsonListing{
		SchemaVersion: schemaVersion,
		Root:          scan.Root,
		ScannedAt:     formatTime(scan.ScannedAt),
		Folders:       make([]jsonFolder, 0, len(scan.Folders)),
		Problems:      make([]jsonProblem, 0, len(scan.Problems)),
	}

	for _, folder := range scan.Folders {
		entry := jsonFolder{
			Path:      folder.Path,
			Project:   folder.Project,
			Types:     append([]string{}, folder.Types...),
			Kind:      jsonBuild,
			SizeBytes: folder.Size,
			Status:    string(scanner.StatusSkipped),
			Reason:    optional(folder.Reason.Message),
		}

		if folder.Kind == scanner.KindDependency {
			entry.Kind = jsonDependency
		}

		if !folder.LastChanged.IsZero() {
			entry.LastChanged = optional(formatTime(folder.LastChanged))
		}

		// As in the table, only a folder that is marked eligible counts as one.
		if folder.Status == scanner.StatusEligible {
			entry.Status = string(scanner.StatusEligible)

			if folder.Kind == scanner.KindDependency {
				document.Totals.DependencyBytes += folder.Size
			} else {
				document.Totals.BuildBytes += folder.Size
			}
		}

		document.Folders = append(document.Folders, entry)
	}

	for _, problem := range scan.Problems {
		document.Problems = append(document.Problems, jsonProblem{Path: problem.Path, Message: problem.Message})
	}

	return document
}

// formatTime writes a time in RFC 3339, in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// optional is nil for no text, which is written as null.
func optional(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

// writeJSON writes one document, in a single write once it is whole.
func writeJSON(w io.Writer, document any) error {
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("writing JSON: %w", err)
	}

	if _, err := w.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("writing JSON: %w", err)
	}

	return nil
}
