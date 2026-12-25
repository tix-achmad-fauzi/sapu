package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

// maxAnswer is the length in bytes of the longest line that can be a yes.
const maxAnswer = 64

// interruptWait is how long ask waits for an interrupt once the input has ended.
const interruptWait = 500 * time.Millisecond

// reply is one line of input, without its line break, or why there is none.
type reply struct {
	line string
	err  error
}

// stdinIsTerminal says whether stdin is a terminal, where a person can answer a
// question. A command takes it as a func() bool, so that tests can replace it.
func stdinIsTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// ask writes the question to out and reads one line from in. Only "y" or "yes",
// in any case and with spaces around, is a yes. Any other line, the end of the
// input or a cancelled ctx is a no. An error also means no. At the end of the
// input, the no comes after interruptWait, or as soon as ctx is done.
//
// Nothing after the line is read, so the next question finds its own answer.
func ask(ctx context.Context, out io.Writer, in io.Reader, question string) (bool, error) {
	if ctx.Err() != nil {
		return false, nil //nolint:nilerr // An interrupt answers no; it isn't a failure.
	}

	if _, err := io.WriteString(out, question+" "); err != nil {
		return false, fmt.Errorf("asking a question: %w", err)
	}

	// A read can't be cancelled, so another goroutine does it and ask stops
	// waiting instead. That goroutine ends when its read returns: it then finds
	// ctx done and reads no further, and the buffer lets it send without a
	// receiver. A read that never returns ends with the process.
	replies := make(chan reply, 1)

	go func() {
		line, err := readLine(ctx, in)
		replies <- reply{line: line, err: err}
	}()

	var got reply

	select {
	case <-ctx.Done():
	case got = <-replies:
	}

	return conclude(ctx, out, got)
}

// conclude turns what was read into the answer. It looks at ctx again, because
// with both a line and a cancel at hand, select picks either.
func conclude(ctx context.Context, out io.Writer, got reply) (bool, error) {
	// On Windows, Ctrl+C ends a console read just as the end of the input does,
	// and ctx is cancelled a moment later, from another thread. Without this
	// wait the caller would take it for a plain no and carry on, and a "y" given
	// before would start the deletion that Ctrl+C was meant to stop.
	if errors.Is(got.err, io.EOF) {
		select {
		case <-ctx.Done():
		case <-time.After(interruptWait):
		}
	}

	cancelled := ctx.Err() != nil
	if !cancelled && got.err == nil {
		answer := strings.ToLower(strings.TrimSpace(got.line))

		return answer == "y" || answer == "yes", nil
	}

	// No line was finished, so the question's own line is still open.
	if _, err := io.WriteString(out, "\n"); err != nil {
		return false, fmt.Errorf("asking a question: %w", err)
	}

	if cancelled || errors.Is(got.err, io.EOF) {
		return false, nil //nolint:nilerr // Both answer no; neither is a failure.
	}

	return false, fmt.Errorf("reading the answer: %w", got.err)
}

// readLine reads in up to the next line break, one byte at a time so that it
// takes nothing that follows. A line longer than maxAnswer is read to its end,
// so that its rest can't answer the next question, and returned as empty. Input
// that ends without a line break gives an error, whatever came before.
func readLine(ctx context.Context, in io.Reader) (string, error) {
	var line []byte

	next := make([]byte, 1)

	for ctx.Err() == nil {
		n, err := in.Read(next)

		if n > 0 {
			if next[0] == '\n' {
				if len(line) > maxAnswer {
					return "", nil
				}

				return string(line), nil
			}

			// One byte more than the limit shows that the line is too long.
			if len(line) <= maxAnswer {
				line = append(line, next[0])
			}
		}

		if err != nil {
			return "", err
		}
	}

	return "", ctx.Err()
}
