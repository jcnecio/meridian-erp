package store

import (
	"context"
	"fmt"
	"sort"
	"time"

	"erp/internal/domain"
)

func (m *Memory) ListAttachments(ctx context.Context, limit int) ([]domain.Attachment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.Attachment(nil), m.attachments...)
	sort.Slice(out, func(i, j int) bool { return out[i].UploadedAt.After(out[j].UploadedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) CreateAttachment(ctx context.Context, a domain.Attachment) (domain.Attachment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.ID = m.nextAttachID
	m.nextAttachID++
	if a.UploadedAt.IsZero() {
		a.UploadedAt = time.Now()
	}
	m.attachments = append(m.attachments, a)
	return a, nil
}

func (m *Memory) GetAttachment(ctx context.Context, id int64) (domain.Attachment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.attachments {
		if a.ID == id {
			return a, nil
		}
	}
	return domain.Attachment{}, fmt.Errorf("attachment %d not found", id)
}

func (m *Memory) DeleteAttachment(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, a := range m.attachments {
		if a.ID == id {
			m.attachments = append(m.attachments[:i], m.attachments[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("attachment %d not found", id)
}
