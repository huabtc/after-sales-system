-- Parcels that arrive at a center: scanned, matched to a forecast (a return or a
-- mail-in order), opened and checked. Parcels without a forecast get a number and
-- are shown to every maker, who can claim them.

-- The form tracking numbers are compared in, however they were typed.
create function track_key(text) returns text language sql immutable parallel safe as
  $$ select regexp_replace(upper($1), '[^A-Z0-9]', '', 'g') $$;
create index return_requests_tracking on return_requests (track_key(tracking)) where tracking <> '';
create index work_orders_inbound on work_orders (track_key(inbound_tracking)) where inbound_tracking <> '';

-- A scanning station signs in with a token that works for its center only.
create table stations (
  id bigint generated always as identity primary key,
  org_id bigint not null references org_units(id),
  name text not null check (btrim(name) <> ''),
  user_id bigint not null references users(id),   -- answers for what is received here
  token_hash bytea not null unique,
  active boolean not null default true,
  created_at timestamptz not null default now(),
  last_seen timestamptz
);

create table parcels (
  id bigint generated always as identity primary key,
  number text unique,                              -- printed on the label; only for parcels without a forecast
  org_id bigint not null references org_units(id),
  tracking text not null check (tracking <> ''),
  carrier text not null default '',
  status text not null check (status in (
    'unclaimed',   -- no forecast, open to claims
    'waiting',     -- to be opened and checked
    'received',    -- everything as forecast
    'problem',     -- something differs, waiting for a decision
    'closed',      -- decided
    'forward',     -- forecast for another center
    'void')),      -- scanned by mistake
  forward_org_id bigint references org_units(id),
  extra text not null default '',                  -- things in the box that nobody forecast
  note text not null default '',                   -- the decision, or why it is void
  station_id bigint references stations(id),
  label_printed_at timestamptz,
  version int not null default 1,
  arrived_at timestamptz not null default now(),
  check ((status = 'forward') = (forward_org_id is not null))
);
create unique index parcels_one_open on parcels (org_id, tracking) where status in ('unclaimed','waiting','problem');
create index parcels_tracking on parcels (tracking);
create index parcels_org on parcels (org_id, id desc);
create index parcels_unclaimed on parcels (id desc) where status = 'unclaimed';

-- What a parcel should contain. One box can hold several returns.
create table parcel_items (
  id bigint generated always as identity primary key,
  parcel_id bigint not null references parcels(id),
  org_id bigint not null references org_units(id),
  maker_id bigint not null references makers(id),
  return_id bigint references return_requests(id),
  order_id bigint references work_orders(id),      -- a mail-in order without a return
  problems text[] check (problems <@ array['missing','wrong_product','wrong_serial','damaged','incomplete','other']),  -- empty array: as forecast; null: not checked
  found_serial text not null default '',
  note text not null default '',
  checked_by bigint references users(id),
  checked_at timestamptz,
  resolution text check (resolution in ('accept','refuse','wait')),
  check ((return_id is null) <> (order_id is null))
);
create index parcel_items_parcel on parcel_items (parcel_id);
create index parcel_items_maker on parcel_items (maker_id);
-- 'wait': it was not in this box, so it may still come in another.
create unique index parcel_items_return on parcel_items (return_id) where resolution is distinct from 'wait';
create unique index parcel_items_order on parcel_items (order_id) where resolution is distinct from 'wait';

create table parcel_claims (
  id bigint generated always as identity primary key,
  parcel_id bigint not null references parcels(id),
  org_id bigint not null references org_units(id),
  maker_id bigint not null references makers(id),
  return_id bigint not null references return_requests(id),
  note text not null default '',
  status text not null default 'pending' check (status in ('pending','accepted','rejected')),
  answer text not null default '',
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  decided_by bigint references users(id),
  decided_at timestamptz
);
create unique index parcel_claims_one on parcel_claims (parcel_id, maker_id) where status = 'pending';

create table parcel_photos (
  id bigint generated always as identity primary key,
  parcel_id bigint not null references parcels(id),
  sha256 text not null,
  storage_key text not null,
  mime text not null check (mime in ('image/jpeg','image/png')),
  bytes bigint not null,
  uploaded_by bigint not null references users(id),
  uploaded_at timestamptz not null default now(),
  unique (parcel_id, sha256)
);

alter table stations enable row level security;
alter table parcels enable row level security;
alter table parcel_items enable row level security;
alter table parcel_claims enable row level security;
alter table parcel_photos enable row level security;

create policy staff on stations for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy staff on parcels for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy staff on parcel_items for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy maker_read on parcel_items for select to aftersales_app
  using (maker_id = (select app_maker()));
-- The one place where makers see more than their own: parcels nobody has claimed yet.
create policy maker_read on parcels for select to aftersales_app
  using ((select app_maker()) is not null and (status = 'unclaimed'
    or exists (select 1 from parcel_items i where i.parcel_id = parcels.id and i.maker_id = (select app_maker()))));
create policy staff on parcel_claims for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy maker_read on parcel_claims for select to aftersales_app
  using (maker_id = (select app_maker()));
create policy maker_add on parcel_claims for insert to aftersales_app
  with check (maker_id = app_maker() and status = 'pending' and created_by = app_user()
    and exists (select 1 from parcels p where p.id = parcel_id and p.status = 'unclaimed' and p.org_id = parcel_claims.org_id)
    and exists (select 1 from return_requests x where x.id = return_id and x.maker_id = app_maker()));
create policy read on parcel_photos for select to aftersales_app
  using (exists (select 1 from parcels p where p.id = parcel_id));
create policy add on parcel_photos for insert to aftersales_app
  with check (app_maker() is null and exists (select 1 from parcels p where p.id = parcel_id));

grant select, insert, update on stations, parcels, parcel_claims to aftersales_app;
grant select, insert, update, delete on parcel_items to aftersales_app;
grant select, insert on parcel_photos to aftersales_app;
