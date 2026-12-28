// Package store saves the last scan and loads it again.
//
// The saved scan only informs. It is never permission to delete anything.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"time"

	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
)

const (
	folderName = "sapu"
	fileName   = "last-scan.json"
	// formatVersion changes when an older sapu could no longer read the file.
	formatVersion = 2

	kindBuild      = "build"
	kindDependency = "dependency"

	// retryLimit is how long replacing the file is tried while it is in use, and
	// retryMaxWait the longest pause between two tries.
	retryLimit   = 2 * time.Second
	retryMaxWait = 50 * time.Millisecond

	// errSharingViolation is the Windows error for a file that is open elsewhere.
	errSharingViolation = syscall.Errno(32)
)

// ErrNoScan is the error of Load when no scan has been saved.
var ErrNoScan = errors.New("no saved scan: run `sapu scan` first")

// ErrScanChanged is the error of RemoveFolders when the saved scan is another one
// than the folders were taken from.
var ErrScanChanged = errors.New("another scan has been saved meanwhile")

// Scan is the result of one scan, as it is kept between runs.
type Scan struct {
	// ScannedAt is when the scan was made.
	ScannedAt time.Time
	// Root is the scanned folder.
	Root string
	// Types is the type filter of the scan, empty without one.
	Types []string
	// Folders are the matches, each with its verdict.
	Folders []scanner.Folder
	// Problems are the folders that could not be read or checked, so that a
	// later look doesn't take an incomplete scan for a complete one.
	Problems []Problem
}

// Problem is a folder that a scan could not read or check.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// savedScan is the layout of the file.
type savedScan struct {
	Version   int           `json:"version"`
	ScannedAt time.Time     `json:"scanned_at"`
	Root      string        `json:"root"`
	Types     []string      `json:"types"`
	Folders   []savedFolder `json:"folders"`
	Problems  []Problem     `json:"problems"`
}

type savedFolder struct {
	Path        string         `json:"path"`
	Module      string         `json:"module"`
	Project     string         `json:"project"`
	Evidence    string         `json:"evidence"`
	Types       []string       `json:"types"`
	Kind        string         `json:"kind"`
	RequiresGit bool           `json:"requires_git"`
	Size        int64          `json:"size"`
	LastChanged time.Time      `json:"last_changed"`
	Status      scanner.Status `json:"status"`
	Reason      *savedReason   `json:"reason"`
}

type savedReason struct {
	Code    scanner.ReasonCode `json:"code"`
	Message string             `json:"message"`
}

// Save replaces the saved scan below the user's cache folder cacheDir. On an
// error the scan saved before is left as it was.
func Save(cacheDir string, scan Scan) error {
	path, err := scanPath(cacheDir)
	if err != nil {
		return fmt.Errorf("saving the scan: %w", err)
	}

	data, err := encode(scan)
	if err != nil {
		return fmt.Errorf("saving the scan: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("saving the scan: %w", err)
	}

	// MkdirAll leaves the permissions of an existing folder as they are.
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // a folder needs the execute bit
		return fmt.Errorf("saving the scan: %w", err)
	}

	if err := replace(path, data); err != nil {
		return fmt.Errorf("saving the scan: %w", err)
	}

	return nil
}

// Load reads the saved scan below the user's cache folder cacheDir. It fails with
// ErrNoScan when there is none.
func Load(cacheDir string) (Scan, error) {
	path, err := scanPath(cacheDir)
	if err != nil {
		return Scan{}, fmt.Errorf("loading the scan: %w", err)
	}

	data, err := os.ReadFile(path) //nolint:gosec // the path is fixed below the cache folder
	if errors.Is(err, fs.ErrNotExist) {
		return Scan{}, ErrNoScan
	}

	var scan Scan
	if err == nil {
		scan, err = decode(data)
	}

	if err != nil {
		return Scan{}, fmt.Errorf("loading the scan from %s: %w; run `sapu scan` again", path, err)
	}

	return scan, nil
}

// RemoveFolders takes the folders at paths, which have been deleted, out of the
// saved scan below cacheDir, and keeps the rest of it. used is the scan they were
// taken from. A saved scan of another time or root replaced it, and is left as it
// is, with ErrScanChanged. On any error the saved scan is unchanged.
func RemoveFolders(cacheDir string, used Scan, paths []string) error {
	saved, err := Load(cacheDir)
	if err != nil {
		return fmt.Errorf("updating the saved scan: %w", err)
	}

	// Equal compares the instant, whatever the time zone it is written in.
	if !saved.ScannedAt.Equal(used.ScannedAt) || saved.Root != used.Root {
		return fmt.Errorf("updating the saved scan: %w", ErrScanChanged)
	}

	// Taken from the saved folders, not from used, so that the folders another
	// run removed from this scan stay removed.
	saved.Folders = slices.DeleteFunc(saved.Folders, func(folder scanner.Folder) bool {
		return slices.Contains(paths, folder.Path)
	})

	if err := Save(cacheDir, saved); err != nil {
		return fmt.Errorf("updating the saved scan: %w", err)
	}

	return nil
}

// scanPath is the path of the saved scan.
func scanPath(cacheDir string) (string, error) {
	// An empty folder would mean one below the current folder.
	if cacheDir == "" {
		return "", errors.New("no cache folder")
	}

	return filepath.Join(cacheDir, folderName, fileName), nil
}

// replace writes data to a temporary file next to path and renames it over path,
// so that path never holds half a scan.
func replace(path string, data []byte) (err error) {
	// The file is created with permission 0600.
	file, err := os.CreateTemp(filepath.Dir(path), fileName+".*.tmp")
	if err != nil {
		return err
	}

	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(file.Name()))
		}
	}()

	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}

	return retry(
		func() error { return os.Rename(file.Name(), path) },
		func(err error) bool { return inUse(runtime.GOOS, err) },
	)
}

// retry runs operation until it succeeds, fails with an error that again refuses,
// or has been tried for retryLimit. It returns the last error.
func retry(operation func() error, again func(error) bool) error {
	start := time.Now()

	for wait := time.Millisecond; ; wait = min(2*wait, retryMaxWait) {
		err := operation()
		if err == nil || !again(err) || time.Since(start) >= retryLimit {
			return err
		}

		time.Sleep(wait)
	}
}

// inUse reports whether err can mean that another program has the file open just
// now. Only Windows then refuses to replace it, for as long as another sapu is
// saving or loading the scan.
func inUse(goos string, err error) bool {
	return goos == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, errSharingViolation))
}

// encode returns the file's content. It refuses a scan that decode would.
func encode(scan Scan) ([]byte, error) {
	saved := savedScan{
		Version:   formatVersion,
		ScannedAt: scan.ScannedAt.UTC(),
		Root:      scan.Root,
		// Never nil, so that an empty list is written as [].
		Types:    append([]string{}, scan.Types...),
		Folders:  make([]savedFolder, 0, len(scan.Folders)),
		Problems: append([]Problem{}, scan.Problems...),
	}

	for _, folder := range scan.Folders {
		saved.Folders = append(saved.Folders, toSaved(folder))
	}

	if err := saved.check(); err != nil {
		return nil, err
	}

	return json.MarshalIndent(saved, "", "  ")
}

// decode reads the content of the file.
func decode(data []byte) (Scan, error) {
	// The version is read first: another version may have other field types.
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return Scan{}, fmt.Errorf("the file is damaged: %w", err)
	}

	if header.Version != formatVersion {
		return Scan{}, fmt.Errorf("format version %d is not supported", header.Version)
	}

	var saved savedScan
	if err := json.Unmarshal(data, &saved); err != nil {
		return Scan{}, fmt.Errorf("the file is damaged: %w", err)
	}

	if err := saved.check(); err != nil {
		return Scan{}, fmt.Errorf("the file is damaged: %w", err)
	}

	scan := Scan{
		ScannedAt: saved.ScannedAt,
		Root:      saved.Root,
		Types:     append([]string(nil), saved.Types...),
		Problems:  append([]Problem(nil), saved.Problems...),
	}
	for _, folder := range saved.Folders {
		scan.Folders = append(scan.Folders, folder.folder())
	}

	return scan, nil
}

// check reports the first thing missing from a scan that its readers rely on.
func (s savedScan) check() error {
	switch {
	case s.Root == "":
		return errors.New("the scanned folder is missing")
	case s.ScannedAt.IsZero():
		return errors.New("the time of the scan is missing")
	}

	for _, folder := range s.Folders {
		if err := folder.check(); err != nil {
			return fmt.Errorf("folder %q: %w", folder.Path, err)
		}
	}

	return s.checkProblems()
}

func (s savedScan) checkProblems() error {
	// An empty list says the scan had none. No list says nothing.
	if s.Problems == nil {
		return errors.New("the list of problems is missing")
	}

	for _, problem := range s.Problems {
		switch {
		case problem.Path == "":
			return errors.New("a problem has no path")
		case problem.Message == "":
			return fmt.Errorf("problem at %q: no message", problem.Path)
		}
	}

	return nil
}

func (f savedFolder) check() error {
	switch {
	case f.Path == "":
		return errors.New("no path")
	case f.Project == "":
		return errors.New("no project")
	case f.Evidence == "":
		return errors.New("no evidence")
	case len(f.Types) == 0:
		return errors.New("no type")
	case f.Kind != kindBuild && f.Kind != kindDependency:
		return fmt.Errorf("unknown kind %q", f.Kind)
	case f.Status == scanner.StatusEligible && f.Reason == nil:
		return nil
	case f.Status == scanner.StatusSkipped && f.Reason != nil:
		return nil
	default:
		return fmt.Errorf("status %q does not fit its reason", f.Status)
	}
}

func toSaved(f scanner.Folder) savedFolder {
	saved := savedFolder{
		Path:        f.Path,
		Module:      f.Module,
		Project:     f.Project,
		Evidence:    f.Evidence,
		Types:       f.Types,
		RequiresGit: f.RequiresGit,
		Size:        f.Size,
		LastChanged: f.LastChanged.UTC(),
		Status:      f.Status,
	}

	// Any other kind stays empty, which check refuses.
	switch f.Kind {
	case scanner.KindBuild:
		saved.Kind = kindBuild
	case scanner.KindDependency:
		saved.Kind = kindDependency
	}

	if f.Reason != (scanner.Reason{}) {
		saved.Reason = &savedReason{Code: f.Reason.Code, Message: f.Reason.Message}
	}

	return saved
}

// folder turns a checked entry back into a folder.
func (f savedFolder) folder() scanner.Folder {
	folder := scanner.Folder{
		Path:        f.Path,
		Module:      f.Module,
		Project:     f.Project,
		Evidence:    f.Evidence,
		Types:       f.Types,
		Kind:        scanner.KindBuild,
		RequiresGit: f.RequiresGit,
		Size:        f.Size,
		LastChanged: f.LastChanged,
		Status:      f.Status,
	}

	if f.Kind == kindDependency {
		folder.Kind = scanner.KindDependency
	}

	if f.Reason != nil {
		folder.Reason = scanner.Reason{Code: f.Reason.Code, Message: f.Reason.Message}
	}

	return folder
}
