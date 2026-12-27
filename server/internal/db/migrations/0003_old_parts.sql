-- Refurbished parts are counted apart from new ones.
alter table stock add column condition text not null default 'new' check (condition in ('new','refurb'));
alter table stock drop constraint stock_pkey, add primary key (org_id, part_id, condition);
-- The minimum is kept with the new parts and covers both.
alter table stock add check (condition = 'new' or minimum = 0);
alter table stock_count_lines add column condition text not null default 'new' check (condition in ('new','refurb'));
alter table stock_count_lines drop constraint stock_count_lines_pkey, add primary key (count_id, part_id, condition);

-- What was taken out of a machine when a part was replaced.
create table old_parts (
  id bigint generated always as identity primary key,
  number text not null unique,
  org_id bigint not null references org_units(id),
  order_id bigint not null references work_orders(id),
  part_id bigint not null references parts(id),
  quantity int not null check (quantity > 0),
  status text not null check (status in ('judge','refurb','stocked','supplier','claimed','scrap','scrapped','customer','absent','void')),
  note text not null default '',
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index old_parts_order on old_parts (order_id);
create index old_parts_org on old_parts (org_id, id desc);

create table scraps (
  id bigint generated always as identity primary key,
  number text not null unique,
  org_id bigint not null references org_units(id),
  source text not null check (source in ('stock','old_part','product')),
  part_id bigint references parts(id),
  condition text check (condition in ('new','refurb')),
  old_part_id bigint references old_parts(id),
  order_id bigint references work_orders(id),
  quantity int not null check (quantity > 0),
  reason text not null check (btrim(reason) <> ''),
  loss bigint check (loss >= 0),                 -- in the currency's smallest unit
  currency text check (currency ~ '^[A-Z]{3}$'),
  status text not null default 'requested' check (status in ('requested','approved','rejected','disposed')),
  review_note text not null default '',
  disposal text not null default '',
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  reviewed_by bigint references users(id),
  reviewed_at timestamptz,
  disposed_by bigint references users(id),
  disposed_at timestamptz,
  check ((loss is null) = (currency is null)),
  check (reviewed_by <> created_by),
  check ((source = 'product') = (part_id is null)),
  check ((source = 'stock') = (condition is not null)),
  check ((source = 'old_part') = (old_part_id is not null)),
  check ((source = 'stock') = (order_id is null))
);
create index scraps_org on scraps (org_id, id desc);
create unique index scraps_one_open on scraps (old_part_id) where status = 'requested';

create table scrap_photos (
  id bigint generated always as identity primary key,
  scrap_id bigint not null references scraps(id),
  sha256 text not null,
  storage_key text not null,
  mime text not null check (mime in ('image/jpeg','image/png')),
  bytes bigint not null,
  uploaded_by bigint not null references users(id),
  uploaded_at timestamptz not null default now(),
  unique (scrap_id, sha256)
);

alter table stock_moves add column condition text not null default 'new' check (condition in ('new','refurb')),
  add column old_part_id bigint references old_parts(id),
  add column scrap_id bigint references scraps(id);
alter table stock_moves drop constraint stock_moves_kind_check, drop constraint stock_moves_check3;
alter table stock_moves
  add check (kind in ('opening','receive','use','unuse','issue','count','refurb','scrap')),
  add check (kind = 'count' or (quantity < 0) = (kind in ('use','issue','scrap'))),
  add check ((kind = 'refurb') = (old_part_id is not null)),
  add check ((kind = 'scrap') = (scrap_id is not null));

alter table old_parts enable row level security;
alter table scraps enable row level security;
alter table scrap_photos enable row level security;
create policy staff on old_parts for all to aftersales_app
  using ((select app_maker()) is null and (org_id = any ((select app_orgs())::bigint[])
    or (org_id = any ((select app_own_orgs())::bigint[]) and exists (select 1 from work_orders w where w.id = order_id))));
create policy staff on scraps for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy staff on scrap_photos for all to aftersales_app
  using (exists (select 1 from scraps s where s.id = scrap_id));
grant select, insert, update on old_parts, scraps to aftersales_app;
grant select, insert on scrap_photos to aftersales_app;
