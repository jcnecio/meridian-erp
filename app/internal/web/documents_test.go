package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDocumentLifecycle(t *testing.T) {
	h := testServer(t)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "invoice.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("hello blob")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/documents", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Uploaded invoice.txt") {
		t.Errorf("missing upload toast: %s", rec.Body.String())
	}

	code, page := get(t, h, "/documents")
	if code != http.StatusOK || !strings.Contains(page, "invoice.txt") {
		t.Errorf("document list missing file (status %d)", code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/documents/1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d", rec.Code)
	}
	if rec.Body.String() != "hello blob" {
		t.Errorf("download body = %q", rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "invoice.txt") {
		t.Errorf("content disposition = %q", cd)
	}

	code, out := post(t, h, "/documents/1/delete", nil)
	if code != http.StatusOK || !strings.Contains(out, "Deleted invoice.txt") {
		t.Errorf("delete failed: %d %s", code, out)
	}
	_, page = get(t, h, "/documents")
	if strings.Contains(page, "invoice.txt") {
		t.Error("file still listed after delete")
	}
}

func TestUploadWithoutFile(t *testing.T) {
	h := testServer(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/documents", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Choose a file") {
		t.Errorf("missing validation toast: %s", rec.Body.String())
	}
}

func TestDownloadMissing(t *testing.T) {
	h := testServer(t)
	if code, _ := get(t, h, "/documents/999"); code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", code)
	}
}
