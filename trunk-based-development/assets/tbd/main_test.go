package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunCLI(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if rc := run([]string{"version"}, strings.NewReader(""), &stdout, &stderr); rc != 0 {
		t.Fatalf("version rc=%d stderr=%q", rc, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "tbd ") {
		t.Errorf("unexpected version output: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if rc := run(nil, strings.NewReader(""), &stdout, &stderr); rc != 2 {
		t.Errorf("no args rc=%d, want 2", rc)
	}

	stdout.Reset()
	stderr.Reset()
	if rc := run([]string{"unknown"}, strings.NewReader(""), &stdout, &stderr); rc != 2 {
		t.Errorf("unknown rc=%d, want 2", rc)
	}

	stdout.Reset()
	stderr.Reset()
	if rc := run([]string{"guard-tool"}, strings.NewReader("{bad json"), &stdout, &stderr); rc != 2 {
		t.Errorf("malformed json rc=%d, want 2", rc)
	}
}
