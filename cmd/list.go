package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/tix-achmad-fauzi/sapu/internal/output"
	"github.com/tix-achmad-fauzi/sapu/internal/scanner"
	"github.com/tix-achmad-fauzi/sapu/internal/store"
)

func newListCmd() *cobra.Command {
	var types []string

	list := &cobra.Command{
		Use:   "list",
		Short: "Show the last scan again, without searching the disk",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runList(cmd, types)
		},
	}
	addTypeFlag(list, &types)

	return list
}

func runList(cmd *cobra.Command, values []string) error {
	_, types, err := typeFilter(cmd, values)
	if err != nil {
		return err
	}

	scan, err := loadScan()
	if err != nil {
		return err
	}

	if err := writeHeader(cmd.OutOrStdout(), scan); err != nil {
		return err
	}

	folders := scanner.FilterTypes(scan.Folders, types)
	if err := output.Table(cmd.OutOrStdout(), folders, homeDir(), time.Now()); err != nil {
		return err
	}

	// All of them, whatever the types: an unreadable folder could have held any.
	printProblems(cmd, scan.Problems)

	return nil
}

// loadScan reads the saved scan from the user's cache folder.
func loadScan() (store.Scan, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return store.Scan{}, fmt.Errorf("loading the scan: %w", err)
	}

	return store.Load(cacheDir)
}

// writeHeader says when and where the saved scan was made, and whether it
// looked for some types only.
func writeHeader(w io.Writer, scan store.Scan) error {
	header := fmt.Sprintf("Scanned %s on %s\n",
		output.Escape(scan.Root), scan.ScannedAt.Local().Format("2006-01-02 15:04"))

	if len(scan.Types) > 0 {
		header += fmt.Sprintf("Only these types were scanned: %s\n", output.Escape(strings.Join(scan.Types, ", ")))
	}

	if _, err := io.WriteString(w, header+"\n"); err != nil {
		return fmt.Errorf("writing the scan's date: %w", err)
	}

	return nil
}
