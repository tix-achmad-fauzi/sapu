package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const promptText = "Delete 3 build output folders (4.9 GB)? [y/N]"

var errPromptBroken = errors.New("broken")

// promptWriter fails on the write with the number failOn, counted from 1.
type promptWriter struct {
	failOn, writes int
	written        strings.Builder
}

func (w *promptWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failOn {
		return 0, errPromptBroken
	}

	return w.written.Write(p)
}

func TestPrompt(t *testing.T) {
	t.Parallel()

	const (
		asked = promptText + " "
		ended = asked + "\n"
	)

	padded := strings.Repeat(" ", maxAnswer-1) + "y"

	tests := []struct {
		name  string
		input io.Reader
		want  bool
		shown string
	}{
		{name: "y", input: strings.NewReader("y\n"), want: true, shown: asked},
		{name: "yes", input: strings.NewReader("yes\n"), want: true, shown: asked},
		{name: "upper case y", input: strings.NewReader("Y\n"), want: true, shown: asked},
		{name: "mixed case yes", input: strings.NewReader("YeS\n"), want: true, shown: asked},
		{name: "spaces and a Windows line break", input: strings.NewReader(" \tyes \r\n"), want: true, shown: asked},
		{name: "line and end of input at once", input: iotest.DataErrReader(strings.NewReader("y\n")), want: true, shown: asked},
		{name: "longest line", input: strings.NewReader(padded + "\n"), want: true, shown: asked},
		{name: "n", input: strings.NewReader("n\n"), shown: asked},
		{name: "no", input: strings.NewReader("no\n"), shown: asked},
		{name: "yep", input: strings.NewReader("yep\n"), shown: asked},
		{name: "y and more", input: strings.NewReader("y n\n"), shown: asked},
		{name: "a letter that only folds to s", input: strings.NewReader("yeſ\n"), shown: asked},
		{name: "empty line", input: strings.NewReader("\n"), shown: asked},
		{name: "line too long by one", input: strings.NewReader(" " + padded + "\n"), shown: asked},
		{name: "long line that starts with yes", input: strings.NewReader("y" + strings.Repeat(" ", 4096) + "\n"), shown: asked},
		{name: "end of input", input: strings.NewReader(""), shown: ended},
		{name: "y without a line break", input: strings.NewReader("y"), shown: ended},
		{name: "y and end of input at once", input: iotest.DataErrReader(strings.NewReader("y")), shown: ended},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// synctest keeps the wait at the end of input off the real clock.
			synctest.Test(t, func(t *testing.T) {
				var out strings.Builder

				got, err := ask(t.Context(), &out, tt.input, promptText)

				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
				assert.Equal(t, tt.shown, out.String())
			})
		})
	}
}

// The input is all there at once, as when it is piped.
func TestPrompt_twoQuestions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		input         string
		first, second bool
	}{
		{name: "yes then no", input: "y\nn\n", first: true},
		{name: "no then yes", input: "n\ny\n", second: true},
		{name: "yes twice", input: "yes\ny\n", first: true, second: true},
		{name: "one answer only", input: "y\n", first: true},
		{name: "rest of a long line answers nothing", input: strings.Repeat("x", maxAnswer+1) + "y\nn\n"},
		{name: "answer after a long line", input: strings.Repeat("x", 4096) + "\ny\n", second: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				in := strings.NewReader(tt.input)

				first, err := ask(t.Context(), io.Discard, in, promptText)
				require.NoError(t, err)

				second, err := ask(t.Context(), io.Discard, in, promptText)
				require.NoError(t, err)

				assert.Equal(t, tt.first, first, "first")
				assert.Equal(t, tt.second, second, "second")
			})
		})
	}
}

func TestPrompt_errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		readErr error
		failOn  int
		message string
		unread  int
	}{
		{name: "question not written", input: "y\n", failOn: 1, message: "asking a question", unread: 2},
		{name: "line break not written", input: "y", failOn: 2, message: "asking a question"},
		{name: "input can't be read", readErr: errPromptBroken, message: "reading the answer"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				text := strings.NewReader(tt.input)

				var in io.Reader = text
				if tt.readErr != nil {
					in = iotest.ErrReader(tt.readErr)
				}

				got, err := ask(t.Context(), &promptWriter{failOn: tt.failOn}, in, promptText)

				require.ErrorIs(t, err, errPromptBroken)
				require.ErrorContains(t, err, tt.message)
				assert.False(t, got)
				assert.Equal(t, tt.unread, text.Len())
			})
		})
	}
}

func TestPrompt_cancelledBefore(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var out strings.Builder

	in := strings.NewReader("y\n")

	got, err := ask(ctx, &out, in, promptText)

	require.NoError(t, err)
	assert.False(t, got)
	assert.Empty(t, out.String())
	assert.Equal(t, 2, in.Len())
}

// The end of input answers no after interruptWait, or at once when an interrupt
// comes first, as it does after Ctrl+C on Windows.
func TestPrompt_endOfInputWaitsForAnInterrupt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// cancelAfter is when the interrupt comes; 0 is never.
		cancelAfter time.Duration
		took        time.Duration
		interrupted bool
	}{
		{name: "no interrupt", took: interruptWait},
		{name: "interrupt shortly after", cancelAfter: time.Millisecond, took: time.Millisecond, interrupted: true},
		{
			name:        "interrupt at the last moment",
			cancelAfter: interruptWait - time.Nanosecond,
			took:        interruptWait - time.Nanosecond,
			interrupted: true,
		},
		{name: "interrupt too late", cancelAfter: interruptWait + time.Nanosecond, took: interruptWait},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				if tt.cancelAfter > 0 {
					time.AfterFunc(tt.cancelAfter, cancel)
				}

				start := time.Now()

				got, err := ask(ctx, io.Discard, strings.NewReader(""), promptText)

				require.NoError(t, err)
				assert.False(t, got)
				assert.Equal(t, tt.took, time.Since(start))
				assert.Equal(t, tt.interrupted, ctx.Err() != nil)

				// Past the timer, so that it is not left behind.
				time.Sleep(2 * interruptWait)
			})
		})
	}
}

// synctest fails the test if the reading goroutine has not ended with it.
func TestPrompt_cancelledWhileWaiting(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		in, typing := io.Pipe()

		var (
			out  strings.Builder
			got  bool
			err  error
			done = make(chan struct{})
		)

		go func() {
			defer close(done)

			got, err = ask(ctx, &out, in, promptText)
		}()

		synctest.Wait()
		cancel()
		<-done

		require.NoError(t, err)
		assert.False(t, got)
		assert.Equal(t, promptText+" \n", out.String())

		// What is typed afterwards: the abandoned read takes one byte and stops.
		go func() {
			_, _ = io.WriteString(typing, "yz")
			_ = typing.Close()
		}()

		synctest.Wait()

		rest, readErr := io.ReadAll(in)
		require.NoError(t, readErr)
		assert.Equal(t, "z", string(rest))
	})
}

func TestPromptConclude_cancelWins(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got, err := conclude(ctx, io.Discard, reply{line: "y"})

	require.NoError(t, err)
	assert.False(t, got)
}

// Not parallel: it replaces os.Stdin. A terminal can't be had in a test, so only
// the two inputs that must not count as one are tried.
//
//nolint:paralleltest // It replaces os.Stdin.
func TestPromptStdinIsTerminal(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "input"))
	require.NoError(t, err)

	null, err := os.Open(os.DevNull)
	require.NoError(t, err)

	stdin := os.Stdin

	t.Cleanup(func() {
		os.Stdin = stdin

		assert.NoError(t, file.Close())
		assert.NoError(t, null.Close())
	})

	for name, input := range map[string]*os.File{"a file": file, "the null device": null} {
		os.Stdin = input

		assert.False(t, stdinIsTerminal(), name)
	}
}
