package storage

import (
	"context"
	"io"
	"time"
)

// BlobMeta describes a content-addressed blob stored in CAS.
type BlobMeta struct {
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"size_bytes"`
	StorageKey string `json:"storage_key"` // Relative key e.g. "blobs/ab/cd/<sha256>"
	Existed    bool   `json:"existed"`     // true when deduplicated against an existing CAS object
}

// GCReport summarizes a Mark-and-Sweep + grace-period garbage collection run.
type GCReport struct {
	DryRun         bool          `json:"dry_run"`
	ScannedBlobs   int           `json:"scanned_blobs"`
	DeletedBlobs   int           `json:"deleted_blobs"`
	ReclaimedBytes int64         `json:"reclaimed_bytes"`
	OrphanFiles    int           `json:"orphan_files"`
	DurationMS     int64         `json:"duration_ms"`
	Duration       time.Duration `json:"-"`
}

// BlobStorage abstracts content-addressed object storage (default: local filesystem CAS).
type BlobStorage interface {
	// Put streams r into storage while computing SHA-256.
	// If expectedSHA256 is non-empty and does not match, the temp file is discarded and ERR_BLOB_HASH_MISMATCH is returned.
	// If maxBytes > 0 and input exceeds maxBytes, the temp file is discarded and ERR_PAYLOAD_TOO_LARGE is returned.
	Put(ctx context.Context, r io.Reader, expectedSHA256 string, maxBytes int64) (*BlobMeta, error)
	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, int64, error)
	Stat(ctx context.Context, sha256 string) (*BlobMeta, error)
	Exists(ctx context.Context, sha256 string) (bool, error)
	Delete(ctx context.Context, sha256 string) error
	// GC reclaims unreferenced blobs (ref_count=0) older than gracePeriod as well as orphan disk/temp files.
	GC(ctx context.Context, dryRun bool, gracePeriod time.Duration) (*GCReport, error)
}
