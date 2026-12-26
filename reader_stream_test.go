package pgdump

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Both streams exceed typical pipe capacity to catch truncation and deadlocks.
func TestDumpReaderLargeBinaryStreams(t *testing.T) {
	payload := bytes.Repeat([]byte{0, 1, '\n', '\r', 127, 128, 255}, 32768)
	diagnostic := strings.Repeat("dump diagnostic\n", 8192)
	directory := t.TempDir()
	stdoutPath := filepath.Join(directory, "stdout")
	stderrPath := filepath.Join(directory, "stderr")
	for path, content := range map[string][]byte{
		stdoutPath: payload,
		stderrPath: []byte(diagnostic),
	} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, exitCode := range []string{"0", "7"} {
		t.Run("exit_"+exitCode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c",
				`cat "$1"; cat "$2" >&2; exit "$3"`, "dump", stdoutPath, stderrPath, exitCode)
			reader, err := startDump(cmd)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cancel(); _ = reader.Close() })
			// Small reads exercise forwarding across many read boundaries.
			var output bytes.Buffer
			if _, err := io.CopyBuffer(&outputOnlyWriter{&output}, reader, make([]byte, 113)); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(output.Bytes(), payload) {
				t.Fatalf("binary output differs: got %d bytes, want %d", output.Len(), len(payload))
			}
			closeErr := reader.Close()
			if ctx.Err() != nil {
				t.Fatalf("process exceeded deadline: %v", ctx.Err())
			}
			if exitCode == "0" {
				if closeErr != nil {
					t.Fatalf("successful process with stderr: %v", closeErr)
				}
			} else {
				var exitErr *exec.ExitError
				if !errors.As(closeErr, &exitErr) || exitErr.ExitCode() != 7 {
					t.Fatalf("Close = %v, want exit status 7", closeErr)
				}
				if !strings.Contains(closeErr.Error(), strings.TrimSpace(diagnostic)) {
					t.Fatal("Close did not preserve the complete diagnostic")
				}
			}
			if cmd.ProcessState == nil {
				t.Fatal("Close did not reap the process")
			}
		})
	}
}

// Hide bytes.Buffer.ReadFrom so io.CopyBuffer uses the supplied small buffer.
type outputOnlyWriter struct{ io.Writer }
