package blob

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestFSLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Put(ctx, "documents/2026/12/test.txt", strings.NewReader("hello"), 5, "text/plain"); err != nil {
		t.Fatal(err)
	}

	body, err := store.Get(ctx, "documents/2026/12/test.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if string(got) != "hello" {
		t.Errorf("content = %q", got)
	}

	if err := store.Delete(ctx, "documents/2026/12/test.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "documents/2026/12/test.txt"); err == nil {
		t.Error("expected error after delete")
	}
}

func TestFSRejectsTraversal(t *testing.T) {
	store, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../escape", "/etc/passwd", "a/../../escape"} {
		if err := store.Put(context.Background(), key, strings.NewReader("x"), 1, "text/plain"); err == nil {
			t.Errorf("key %q should be rejected", key)
		}
	}
}
