package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

type httpAnswer struct {
	status      int
	link, body  string
	contentType string
}

// serveHTTP answers requests on this machine, and returns the address. tbd does without net/http, in its tests too.
func serveHTTP(t *testing.T, answer func(method, path, body string) httpAnswer) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				method, path, body := readHTTPRequest(bufio.NewReader(conn))
				a := answer(method, path, body)
				if a.link != "" {
					a.link = "Link: " + a.link + "\r\n"
				}
				fmt.Fprintf(conn, "HTTP/1.1 %d Answer\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n%s\r\n%s",
					a.status, a.contentType, len(a.body), a.link, a.body)
			}()
		}
	}()
	return "http://" + listener.Addr().String()
}

func readHTTPRequest(raw *bufio.Reader) (method, path, body string) {
	text := textproto.NewReader(raw)
	line, _ := text.ReadLine()
	method, rest, _ := strings.Cut(line, " ")
	path, _, _ = strings.Cut(rest, " ")
	header, _ := text.ReadMIMEHeader()
	var read strings.Builder
	if header.Get("Transfer-Encoding") != "chunked" {
		size, _ := strconv.ParseInt(header.Get("Content-Length"), 10, 64)
		_, _ = io.CopyN(&read, raw, size)
		return method, path, read.String()
	}
	for {
		line, _ := text.ReadLine()
		size, _ := strconv.ParseInt(line, 16, 64)
		_, _ = io.CopyN(&read, raw, size)
		_, _ = text.ReadLine()
		if size == 0 {
			return method, path, read.String()
		}
	}
}

// TestTheRealGHKeepsItsContract runs the gh of this machine the way tbd does. A newer gh that breaks tbd fails here.
func TestTheRealGHKeepsItsContract(t *testing.T) {
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("no gh here; the queue installs it before the tests, and `just gh-contract` fails when this test did not run")
	}
	const log = "\x1b[36;1mbuild\x1b[0m ok\n"
	var base string
	base = serveHTTP(t, func(method, path, body string) httpAnswer {
		a := httpAnswer{status: 200, contentType: "application/json; charset=utf-8"}
		path, query, _ := strings.Cut(path, "?") // gh asks for pages of 100
		second := query == "page=2"
		switch next := `<` + base + path + `?page=2>; rel="next"`; {
		case method == "POST":
			a.status, a.body = 201, body
		case path == "/array" && !second:
			a.link, a.body = next, `[{"n":1},{"n":2}]`
		case path == "/array":
			a.body = `[{"n":3}]`
		case path == "/object" && !second:
			a.link, a.body = next, `{"n":1}`
		case path == "/object":
			a.body = `{"n":2}`
		case path == "/log":
			a.contentType, a.body = "text/plain; charset=utf-8", log
		case path == "/unprotected":
			a.status, a.body = 404, `{"message":"Branch not protected"}`
		default:
			a.status, _ = strconv.Atoi(strings.TrimPrefix(path, "/"))
			a.body = `{"message":"no"}`
		}
		return a
	})
	client := newGHClient()
	config := t.TempDir()
	client.env = append(client.env, "GH_CONFIG_DIR="+config, "GH_TOKEN=none", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	version, err := exec.Command("gh", "--version").Output()
	if err != nil {
		t.Fatalf("this test needs gh: %v", err)
	}
	t.Logf("%s", version)

	type item struct{ N int }
	raw, err := client.api("GET", base+"/array", nil, true)
	if got, decodeErr := decodePaginatedArrays[item](raw); err != nil || decodeErr != nil || !slices.Equal(got, []item{{1}, {2}, {3}}) {
		t.Errorf("pages of arrays: %v, %v, %v", got, err, decodeErr)
	}
	raw, err = client.api("GET", base+"/object", nil, true)
	if got, decodeErr := decodePaginatedObjects[item](raw); err != nil || decodeErr != nil || !slices.Equal(got, []item{{1}, {2}}) {
		t.Errorf("pages of objects: %v, %v, %v", got, err, decodeErr)
	}
	if got, err := client.api("POST", base+"/new", map[string]string{"a": "<b>"}, false); err != nil || !strings.Contains(string(got), `"a":`) {
		t.Errorf("a body on stdin: %q, %v", got, err)
	}
	if got, err := client.jobLog(base + "/log"); err != nil || core.StripTerminalControls(string(got)) != "build ok\n" {
		t.Errorf("a log with colours: %q, %v", got, err)
	}
	for path, want := range map[string]string{
		"/403": "HTTP 403", "/404": "HTTP 404", "/422": "HTTP 422", "/500": "HTTP 500", "/unprotected": core.GHBranchNotProtected,
	} {
		_, err := client.api("GET", base+path, nil, false)
		if apiErr := (*ghAPIError)(nil); !errors.As(err, &apiErr) || apiErr.reason != want {
			t.Errorf("%s: %v, want the reason %q", path, err, want)
		}
	}

	// The download goes to github.com only. With a proxy that lets nothing through, gh fails after it has read its options.
	for name, value := range map[string]string{"HTTPS_PROXY": base, "GH_CONFIG_DIR": config, "GH_TOKEN": "none"} {
		t.Setenv(name, value)
	}
	release := core.Release{Version: "1.0.0", ReleaseRepo: "o/r", TagPrefix: "tbd/v"}
	err = downloadRelease(release, t.TempDir(), []string{"tbd.lock"})
	if err == nil || strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), "github.com") {
		t.Errorf("gh release download: %v", err)
	}
}
