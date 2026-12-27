-- Business tables are read and written as aftersales_app, which is subject to
-- row-level security. Every transaction sets the app.* settings below; when they
-- are missing, the policies match nothing.
do $$ begin
  create role aftersales_app nologin;
exception when duplicate_object or unique_violation then null; -- roles are shared by all databases of the server
end $$;
do $$ begin
  execute format('grant aftersales_app to %I', current_user);
end $$;

create function app_user() returns bigint language sql stable as
  $$ select nullif(current_setting('app.user_id', true), '')::bigint $$;
create function app_maker() returns bigint language sql stable as
  $$ select nullif(current_setting('app.maker_id', true), '')::bigint $$;
create function app_orgs() returns bigint[] language sql stable as
  $$ select coalesce(nullif(current_setting('app.org_ids', true), ''), '{}')::bigint[] $$;
-- Organizations where the user may only touch orders assigned to them.
create function app_own_orgs() returns bigint[] language sql stable as
  $$ select coalesce(nullif(current_setting('app.own_org_ids', true), ''), '{}')::bigint[] $$;

create table org_units (
  id         bigint generated always as identity primary key,
  parent_id  bigint references org_units(id),
  path       bigint[] not null default '{}',   -- every ancestor from the root, then the unit itself
  kind       text not null check (kind in ('hq','region','country','center','warehouse','team','partner')),
  name       text not null check (btrim(name) <> ''),
  name_en    text not null default '',
  country    text check (country ~ '^[A-Z]{2}$'),  -- empty means inherited
  timezone   text,                                  -- empty means inherited
  active     boolean not null default true,
  created_at timestamptz not null default now()
);
create unique index org_units_one_root on org_units ((true)) where parent_id is null;
create unique index org_units_sibling_name on org_units (parent_id, name);
create index org_units_path on org_units using gin (path);

create table makers (
  id bigint generated always as identity primary key,
  name text not null unique check (btrim(name) <> ''),
  name_en text not null default '',
  active boolean not null default true
);

create table products (
  id bigint generated always as identity primary key,
  maker_id bigint not null references makers(id),
  code text not null unique check (code ~ '^[A-Z0-9-]{2,20}$'),
  name text not null check (btrim(name) <> ''),
  name_en text not null default '',
  default_mode text not null check (default_mode in ('onsite','mail')),
  has_serial boolean not null,
  warranty_months int not null check (warranty_months between 0 and 120),
  active boolean not null default true,
  unique (id, maker_id)
);

create table fault_codes (
  id bigint generated always as identity primary key,
  product_id bigint not null references products(id),
  code text not null check (btrim(code) <> ''),
  name text not null check (btrim(name) <> ''),
  name_en text not null default '',
  active boolean not null default true,
  unique (product_id, code),
  unique (id, product_id)
);

create table users (
  id bigint generated always as identity primary key,
  login text not null check (login = lower(btrim(login)) and login <> ''),
  name text not null check (btrim(name) <> ''),
  password_hash text not null,
  must_change_password boolean not null default true,
  maker_id bigint references makers(id),       -- set only for maker accounts
  active boolean not null default true,
  failed_logins int not null default 0,
  locked_until timestamptz,
  created_at timestamptz not null default now()
);
create unique index users_login on users (login);

create table roles (
  id bigint generated always as identity primary key,
  code text not null unique,
  name text not null,
  name_en text not null,
  kind text not null check (kind in ('staff','maker'))
);
create table role_permissions (
  role_id bigint not null references roles(id) on delete cascade,
  permission text not null,
  primary key (role_id, permission)
);
create table user_roles (
  user_id bigint not null references users(id) on delete cascade,
  role_id bigint not null references roles(id),
  org_id bigint references org_units(id),       -- null only for maker roles
  unique nulls not distinct (user_id, role_id, org_id)
);

-- A maker account holds only maker roles and a staff account only staff roles,
-- so a mistake in the user screens cannot give a maker access to staff data.
create function check_user_role() returns trigger language plpgsql as $$
declare k text; m bigint;
begin
  select kind into k from roles where id = new.role_id;
  select maker_id into m from users where id = new.user_id;
  if (k = 'maker') <> (m is not null) or (k = 'maker') <> (new.org_id is null) then
    raise exception 'role kind does not match account kind' using errcode = '23514';
  end if;
  return new;
end $$;
create trigger user_roles_kind before insert or update on user_roles
  for each row execute function check_user_role();

create table sessions (
  token_hash bytea primary key,
  user_id bigint not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  last_seen timestamptz not null default now(),
  expires_at timestamptz not null
);
create index sessions_user on sessions (user_id);

create table counters (name text primary key, value bigint not null);

create table customers (
  id bigint generated always as identity primary key,
  org_id bigint not null references org_units(id),
  name text not null check (btrim(name) <> ''),
  phone text not null check (btrim(phone) <> ''),
  email text not null default '',
  address text not null default '',
  created_at timestamptz not null default now()
);
create index customers_phone on customers (phone);

create table devices (
  id bigint generated always as identity primary key,
  org_id bigint not null references org_units(id),
  customer_id bigint not null references customers(id),
  product_id bigint not null,
  maker_id bigint not null,
  serial text not null check (btrim(serial) <> ''),   -- factory serial, or a generated internal ID
  purchase_date date not null,
  purchase_order text not null default '',
  created_at timestamptz not null default now(),
  foreign key (product_id, maker_id) references products(id, maker_id),
  unique (product_id, serial),
  unique (id, product_id, maker_id)
);

create table work_orders (
  id bigint generated always as identity primary key,
  number text not null unique,
  org_id bigint not null references org_units(id),
  org_path bigint[] not null,                  -- the tree when the order was opened, for historical reports
  customer_id bigint not null references customers(id),
  device_id bigint not null,
  product_id bigint not null,
  maker_id bigint not null,
  mode text not null check (mode in ('onsite','mail')),
  cover text not null check (cover in ('warranty','plan','paid')),
  warranty_until date not null,
  status text not null check (status in ('new','assigned','transit','received','quote','repair','qc','ready','shipped','done','cancelled')),
  outcome text check (outcome in ('repaired','declined','cancelled')),
  fault text not null check (btrim(fault) <> ''),
  technician_id bigint references users(id),
  quote_amount bigint check (quote_amount > 0),  -- in the currency's smallest unit
  quote_currency text check (quote_currency ~ '^[A-Z]{3}$'),
  quote_accepted_at timestamptz,
  inbound_tracking text not null default '',
  outbound_tracking text not null default '',
  version int not null default 1,
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  closed_at timestamptz,
  foreign key (device_id, product_id, maker_id) references devices(id, product_id, maker_id),
  unique (id, maker_id),
  unique (id, product_id),
  unique (id, product_id, maker_id),
  check ((quote_amount is null) = (quote_currency is null)),
  check ((status in ('done','cancelled')) = (closed_at is not null))
);
create index work_orders_org on work_orders (org_id, id desc);
create index work_orders_maker on work_orders (maker_id, id desc);
create index work_orders_tech on work_orders (technician_id) where closed_at is null;
create index work_orders_device on work_orders (device_id);
-- A device can be under repair only once at a time.
create unique index work_orders_one_open on work_orders (device_id) where closed_at is null;

create table order_events (
  id bigint generated always as identity primary key,
  order_id bigint not null references work_orders(id),
  at timestamptz not null default now(),
  user_id bigint not null references users(id),
  action text not null,
  from_status text,
  to_status text,
  note text not null default ''
);
create index order_events_order on order_events (order_id, id);

create table repair_records (
  order_id bigint primary key,
  product_id bigint not null,
  machine_code text not null default '',        -- the error code shown by the machine
  fault_code_id bigint,
  checks text not null default '',              -- checks done, readings, causes ruled out
  cause text not null default '',
  action text not null default '',
  minutes int check (minutes > 0),
  updated_by bigint not null references users(id),
  updated_at timestamptz not null default now(),
  foreign key (order_id, product_id) references work_orders(id, product_id),
  foreign key (fault_code_id, product_id) references fault_codes(id, product_id)
);
-- Every saved version, so corrections never erase what was recorded first.
create table repair_record_versions (
  id bigint generated always as identity primary key,
  order_id bigint not null references work_orders(id),
  at timestamptz not null default now(),
  user_id bigint not null references users(id),
  data jsonb not null
);

create table photos (
  id bigint generated always as identity primary key,
  order_id bigint not null,
  maker_id bigint not null,
  stage text not null check (stage in ('before','opened','after')),
  caption text not null default '',
  sha256 text not null,
  storage_key text not null,
  mime text not null check (mime in ('image/jpeg','image/png')),
  bytes bigint not null,
  uploaded_by bigint not null references users(id),
  uploaded_at timestamptz not null default now(),
  foreign key (order_id, maker_id) references work_orders(id, maker_id),
  unique (order_id, stage, sha256)
);

-- One per finished repair. The content stays in the order, record and photos.
create table repair_cases (
  order_id bigint primary key references work_orders(id),
  status text not null default 'review' check (status in ('review','approved','excluded')),
  note text not null default '',
  reviewed_by bigint references users(id),
  reviewed_at timestamptz
);

create table return_requests (
  id bigint generated always as identity primary key,
  number text not null unique,
  org_id bigint not null references org_units(id),
  product_id bigint not null,
  maker_id bigint not null,
  order_id bigint,
  serial text not null default '',
  reason text not null check (reason in ('fault','quality','transit_damage','unwanted')),
  resolution text not null check (resolution in ('repair','replace','to_maker')),
  description text not null default '',
  tracking text not null default '',
  status text not null default 'requested' check (status in ('requested','approved','rejected','transit','received','closed')),
  decision_note text not null default '',
  version int not null default 1,
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  foreign key (product_id, maker_id) references products(id, maker_id),
  foreign key (order_id, product_id, maker_id) references work_orders(id, product_id, maker_id)
);
create unique index return_requests_order on return_requests (order_id) where order_id is not null;
create index return_requests_org on return_requests (org_id, id desc);
create index return_requests_maker on return_requests (maker_id, id desc);

create table audit_log (
  id bigint generated always as identity primary key,
  at timestamptz not null default now(),
  user_id bigint references users(id),
  action text not null,
  target text not null,
  before jsonb,
  after jsonb
);

-- Row-level security ---------------------------------------------------------

alter table makers enable row level security;
alter table products enable row level security;
alter table fault_codes enable row level security;
alter table customers enable row level security;
alter table devices enable row level security;
alter table work_orders enable row level security;
alter table order_events enable row level security;
alter table repair_records enable row level security;
alter table repair_record_versions enable row level security;
alter table photos enable row level security;
alter table repair_cases enable row level security;
alter table return_requests enable row level security;

create policy read on makers for select to aftersales_app
  using (app_user() is not null and (app_maker() is null or id = app_maker()));
create policy write on makers for all to aftersales_app
  using (app_user() is not null and app_maker() is null) with check (app_maker() is null);

create policy read on products for select to aftersales_app
  using (app_user() is not null and (app_maker() is null or maker_id = app_maker()));
create policy write on products for all to aftersales_app
  using (app_user() is not null and app_maker() is null) with check (app_maker() is null);

create policy read on fault_codes for select to aftersales_app
  using (exists (select 1 from products p where p.id = product_id));
create policy write on fault_codes for all to aftersales_app
  using (app_user() is not null and app_maker() is null) with check (app_maker() is null);

create policy maker_read on work_orders for select to aftersales_app
  using (maker_id = (select app_maker()));
create policy staff on work_orders for all to aftersales_app
  using ((select app_maker()) is null and (
    org_id = any ((select app_orgs())::bigint[])
    or (technician_id = (select app_user()) and org_id = any ((select app_own_orgs())::bigint[]))));

create policy staff on customers for all to aftersales_app
  using ((select app_maker()) is null and (
    org_id = any ((select app_orgs())::bigint[])
    or exists (select 1 from work_orders w where w.customer_id = customers.id)))
  with check ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));

create policy maker_read on devices for select to aftersales_app
  using (maker_id = (select app_maker()));
create policy staff on devices for all to aftersales_app
  using ((select app_maker()) is null and (
    org_id = any ((select app_orgs())::bigint[])
    or exists (select 1 from work_orders w where w.device_id = devices.id)))
  with check ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));

-- These follow the order: whoever can see the order can see them.
create policy read on order_events for select to aftersales_app
  using (exists (select 1 from work_orders w where w.id = order_id));
create policy add on order_events for insert to aftersales_app
  with check (app_maker() is null and user_id = app_user() and exists (select 1 from work_orders w where w.id = order_id));
create policy read on repair_records for select to aftersales_app
  using (exists (select 1 from work_orders w where w.id = order_id));
create policy write on repair_records for all to aftersales_app
  using (app_maker() is null and exists (select 1 from work_orders w where w.id = order_id));
create policy staff on repair_record_versions for all to aftersales_app
  using (app_maker() is null and exists (select 1 from work_orders w where w.id = order_id));
create policy read on photos for select to aftersales_app
  using (exists (select 1 from work_orders w where w.id = order_id));
create policy add on photos for insert to aftersales_app
  with check (app_maker() is null and exists (select 1 from work_orders w where w.id = order_id));
create policy read on repair_cases for select to aftersales_app
  using (exists (select 1 from work_orders w where w.id = order_id));
create policy write on repair_cases for all to aftersales_app
  using (app_maker() is null and exists (select 1 from work_orders w where w.id = order_id));

create policy maker_read on return_requests for select to aftersales_app
  using (maker_id = (select app_maker()));
create policy maker_add on return_requests for insert to aftersales_app
  with check (maker_id = app_maker() and status = 'requested' and created_by = app_user());
create policy staff on return_requests for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));

grant usage on schema public to aftersales_app;
grant select, insert, update on org_units, makers, products, fault_codes, customers, devices, work_orders,
  repair_records, repair_cases, return_requests, users, counters to aftersales_app;
-- History and originals: add and read only.
grant select, insert on order_events, repair_record_versions, photos, audit_log to aftersales_app;
grant select on roles, role_permissions to aftersales_app;
grant select, insert, delete on user_roles, sessions to aftersales_app;

-- Default roles ----------------------------------------------------------------
-- A permission ending in ":own" covers only orders assigned to that person.

insert into roles (code, name, name_en, kind) values
  ('hq_admin','总部管理员','HQ administrator','staff'),
  ('country_manager','国家负责人','Country manager','staff'),
  ('center_manager','中心主管','Center manager','staff'),
  ('service','客服','Customer service','staff'),
  ('warehouse','仓管员','Warehouse keeper','staff'),
  ('technician','维修人员','Technician','staff'),
  ('finance','财务','Finance','staff'),
  ('maker_view','厂家（只查询）','Maker (view only)','maker'),
  ('maker_returns','厂家（查询和新增退货）','Maker (view and add returns)','maker');

insert into role_permissions (role_id, permission)
select r.id, p from roles r join (values
  ('hq_admin', array['org.manage','user.manage','maker.manage','catalog.manage','order.read','order.create','order.assign','order.quote','order.receive','order.repair','order.qc','order.ship','return.read','return.create','return.approve','return.receive','case.review']),
  ('country_manager', array['org.manage','user.manage','order.read','order.create','order.assign','order.quote','order.receive','order.repair','order.qc','order.ship','return.read','return.create','return.approve','return.receive','case.review']),
  ('center_manager', array['user.manage','order.read','order.create','order.assign','order.quote','order.receive','order.repair','order.qc','order.ship','return.read','return.create','return.approve','return.receive','case.review']),
  ('service', array['order.read','order.create','order.quote','return.read','return.create']),
  ('warehouse', array['order.read','order.receive','order.ship','return.read','return.receive']),
  ('technician', array['order.read:own','order.quote:own','order.repair:own']),
  ('finance', array['order.read','return.read']),
  ('maker_view', array['order.read','return.read']),
  ('maker_returns', array['order.read','return.read','return.create'])
) as d(code, perms) on d.code = r.code cross join lateral unnest(d.perms) p;
