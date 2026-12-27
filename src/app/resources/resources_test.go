package resources

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	doh "github.com/SaltyMonkey/justclash-go/src/app/resources/doh"
	useragent "github.com/SaltyMonkey/justclash-go/src/app/resources/useragent"
	httpclient "github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func newResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestValidatePackagedJSONData(t *testing.T) {
	base := filepath.Join("..", "..", "..", "justclash", "files", "etc", "justclash")

	for _, tc := range []struct {
		file     string
		validate func(string) error
	}{
		{paths.RulesetsFilename, validateRulesetsJSON},
		{paths.RulesetsBlocksFilename, validateRulesetsJSON},
		{paths.UserAgentsFilename, useragent.ValidateFile},
		{paths.DoHFilename, doh.ValidateFile},
	} {
		if err := tc.validate(filepath.Join(base, tc.file)); err != nil {
			t.Fatalf("validate %s failed: %v", tc.file, err)
		}
	}
}

func TestUpdateAllValidatesBeforeWrite(t *testing.T) {
	dir := t.TempDir()
	targets := []Target{
		{
			Label:    "ruleset list",
			Filename: paths.RulesetsFilename,
			DestPath: filepath.Join(dir, paths.RulesetsFilename),
			Validate: validateRulesetsJSON,
		},
		{
			Label:    "block ruleset list",
			Filename: paths.RulesetsBlocksFilename,
			DestPath: filepath.Join(dir, paths.RulesetsBlocksFilename),
			Validate: validateRulesetsJSON,
		},
		{
			Label:    "user agents list",
			Filename: paths.UserAgentsFilename,
			DestPath: filepath.Join(dir, paths.UserAgentsFilename),
			Validate: useragent.ValidateFile,
		},
		{
			Label:    "DoH resolver list",
			Filename: paths.DoHFilename,
			DestPath: filepath.Join(dir, paths.DoHFilename),
			Validate: doh.ValidateFile,
		},
	}

	payloads := map[string]string{
		"/" + paths.RulesetsFilename:       `[{"name":"A","id":"a","type":"domain","format":"mrs","url":"https://example.test/a.mrs"}]`,
		"/" + paths.RulesetsBlocksFilename: `[{"name":"B","id":"b","type":"domain","format":"mrs","url":"https://example.test/b.mrs"}]`,
		"/" + paths.UserAgentsFilename:     `["Mozilla/5.0"]`,
		"/" + paths.DoHFilename:            `{"ipv4":["1.1.1.1"],"ipv6":["2606:4700:4700::1111"]}`,
	}

	cfg := httpclient.DefaultConfig()
	cfg.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, ok := payloads[req.URL.Path]
		if !ok {
			return newResp(http.StatusNotFound, ""), nil
		}
		return newResp(http.StatusOK, body), nil
	})
	client := httpclient.New(cfg)

	var updated []string
	if err := UpdateAll(context.Background(), client, "https://example.test", targets, func(target Target) {
		updated = append(updated, target.Filename)
	}); err != nil {
		t.Fatalf("UpdateAll failed: %v", err)
	}
	if len(updated) != 4 {
		t.Fatalf("updated %d files, want 4: %v", len(updated), updated)
	}

	// Invalid DoH JSON must fail without corrupting existing file.
	payloads["/"+paths.DoHFilename] = `{"ipv4":["not-an-ip"],"ipv6":[]}`
	if err := UpdateAll(context.Background(), client, "https://example.test", targets, nil); err == nil {
		t.Fatal("expected error for invalid DoH JSON")
	}
	got, err := os.ReadFile(filepath.Join(dir, paths.DoHFilename))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"ipv4":["1.1.1.1"],"ipv6":["2606:4700:4700::1111"]}` {
		t.Fatalf("existing doh.json was overwritten: %s", got)
	}
}
