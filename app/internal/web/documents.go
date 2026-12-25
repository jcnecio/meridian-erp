package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"erp/internal/domain"
)

const maxUploadBytes = 10 << 20 // 10 MiB

func (s *Server) documents(w http.ResponseWriter, r *http.Request) {
	attachments, err := s.store.ListAttachments(r.Context(), 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "documents", viewData{
		Title: "Documents", Active: "documents", Backend: s.backend,
		BlobBackend: s.blobBackend, Attachments: attachments, EnabledModules: s.modules,
	})
}

func (s *Server) attachmentsTable(w http.ResponseWriter, r *http.Request) {
	attachments, err := s.store.ListAttachments(r.Context(), 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.partial(w, "attachments_table", viewData{Attachments: attachments})
}

func (s *Server) uploadDocument(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.attachmentsReply(w, r, "Upload too large or malformed (max 10 MB)", "danger")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		s.attachmentsReply(w, r, "Choose a file to upload", "danger")
		return
	}
	defer file.Close()

	if header.Size < 0 || header.Size > maxUploadBytes {
		s.attachmentsReply(w, r, "File exceeds the 10 MB limit", "danger")
		return
	}
	filename := displayName(header.Filename)
	if filename == "" {
		s.attachmentsReply(w, r, "Invalid file name", "danger")
		return
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	key := objectKey(filename)
	if err := s.blobs.Put(r.Context(), key, file, header.Size, contentType); err != nil {
		s.log.Error("blob put", "err", err, "key", key)
		s.attachmentsReply(w, r, "Could not store file", "danger")
		return
	}

	if _, err := s.store.CreateAttachment(r.Context(), domain.Attachment{
		Filename:    filename,
		ContentType: contentType,
		SizeBytes:   header.Size,
		ObjectKey:   key,
	}); err != nil {
		_ = s.blobs.Delete(r.Context(), key)
		s.fail(w, err)
		return
	}

	s.attachmentsReply(w, r, "Uploaded "+filename, "ok")
}

func (s *Server) downloadDocument(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	att, err := s.store.GetAttachment(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	body, err := s.blobs.Get(r.Context(), att.ObjectKey)
	if err != nil {
		s.log.Error("blob get", "err", err, "key", att.ObjectKey)
		http.Error(w, "file unavailable", http.StatusBadGateway)
		return
	}
	defer body.Close()

	w.Header().Set("Content-Type", att.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(att.SizeBytes, 10))
	if disp := mime.FormatMediaType("attachment", map[string]string{"filename": att.Filename}); disp != "" {
		w.Header().Set("Content-Disposition", disp)
	}
	if _, err := io.Copy(w, body); err != nil {
		s.log.Warn("stream attachment", "err", err, "id", id)
	}
}

func (s *Server) deleteDocument(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	att, err := s.store.GetAttachment(r.Context(), id)
	if err != nil {
		s.attachmentsReply(w, r, "File not found", "danger")
		return
	}
	if err := s.store.DeleteAttachment(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	// The metadata row is gone; a failed blob delete leaves an orphan the
	// lifecycle policy can reap. Log it rather than failing the request.
	if err := s.blobs.Delete(r.Context(), att.ObjectKey); err != nil {
		s.log.Error("blob delete", "err", err, "key", att.ObjectKey)
	}
	s.attachmentsReply(w, r, "Deleted "+att.Filename, "ok")
}

// attachmentsReply renders the refreshed table plus an out-of-band toast.
func (s *Server) attachmentsReply(w http.ResponseWriter, r *http.Request, message, kind string) {
	attachments, err := s.store.ListAttachments(r.Context(), 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.partial(w, "attachments_table", viewData{Attachments: attachments})
	if message != "" {
		s.toast(w, message, kind)
	}
}

func objectKey(filename string) string {
	return fmt.Sprintf("documents/%s/%s-%s", time.Now().Format("2006/01"), randomHex(8), filename)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

// displayName keeps the base name and strips characters that would make a
// confusing header or object key.
func displayName(name string) string {
	base := strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if len(out) > 120 {
		out = out[:120]
	}
	return out
}
