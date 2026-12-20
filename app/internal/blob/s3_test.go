package blob

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

// TestS3AgainstFake exercises the S3 implementation against an in-process
// S3-compatible server (the same protocol MinIO speaks).
func TestS3AgainstFake(t *testing.T) {
	fake := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	defer fake.Close()

	ctx := context.Background()
	store, err := NewS3(ctx, S3Config{
		Endpoint:     fake.URL,
		Region:       "us-east-1",
		Bucket:       "erp-uploads",
		AccessKey:    "test",
		SecretKey:    "test",
		UsePathStyle: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	key := "documents/2026/12/report.txt"
	if err := store.Put(ctx, key, strings.NewReader("blob contents"), int64(len("blob contents")), "text/plain"); err != nil {
		t.Fatal(err)
	}
	body, err := store.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if string(got) != "blob contents" {
		t.Errorf("content = %q", got)
	}

	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, key); err == nil {
		t.Error("expected error after delete")
	}
}
