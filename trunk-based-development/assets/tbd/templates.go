package main

import (
	"bytes"
	"embed"
)

//go:embed all:templates
var embeddedTemplates embed.FS

type managedTemplate struct {
	src      string
	dst      string
	mustExec bool
	allowFit bool
}

var managedTemplates = []managedTemplate{
	{src: "templates/shim/tbd", dst: ".tbd/bin/tbd", mustExec: true},
	{src: "templates/shim/ensure-gh", dst: ".tbd/bin/ensure-gh", mustExec: true},
	{src: "templates/githooks/commit-msg", dst: ".githooks/commit-msg", mustExec: true},
	{src: "templates/githooks/pre-push", dst: ".githooks/pre-push", mustExec: true},
	{src: "templates/tbd/checkpoints.txt", dst: ".tbd/checkpoints.txt"},
	{src: "templates/tbd/flags", dst: ".tbd/flags", allowFit: true},
	{src: "templates/tbd/quarantine", dst: ".tbd/quarantine", allowFit: true},
	{src: "templates/workflows/tbd-queue.yaml", dst: ".github/workflows/tbd-queue.yaml", allowFit: true},
	{src: "templates/workflows/tbd-approve.yaml", dst: ".github/workflows/tbd-approve.yaml", allowFit: true},
	{src: "templates/workflows/tbd-trunk.yaml", dst: ".github/workflows/tbd-trunk.yaml", allowFit: true},
	{src: "templates/workflows/tbd-guard.yaml", dst: ".github/workflows/tbd-guard.yaml", allowFit: true},
	{src: "templates/workflows/tbd-audit.yaml", dst: ".github/workflows/tbd-audit.yaml", allowFit: true},
}

// readTemplate returns a template with LF line ends. A tbd that was built in a Windows checkout has CRLF in it.
func readTemplate(name string) ([]byte, error) {
	data, err := embeddedTemplates.ReadFile(name)
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), err
}
