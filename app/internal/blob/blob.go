// Package blob stores uploaded files outside the database. PostgreSQL keeps
// metadata; object bytes live in S3 (or MinIO locally) or on disk for
// dependency-free development runs.
package blob

import (
	"context"
	"io"
)

type Store interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	Kind() string
}
