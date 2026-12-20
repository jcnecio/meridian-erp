package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"erp/internal/blob"
	"erp/internal/store"
)

func testServer(t *testing.T) http.Handler {
	t.Helper()
	blobs, err := blob.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(store.NewMemory(true), blobs, slog.New(slog.NewTextHandler(io.Discard, nil)), "Test", "Filesystem")
	if err != nil {
		t.Fatal(err)
	}
	return s.Handler()
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func post(t *testing.T, h http.Handler, path string, form url.Values) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestPagesRender(t *testing.T) {
	h := testServer(t)
	pages := map[string]string{
		"/":           "Revenue collected",
		"/sales":      "Customers",
		"/inventory":  "Stock on hand",
		"/purchasing": "Suppliers",
		"/finance":    "Invoices",
		"/people":     "Team directory",
	}
	for path, want := range pages {
		code, body := get(t, h, path)
		if code != http.StatusOK {
			t.Errorf("%s = %d", path, code)
		}
		if !strings.Contains(body, want) {
			t.Errorf("%s missing %q", path, want)
		}
	}
}

func TestHealth(t *testing.T) {
	h := testServer(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		if code, _ := get(t, h, path); code != http.StatusOK {
			t.Errorf("%s = %d", path, code)
		}
	}
}

func TestCustomerSearchPartial(t *testing.T) {
	h := testServer(t)
	code, body := get(t, h, "/sales/customers?q=austin")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Bluebird Foods") || strings.Contains(body, "Aurora Interiors") {
		t.Errorf("search filtered incorrectly: %s", body)
	}
}

func TestCreateCustomer(t *testing.T) {
	h := testServer(t)
	code, body := post(t, h, "/sales/customers", url.Values{"name": {"New Co"}, "city": {"Reno"}})
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "New Co") || !strings.Contains(body, "Customer added") {
		t.Errorf("response missing customer or toast")
	}
}

func TestAdjustStock(t *testing.T) {
	h := testServer(t)
	code, body := post(t, h, "/inventory/adjust", url.Values{"id": {"1"}, "delta": {"10"}})
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Stock updated for SKU-101") {
		t.Errorf("missing success toast: %s", body)
	}
}
