-- Parts and consumables, and what each center or warehouse has of them.

create table parts (
  id bigint generated always as identity primary key,
  code text not null unique check (code ~ '^[A-Z0-9._/-]{1,40}$'),
  name text not null check (btrim(name) <> ''),
  name_en text not null default '',
  kind text not null check (kind in ('part','consumable')),
  unit text not null check (btrim(unit) <> ''),
  active boolean not null default true
);

-- One part can fit several products; it still has a single code and stock.
create table part_products (
  part_id bigint not null references parts(id),
  product_id bigint not null references products(id),
  primary key (part_id, product_id)
);

create table stock (
  org_id bigint not null references org_units(id),
  part_id bigint not null references parts(id),
  quantity int not null default 0 check (quantity >= 0),
  minimum int not null default 0 check (minimum >= 0),   -- warn below this
  primary key (org_id, part_id)
);
create index stock_part on stock (part_id);

create table stock_counts (
  id bigint generated always as identity primary key,
  number text not null unique,
  org_id bigint not null references org_units(id),
  status text not null default 'review' check (status in ('review','approved','rejected')),
  note text not null default '',
  created_by bigint not null references users(id),
  created_at timestamptz not null default now(),
  reviewed_by bigint references users(id),
  reviewed_at timestamptz,
  check (reviewed_by <> created_by)
);
create unique index stock_counts_one_open on stock_counts (org_id) where status = 'review';
create table stock_count_lines (
  count_id bigint not null references stock_counts(id),
  part_id bigint not null references parts(id),
  recorded int not null,          -- what the system said when the count was sent
  counted int not null check (counted >= 0),
  primary key (count_id, part_id)
);

-- Every change in stock. Rows are never edited; stock.quantity is their sum.
create table stock_moves (
  id bigint generated always as identity primary key,
  org_id bigint not null references org_units(id),
  part_id bigint not null references parts(id),
  kind text not null check (kind in ('opening','receive','use','unuse','issue','count')),
  quantity int not null check (quantity <> 0),
  balance int not null check (balance >= 0),
  order_id bigint references work_orders(id),
  count_id bigint references stock_counts(id),
  unit_cost bigint check (unit_cost >= 0),       -- in the currency's smallest unit
  currency text check (currency ~ '^[A-Z]{3}$'),
  supplier text not null default '',
  note text not null default '',
  user_id bigint not null references users(id),
  at timestamptz not null default now(),
  check ((unit_cost is null) = (currency is null)),
  check ((kind in ('use','unuse')) = (order_id is not null)),
  check ((kind = 'count') = (count_id is not null)),
  check (kind = 'count' or (quantity < 0) = (kind in ('use','issue')))
);
create index stock_moves_org on stock_moves (org_id, id desc);
create index stock_moves_part on stock_moves (part_id, id desc);
create index stock_moves_order on stock_moves (order_id) where order_id is not null;

alter table parts enable row level security;
alter table part_products enable row level security;
alter table stock enable row level security;
alter table stock_counts enable row level security;
alter table stock_count_lines enable row level security;
alter table stock_moves enable row level security;

create policy staff on stock for all to aftersales_app
  using ((select app_maker()) is null and (org_id = any ((select app_orgs())::bigint[]) or org_id = any ((select app_own_orgs())::bigint[])));
create policy staff on stock_counts for all to aftersales_app
  using ((select app_maker()) is null and org_id = any ((select app_orgs())::bigint[]));
create policy staff on stock_count_lines for all to aftersales_app
  using (exists (select 1 from stock_counts c where c.id = count_id));
create policy staff on stock_moves for select to aftersales_app
  using ((select app_maker()) is null and (org_id = any ((select app_orgs())::bigint[]) or org_id = any ((select app_own_orgs())::bigint[])));
create policy add on stock_moves for insert to aftersales_app
  with check (app_maker() is null and user_id = app_user()
    and (org_id = any (app_orgs()) or org_id = any (app_own_orgs())));
-- Makers see the parts used on their own products, and nothing else about stock.
create policy maker_read on stock_moves for select to aftersales_app
  using ((select app_maker()) is not null and order_id is not null and exists (select 1 from work_orders w where w.id = order_id));
create policy read on parts for select to aftersales_app
  using ((select app_user()) is not null and ((select app_maker()) is null or exists (select 1 from stock_moves m where m.part_id = parts.id)));
create policy write on parts for all to aftersales_app
  using ((select app_user()) is not null and (select app_maker()) is null);
create policy staff on part_products for all to aftersales_app
  using ((select app_user()) is not null and (select app_maker()) is null);

grant select, insert, update on parts, stock, stock_counts to aftersales_app;
grant select, insert, delete on part_products to aftersales_app;
grant select, insert on stock_count_lines, stock_moves to aftersales_app;

insert into role_permissions (role_id, permission)
select r.id, p from roles r join (values
  ('hq_admin', array['part.manage','stock.read','stock.manage','stock.approve','data.import']),
  ('country_manager', array['stock.read','stock.manage','stock.approve','data.import']),
  ('center_manager', array['stock.read','stock.manage','stock.approve','data.import']),
  ('warehouse', array['stock.read','stock.manage']),
  ('service', array['stock.read']),
  ('technician', array['stock.read']),
  ('finance', array['stock.read'])
) as d(code, perms) on d.code = r.code cross join lateral unnest(d.perms) p;
