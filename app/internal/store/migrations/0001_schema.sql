-- Core schema for the ERP scaffold. Money is stored in minor units.
create table if not exists customers (
    id          bigserial primary key,
    code        text not null unique,
    name        text not null,
    email       text not null default '',
    city        text not null default '',
    created_at  timestamptz not null default now()
);

create table if not exists suppliers (
    id          bigserial primary key,
    name        text not null,
    email       text not null default ''
);

create table if not exists items (
    id          bigserial primary key,
    sku         text not null unique,
    name        text not null,
    unit        text not null default 'unit',
    price_cents bigint not null default 0,
    on_hand     integer not null default 0,
    reorder_at  integer not null default 0
);

create table if not exists sales_orders (
    id           bigserial primary key,
    number       text not null unique,
    customer_id  bigint not null references customers(id),
    status       text not null default 'draft',
    total_cents  bigint not null default 0,
    created_at   timestamptz not null default now()
);

create table if not exists invoices (
    id           bigserial primary key,
    number       text not null unique,
    customer_id  bigint not null references customers(id),
    status       text not null default 'open',
    amount_cents bigint not null default 0,
    due_date     date not null
);

create table if not exists employees (
    id          bigserial primary key,
    name        text not null,
    department  text not null default '',
    role        text not null default ''
);

create table if not exists stock_movements (
    id          bigserial primary key,
    item_id     bigint not null references items(id),
    delta       integer not null,
    reason      text not null default '',
    created_at  timestamptz not null default now()
);

create index if not exists idx_sales_orders_customer on sales_orders(customer_id);
create index if not exists idx_invoices_customer on invoices(customer_id);
create index if not exists idx_stock_movements_item on stock_movements(item_id);
