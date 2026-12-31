package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
)

func TestPullCommand(t *testing.T) {
	htmlBytes := []byte("<!doctype html><h1>CLI Pull</h1>")
	sum := sha256.Sum256(htmlBytes)
	hash := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo-cli/versions/2/files":
			_ = json.NewEncoder(w).Encode(publisher.ListVersionFilesResponse{
				VersionID: "v2", VersionNum: 2, EntryPath: "index.html",
				Files: []domain.VersionFile{{RelPath: "index.html", SHA256: hash, SizeBytes: int64(len(htmlBytes))}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/blobs/"+hash:
			_, _ = w.Write(htmlBytes)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo-cli/spec-brief":
			_, _ = w.Write([]byte("# Demo CLI Spec\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	devsiteDir := t.TempDir()
	cf := &config.CredentialsFile{Remotes: map[string]config.RemoteCredential{}}
	cf.SetRemote("default", srv.URL, "dsk_cli_test", true)
	if err := config.SaveCredentials(devsiteDir, cf); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "pulled")
	cmd := newRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"pull", srv.URL + "/s/demo-cli/v/2/", "--out", outDir, "--devsite-dir", devsiteDir, "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("devsite pull failed: %v (stderr=%s)", err, stderr.String())
	}

	var res publisher.PullResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("decode json output %q: %v", stdout.String(), err)
	}
	if res.ProjectSlug != "demo-cli" || res.VersionNum != 2 || res.FilesWritten != 1 || res.SpecFile == "" {
		t.Fatalf("unexpected PullResult: %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil || !strings.Contains(string(got), "CLI Pull") {
		t.Fatalf("missing pulled index.html: err=%v got=%q", err, string(got))
	}
}
