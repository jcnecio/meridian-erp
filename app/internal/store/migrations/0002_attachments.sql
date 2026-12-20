-- Uploaded file metadata. Object bytes live in S3/MinIO or a local directory;
-- object_key is the pointer into that store.
create table if not exists attachments (
    id           bigserial primary key,
    filename     text not null,
    content_type text not null default 'application/octet-stream',
    size_bytes   bigint not null default 0,
    object_key   text not null unique,
    uploaded_at  timestamptz not null default now()
);

create index if not exists idx_attachments_uploaded_at on attachments(uploaded_at desc);
