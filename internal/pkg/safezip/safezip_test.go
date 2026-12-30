package safezip

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/devsite/devsite/internal/domain"
)

type zipSpec struct {
	name string
	body []byte
	mode os.FileMode
}

func buildZip(t *testing.T, specs []zipSpec) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, s := range specs {
		hdr := &zip.FileHeader{
			Name:   s.name,
			Method: zip.Deflate,
		}
		if s.mode != 0 {
			hdr.SetMode(s.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.body) > 0 {
			if _, err := w.Write(s.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buf.Bytes())
}

func TestExtractValidWithWrapperDirAndJunkSkip(t *testing.T) {
	r := buildZip(t, []zipSpec{
		{name: "proto-export/index.html", body: []byte("<h1>Hello</h1>")},
		{name: "proto-export/assets/app.js", body: []byte("console.log('hi')")},
		{name: "proto-export/.DS_Store", body: []byte("junk")},
		{name: "__MACOSX/proto-export/._index.html", body: []byte("junk")},
	})

	files := map[string]string{}
	types := map[string]string{}
	stats, err := Extract(r, int64(r.Len()), DefaultOptions(), func(entry Entry, rc io.Reader) error {
		b, err := io.ReadAll(rc)
		if err != nil {
			return err
		}
		files[entry.RelPath] = string(b)
		types[entry.RelPath] = entry.ContentType
		return nil
	})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if stats.FileCount != 2 || stats.StrippedPrefix != "proto-export" || stats.SkippedJunk != 2 {
		t.Errorf("unexpected stats: %+v", stats)
	}
	if files["index.html"] != "<h1>Hello</h1>" {
		t.Errorf("index.html content mismatch: %q", files["index.html"])
	}
	if types["assets/app.js"] != "application/javascript; charset=utf-8" {
		t.Errorf("unexpected MIME: %q", types["assets/app.js"])
	}
}

func TestExtractBlocksZipSlipAndSymlinks(t *testing.T) {
	// Zip-Slip with ..
	r := buildZip(t, []zipSpec{
		{name: "../../etc/passwd", body: []byte("root:x:0:0")},
	})
	if _, err := Extract(r, int64(r.Len()), DefaultOptions(), nil); !domain.IsCode(err, domain.ErrArchiveUnsafe) {
		t.Errorf("expected ERR_ARCHIVE_UNSAFE for Zip-Slip, got %v", err)
	}

	// Backslash traversal
	r = buildZip(t, []zipSpec{
		{name: `assets\..\..\evil.js`, body: []byte("alert(1)")},
	})
	if _, err := Extract(r, int64(r.Len()), DefaultOptions(), nil); !domain.IsCode(err, domain.ErrArchiveUnsafe) {
		t.Errorf("expected ERR_ARCHIVE_UNSAFE for backslash, got %v", err)
	}

	// Symlink entry
	r = buildZip(t, []zipSpec{
		{name: "link.html", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
	})
	if _, err := Extract(r, int64(r.Len()), DefaultOptions(), nil); !domain.IsCode(err, domain.ErrArchiveUnsafe) {
		t.Errorf("expected ERR_ARCHIVE_UNSAFE for symlink, got %v", err)
	}
}

func TestExtractBlocksForbiddenFiles(t *testing.T) {
	for _, badName := range []string{".env", "sub/private.key", "credentials.json", ".git/config"} {
		r := buildZip(t, []zipSpec{
			{name: "index.html", body: []byte("ok")},
			{name: badName, body: []byte("secret")},
		})
		if _, err := Extract(r, int64(r.Len()), DefaultOptions(), nil); !domain.IsCode(err, domain.ErrForbiddenFile) {
			t.Errorf("expected ERR_FORBIDDEN_FILE for %q, got %v", badName, err)
		}
	}
}

func TestExtractEnforcesBombAndQuotaLimits(t *testing.T) {
	// Single file limit
	opts := DefaultOptions()
	opts.MaxFileBytes = 1024
	r := buildZip(t, []zipSpec{
		{name: "big.txt", body: bytes.Repeat([]byte("a"), 2048)},
	})
	if _, err := Extract(r, int64(r.Len()), opts, nil); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
		t.Errorf("expected ERR_PAYLOAD_TOO_LARGE for single file, got %v", err)
	}

	// Total uncompressed limit
	opts = DefaultOptions()
	opts.MaxFileBytes = 1024
	opts.MaxTotalUncompressedBytes = 1500
	r = buildZip(t, []zipSpec{
		{name: "a.txt", body: bytes.Repeat([]byte("a"), 900)},
		{name: "b.txt", body: bytes.Repeat([]byte("b"), 900)},
	})
	if _, err := Extract(r, int64(r.Len()), opts, nil); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
		t.Errorf("expected ERR_PAYLOAD_TOO_LARGE for total bytes, got %v", err)
	}

	// File count limit
	opts = DefaultOptions()
	opts.MaxFiles = 2
	r = buildZip(t, []zipSpec{
		{name: "1.txt", body: []byte("1")},
		{name: "2.txt", body: []byte("2")},
		{name: "3.txt", body: []byte("3")},
	})
	if _, err := Extract(r, int64(r.Len()), opts, nil); !domain.IsCode(err, domain.ErrFileCountExceeded) {
		t.Errorf("expected ERR_FILE_COUNT_EXCEEDED, got %v", err)
	}

	// Zip bomb compression ratio check (> 100:1 over RatioCheckMinBytes)
	opts = DefaultOptions()
	opts.RatioCheckMinBytes = 64 * 1024
	opts.MaxCompressionRatio = 100.0
	bombData := bytes.Repeat([]byte("0"), 1024*1024) // 1 MiB of zeroes compresses to ~1 KiB (~1000:1 ratio)
	r = buildZip(t, []zipSpec{
		{name: "bomb.txt", body: bombData},
	})
	if _, err := Extract(r, int64(r.Len()), opts, nil); !domain.IsCode(err, domain.ErrArchiveUnsafe) {
		t.Errorf("expected ERR_ARCHIVE_UNSAFE for zip bomb ratio, got %v", err)
	}

	// Archive size check
	opts = DefaultOptions()
	opts.MaxArchiveBytes = 10
	r = buildZip(t, []zipSpec{{name: "index.html", body: []byte(strings.Repeat("x", 100))}})
	if _, err := Extract(r, int64(r.Len()), opts, nil); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
		t.Errorf("expected ERR_PAYLOAD_TOO_LARGE for archive size, got %v", err)
	}
}
