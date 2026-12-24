package cmd_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tix-achmad-fauzi/sapu/cmd"
)

func TestExecute(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no arguments prints help", args: []string{}, wantStdout: "Usage:\n  sapu"},
		// Under go test, os.Args holds -test.* flags that sapu would refuse.
		{name: "nil arguments do not read os.Args", args: nil, wantStdout: "Usage:\n  sapu"},
		{name: "help flag prints help", args: []string{"--help"}, wantStdout: "Usage:\n  sapu"},
		{name: "unknown command fails", args: []string{"bogus"}, wantCode: 1, wantStderr: `unknown command "bogus"`},
		{name: "unknown flag fails", args: []string{"--bogus"}, wantCode: 1, wantStderr: "unknown flag: --bogus"},
		{name: "error text is escaped", args: []string{"--a\x1bb"}, wantCode: 1, wantStderr: `unknown flag: --a\x1bb`},
		{name: "help lists scan", args: []string{"--help"}, wantStdout: "scan "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := assert.New(t)

			var stdout, stderr bytes.Buffer

			code := cmd.Execute(t.Context(), tt.args, &stdout, &stderr)

			is.Equal(tt.wantCode, code)

			if tt.wantStdout == "" {
				is.Empty(stdout.String())
			} else {
				is.Contains(stdout.String(), tt.wantStdout)
			}

			if tt.wantStderr == "" {
				is.Empty(stderr.String())
			} else {
				is.Contains(stderr.String(), tt.wantStderr)
				is.NotContains(stderr.String(), "Usage:")
			}
		})
	}
}
