// Command mktargz creates a deterministic POSIX-mode .tar.gz archive from a staging directory.
// It explicitly sets 0755 on executables/shell scripts, 0644 on regular files, and rejects CRLF in .sh files.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }
func (m *multiStringFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*m = append(*m, trimmed)
		}
	}
	return nil
}

func main() {
	var (
		srcDir string
		outTar string
		prefix string
		execs  multiStringFlag
	)
	flag.StringVar(&srcDir, "src", "", "Source directory to archive")
	flag.StringVar(&outTar, "out", "", "Output .tar.gz path")
	flag.StringVar(&prefix, "prefix", "", "Optional top-level directory prefix inside archive")
	flag.Var(&execs, "exec", "Basenames or relative paths to mark 0755 (comma-separated or repeated)")
	flag.Parse()

	if srcDir == "" || outTar == "" {
		fmt.Fprintln(os.Stderr, "usage: mktargz -src <dir> -out <file.tar.gz> [-prefix <name>] [-exec devsite,start.sh]")
		os.Exit(2)
	}

	execSet := make(map[string]struct{}, len(execs))
	for _, e := range execs {
		execSet[filepath.ToSlash(strings.TrimPrefix(e, "./"))] = struct{}{}
	}

	if err := run(srcDir, outTar, strings.Trim(prefix, "/"), execSet); err != nil {
		fmt.Fprintf(os.Stderr, "mktargz error: %v\n", err)
		os.Exit(1)
	}
}

func run(srcDir, outTar, prefix string, execSet map[string]struct{}) error {
	var relFiles []string
	var relDirs []string

	err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		if d.IsDir() {
			relDirs = append(relDirs, slashRel)
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("non-regular file not allowed: %s", slashRel)
		}
		relFiles = append(relFiles, slashRel)
		return nil
	})
	if err != nil {
		return err
	}

	sort.Strings(relDirs)
	sort.Strings(relFiles)

	if err := os.MkdirAll(filepath.Dir(outTar), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outTar)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.ModTime = time.Unix(0, 0).UTC()
	tw := tar.NewWriter(gz)

	modTime := time.Now().UTC().Truncate(time.Second)

	writeDir := func(tarName string) error {
		hdr := &tar.Header{
			Name:     strings.TrimSuffix(tarName, "/") + "/",
			Typeflag: tar.TypeDir,
			Mode:     0o755,
			ModTime:  modTime,
			Format:   tar.FormatPAX,
		}
		return tw.WriteHeader(hdr)
	}

	if prefix != "" {
		if err := writeDir(prefix); err != nil {
			return err
		}
	}
	for _, d := range relDirs {
		name := d
		if prefix != "" {
			name = path.Join(prefix, d)
		}
		if err := writeDir(name); err != nil {
			return err
		}
	}

	for _, rel := range relFiles {
		absPath := filepath.Join(srcDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(absPath)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".sh") && bytes.Contains(data, []byte("\r")) {
			return fmt.Errorf("CRLF line ending detected in shell script: %s", rel)
		}

		mode := int64(0o644)
		base := path.Base(rel)
		if _, ok := execSet[rel]; ok {
			mode = 0o755
		} else if _, ok := execSet[base]; ok {
			mode = 0o755
		} else if strings.HasSuffix(rel, ".sh") {
			mode = 0o755
		}

		name := rel
		if prefix != "" {
			name = path.Join(prefix, rel)
		}
		hdr := &tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     mode,
			Size:     int64(len(data)),
			ModTime:  modTime,
			Format:   tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := io.Copy(tw, bytes.NewReader(data)); err != nil {
			return err
		}
	}

	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}
