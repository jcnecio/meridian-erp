package store

import (
	"context"
	"fmt"

	"erp/internal/domain"
)

func (p *Postgres) ListAttachments(ctx context.Context, limit int) ([]domain.Attachment, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		select id, filename, content_type, size_bytes, object_key, uploaded_at
		from attachments order by uploaded_at desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Attachment
	for rows.Next() {
		var a domain.Attachment
		if err := rows.Scan(&a.ID, &a.Filename, &a.ContentType, &a.SizeBytes, &a.ObjectKey, &a.UploadedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (p *Postgres) CreateAttachment(ctx context.Context, a domain.Attachment) (domain.Attachment, error) {
	err := p.pool.QueryRow(ctx, `
		insert into attachments (filename, content_type, size_bytes, object_key)
		values ($1,$2,$3,$4)
		returning id, uploaded_at`,
		a.Filename, a.ContentType, a.SizeBytes, a.ObjectKey,
	).Scan(&a.ID, &a.UploadedAt)
	if err != nil {
		return domain.Attachment{}, err
	}
	return a, nil
}

func (p *Postgres) GetAttachment(ctx context.Context, id int64) (domain.Attachment, error) {
	var a domain.Attachment
	err := p.pool.QueryRow(ctx, `
		select id, filename, content_type, size_bytes, object_key, uploaded_at
		from attachments where id = $1`, id,
	).Scan(&a.ID, &a.Filename, &a.ContentType, &a.SizeBytes, &a.ObjectKey, &a.UploadedAt)
	if err != nil {
		return domain.Attachment{}, err
	}
	return a, nil
}

func (p *Postgres) DeleteAttachment(ctx context.Context, id int64) error {
	tag, err := p.pool.Exec(ctx, `delete from attachments where id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("attachment %d not found", id)
	}
	return nil
}
