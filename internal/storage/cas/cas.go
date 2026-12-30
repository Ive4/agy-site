package cas

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/storage"
	"github.com/devsite/devsite/internal/store"
)

// Storage implements storage.BlobStorage using a two-level hex sharded directory layout:
// <dataDir>/blobs/<sha[:2]>/<sha[2:4]>/<sha256> and <dataDir>/tmp/*.part.
type Storage struct {
	dataDir string
	blobsDir string
	tmpDir  string
	store   store.Store
	nowFunc func() time.Time
}

// Compile-time check that *Storage implements storage.BlobStorage.
var _ storage.BlobStorage = (*Storage)(nil)

// New creates a local CAS storage rooted at dataDir.
// st may be nil if GC is not used; when non-nil, GC performs DB-coordinated Mark-and-Sweep.
func New(dataDir string, st store.Store) (*Storage, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "CAS dataDir cannot be empty")
	}
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve CAS dataDir: %w", err)
	}
	blobsDir := filepath.Join(absDir, "blobs")
	tmpDir := filepath.Join(absDir, "tmp")
	if err := os.MkdirAll(blobsDir, 0o750); err != nil {
		return nil, fmt.Errorf("create blobs dir: %w", err)
	}
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return nil, fmt.Errorf("create tmp dir: %w", err)
	}
	return &Storage{
		dataDir:  absDir,
		blobsDir: blobsDir,
		tmpDir:   tmpDir,
		store:    st,
		nowFunc:  func() time.Time { return time.Now().UTC() },
	}, nil
}

// StorageKey validates sha256Hex and returns the canonical relative storage key `blobs/<h[0:2]>/<h[2:4]>/<h>`.
func StorageKey(sha256Hex string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(sha256Hex))
	if err := domain.ValidateSHA256(h); err != nil {
		return "", domain.NewError(domain.ErrInvalidPath, "invalid blob sha256 key")
	}
	return "blobs/" + h[0:2] + "/" + h[2:4] + "/" + h, nil
}

func (s *Storage) blobPath(sha256Hex string) (absPath string, relKey string, err error) {
	relKey, err = StorageKey(sha256Hex)
	if err != nil {
		return "", "", err
	}
	absPath = filepath.Join(s.dataDir, filepath.FromSlash(relKey))
	// Defense-in-depth containment verification against path traversal.
	rel, relErr := filepath.Rel(s.blobsDir, absPath)
	if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", "", domain.NewError(domain.ErrInvalidPath, "blob path escapes blobs directory")
	}
	return absPath, relKey, nil
}

// Put streams r into a temp file in <dataDir>/tmp/, validates size and SHA-256, fsyncs,
// and atomically renames into <dataDir>/blobs/<h[0:2]>/<h[2:4]>/<h>.
func (s *Storage) Put(ctx context.Context, r io.Reader, expectedSHA256 string, maxBytes int64) (*storage.BlobMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var expected string
	if strings.TrimSpace(expectedSHA256) != "" {
		expected = strings.ToLower(strings.TrimSpace(expectedSHA256))
		if err := domain.ValidateSHA256(expected); err != nil {
			return nil, domain.NewError(domain.ErrInvalidRequest, "expected sha256 must be 64 lowercase hex chars")
		}
	}

	if err := os.MkdirAll(s.tmpDir, 0o750); err != nil {
		return nil, fmt.Errorf("ensure tmp dir: %w", err)
	}
	tmpPath := filepath.Join(s.tmpDir, "up_"+idgen.NewULID()+".part")
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, fmt.Errorf("create temp blob file: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	var src io.Reader = r
	if maxBytes > 0 {
		src = io.LimitReader(r, maxBytes+1)
	}

	written, err := copyWithContext(ctx, io.MultiWriter(tmpFile, hasher), src)
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && written > maxBytes {
		return nil, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("blob exceeds maximum size of %d bytes", maxBytes))
	}

	actual := hex.EncodeToString(hasher.Sum(nil))
	if expected != "" && actual != expected {
		return nil, domain.NewError(domain.ErrBlobHashMismatch, "uploaded blob SHA-256 does not match expected hash").
			WithDetails(map[string]any{
				"expected": expected,
				"actual":   actual,
			})
	}

	if err := tmpFile.Sync(); err != nil {
		return nil, fmt.Errorf("fsync temp blob: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("close temp blob: %w", err)
	}

	finalPath, storageKey, err := s.blobPath(actual)
	if err != nil {
		return nil, err
	}

	// Idempotent deduplication if target blob already exists.
	if info, statErr := os.Stat(finalPath); statErr == nil && !info.IsDir() {
		_ = os.Remove(tmpPath)
		cleanupTmp = false
		return &storage.BlobMeta{
			SHA256:     actual,
			SizeBytes:  info.Size(),
			StorageKey: storageKey,
			Existed:    true,
		}, nil
	}

	if err := os.MkdirAll(filepath.Dir(finalPath), 0o750); err != nil {
		return nil, fmt.Errorf("create blob shard dir: %w", err)
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		// On concurrent upload race (especially Windows where rename over existing can fail),
		// treat as idempotent hit if the destination blob now exists.
		if info, statErr := os.Stat(finalPath); statErr == nil && !info.IsDir() {
			_ = os.Remove(tmpPath)
			cleanupTmp = false
			return &storage.BlobMeta{
				SHA256:     actual,
				SizeBytes:  info.Size(),
				StorageKey: storageKey,
				Existed:    true,
			}, nil
		}
		return nil, fmt.Errorf("atomic rename blob: %w", err)
	}

	cleanupTmp = false
	return &storage.BlobMeta{
		SHA256:     actual,
		SizeBytes:  written,
		StorageKey: storageKey,
		Existed:    false,
	}, nil
}

// Open returns a seekable read stream and byte size for the blob identified by sha256Hex.
func (s *Storage) Open(ctx context.Context, sha256Hex string) (io.ReadSeekCloser, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	finalPath, _, err := s.blobPath(sha256Hex)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(finalPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, domain.NewError(domain.ErrBlobNotFound, "blob not found in CAS")
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open blob: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("stat blob: %w", err)
	}
	return f, info.Size(), nil
}

// Stat returns metadata for an existing blob without opening its content stream.
func (s *Storage) Stat(ctx context.Context, sha256Hex string) (*storage.BlobMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	finalPath, storageKey, err := s.blobPath(sha256Hex)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(finalPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, domain.NewError(domain.ErrBlobNotFound, "blob not found in CAS")
	}
	if err != nil {
		return nil, fmt.Errorf("stat blob: %w", err)
	}
	return &storage.BlobMeta{
		SHA256:     strings.ToLower(strings.TrimSpace(sha256Hex)),
		SizeBytes:  info.Size(),
		StorageKey: storageKey,
		Existed:    true,
	}, nil
}

// Exists reports whether the blob exists on disk.
func (s *Storage) Exists(ctx context.Context, sha256Hex string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	finalPath, _, err := s.blobPath(sha256Hex)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(finalPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check blob existence: %w", err)
	}
	return !info.IsDir(), nil
}

// Delete removes the blob file from disk (idempotent if already absent).
func (s *Storage) Delete(ctx context.Context, sha256Hex string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	finalPath, _, err := s.blobPath(sha256Hex)
	if err != nil {
		return err
	}
	err = os.Remove(finalPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete blob file: %w", err)
	}
	return nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 32*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		nr, rerr := src.Read(buf)
		if nr > 0 {
			nw, werr := dst.Write(buf[:nr])
			if nw > 0 {
				total += int64(nw)
			}
			if werr != nil {
				return total, werr
			}
			if nr != nw {
				return total, io.ErrShortWrite
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return total, nil
			}
			return total, rerr
		}
	}
}
