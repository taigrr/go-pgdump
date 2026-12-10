package pgdump

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDumpCommandsPassLiteralArgumentsAndPassword(t *testing.T) {
	// Emit NUL-delimited arguments so whitespace and empty values remain visible.
	binary := filepath.Join(t.TempDir(), "dump command")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\0' \"$PGPASSWORD\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	originalDump, originalDumpAll := pgDumpPath, pgDumpAllPath
	pgDumpPath, pgDumpAllPath = binary, binary
	t.Cleanup(func() { pgDumpPath, pgDumpAllPath = originalDump, originalDumpAll })
	t.Setenv("PGPASSWORD", "inherited password")

	for _, test := range []struct {
		name     string
		database string
		password string
		all      bool
	}{
		{name: "database explicit password", database: "app db; $(exit 9)", password: "override $password"},
		{name: "database inherited password", database: "app db"},
		{name: "database environment default"},
		{name: "cluster explicit password", password: "override $password", all: true},
		{name: "cluster inherited password", all: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			opts := Opts{
				Host: "host with spaces", Port: "5433", User: "user; exit 9",
				Password: test.password, ExtraArgs: []string{"--schema=public space", "", "$(exit 9)"},
			}
			var reader io.ReadCloser
			var err error
			if test.all {
				reader, err = DumpAll(context.Background(), opts)
			} else {
				reader, err = DumpDB(context.Background(), test.database, opts)
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { mustClose(t, "command reader", reader) })
			output, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			password := test.password
			if password == "" {
				password = "inherited password"
			}
			want := []string{password, "-h", opts.Host, "-p", opts.Port, "-U", opts.User}
			if !test.all && test.database != "" {
				want = append(want, "-d", test.database)
			}
			want = append(want, opts.ExtraArgs...)
			got := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("child environment and arguments = %q, want %q", got, want)
			}
			if got := os.Getenv("PGPASSWORD"); got != "inherited password" {
				t.Fatalf("parent password changed: %q", got)
			}
		})
	}
}
