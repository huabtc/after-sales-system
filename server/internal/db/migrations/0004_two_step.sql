-- Two-step sign-in. Both secrets are encrypted with secret_key from the settings
-- file, so a copy of the database alone cannot produce codes.
alter table users
  add totp_secret bytea,                       -- empty until an authenticator app is linked
  add totp_pending bytea,                      -- shown to the user but not confirmed yet
  add totp_step bigint not null default 0;     -- the last code used, so none works twice

create table recovery_codes (
  user_id bigint not null references users(id) on delete cascade,
  code_hash bytea not null,
  primary key (user_id, code_hash)
);
grant select, delete on recovery_codes to aftersales_app;
