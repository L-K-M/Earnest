package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinaryHelp(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "earnest")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-p=2")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, argument := range []string{"help", "--help", "-h"} {
		t.Run(argument, func(t *testing.T) {
			command := exec.Command(binary, argument)
			command.Env = append(os.Environ(),
				"EARNEST_DATABASE_URL=", "EARNEST_SECRET_KEY=", "EARNEST_HTTP_ADDR=",
				"EARNEST_BASE_URL=", "EARNEST_CONTENT_ORIGIN=")
			output, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("help exited with an error: %v\n%s", err, output)
			}
			for _, want := range []string{"usage: earnest <command>", "entries list", "user create|passwd", "generation rotate"} {
				if !strings.Contains(string(output), want) {
					t.Fatalf("help does not mention %q:\n%s", want, output)
				}
			}
		})
	}
}
