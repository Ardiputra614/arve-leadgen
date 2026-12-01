-- ARVE Leadgen: skema awal. Database terpisah dari ARVEPoS.
-- gen_random_uuid() bawaan PostgreSQL 13+ (Neon mendukung).

CREATE TABLE admins (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email         text NOT NULL UNIQUE,
  password_hash text NOT NULL,
  role          text NOT NULL DEFAULT 'owner' CHECK (role IN ('owner', 'operator')),
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
  token_hash text PRIMARY KEY,
  admin_id   uuid NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE packages (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code       text NOT NULL UNIQUE,
  name       text NOT NULL,
  price      bigint NOT NULL CHECK (price > 0),
  quota      int NOT NULL CHECK (quota > 0),
  days       int NOT NULL DEFAULT 30,
  active     boolean NOT NULL DEFAULT true,
  sort       int NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE clients (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company      text NOT NULL,
  contact_name text NOT NULL,
  email        text NOT NULL,
  phone        text NOT NULL DEFAULT '',
  website      text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz
);
CREATE INDEX clients_email_idx ON clients (lower(email));

CREATE TABLE orders (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  reference         text NOT NULL UNIQUE CHECK (reference LIKE 'LG-%'),
  access_token_hash text NOT NULL UNIQUE,
  client_id         uuid NOT NULL REFERENCES clients(id),
  package_id        uuid NOT NULL REFERENCES packages(id),
  package_name      text NOT NULL,
  price             bigint NOT NULL,
  quota             int NOT NULL,
  days              int NOT NULL,
  status            text NOT NULL CHECK (status IN ('needs_review','awaiting_payment','paid','expired','cancelled','refunded','review_required')),
  brief             jsonb NOT NULL,
  brief_flags       jsonb NOT NULL DEFAULT '[]',
  expires_at        timestamptz NOT NULL,
  paid_at           timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX orders_status_idx ON orders (status, created_at);

CREATE TABLE payments (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  order_id        uuid NOT NULL UNIQUE REFERENCES orders(id),
  provider_trx_id text UNIQUE,
  session_id      text,
  checkout_url    text,
  amount          bigint NOT NULL,
  mode            text NOT NULL CHECK (mode IN ('sandbox','production')),
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','failed','expired','cancelled','refunded','review_required')),
  note            text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE payment_events (
  id          bigserial PRIMARY KEY,
  reference   text NOT NULL,
  trx_id      text NOT NULL,
  source      text NOT NULL CHECK (source IN ('callback','reconcile','return')),
  outcome     text NOT NULL,
  payload     text NOT NULL DEFAULT '',
  received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_events_ref_idx ON payment_events (reference);

CREATE TABLE campaigns (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  order_id       uuid NOT NULL UNIQUE REFERENCES orders(id),
  client_id      uuid NOT NULL REFERENCES clients(id),
  niche          text NOT NULL,
  cities         jsonb NOT NULL,
  business_types jsonb NOT NULL,
  quota          int NOT NULL,
  deadline       timestamptz NOT NULL,
  status         text NOT NULL DEFAULT 'running' CHECK (status IN ('running','awaiting_delivery','delivered','paused','failed')),
  pause_reason   text NOT NULL DEFAULT '',
  delivered_at   timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX campaigns_status_idx ON campaigns (status);

CREATE TABLE jobs (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id  uuid NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
  kind         text NOT NULL DEFAULT 'research' CHECK (kind IN ('research','replacement')),
  status       text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','failed','timed_out')),
  target       int NOT NULL,
  attempts     int NOT NULL DEFAULT 0,
  claimed_at   timestamptz,
  heartbeat_at timestamptz,
  finished_at  timestamptz,
  summary      text NOT NULL DEFAULT '',
  error        text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX jobs_status_idx ON jobs (status, created_at);
-- Hanya satu job riset yang berjalan dalam satu waktu.
CREATE UNIQUE INDEX jobs_one_running ON jobs ((true)) WHERE status = 'running';

CREATE TABLE prospects (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name          text NOT NULL,
  name_norm     text NOT NULL,
  category      text NOT NULL,
  city          text NOT NULL,
  city_norm     text NOT NULL,
  province      text NOT NULL DEFAULT '',
  website       text NOT NULL DEFAULT '',
  domain_norm   text,
  company_email text NOT NULL DEFAULT '',
  company_phone text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX prospects_domain_uniq ON prospects (domain_norm) WHERE domain_norm IS NOT NULL;
CREATE UNIQUE INDEX prospects_name_city_uniq ON prospects (name_norm, city_norm) WHERE domain_norm IS NULL;

CREATE TABLE prospect_sources (
  id          bigserial PRIMARY KEY,
  prospect_id uuid NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
  url         text NOT NULL,
  evidence    text NOT NULL DEFAULT '',
  verified_at timestamptz NOT NULL,
  UNIQUE (prospect_id, url)
);

CREATE TABLE campaign_prospects (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id uuid NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
  prospect_id uuid NOT NULL REFERENCES prospects(id) ON DELETE CASCADE,
  job_id      uuid REFERENCES jobs(id) ON DELETE SET NULL,
  score       int NOT NULL DEFAULT 0,
  criteria    jsonb NOT NULL DEFAULT '[]',
  status      text NOT NULL CHECK (status IN ('approved','rejected','needs_review','delivered')),
  qc_reason   text NOT NULL DEFAULT '',
  reported_at timestamptz,
  report_note text NOT NULL DEFAULT '',
  delivery_id uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (campaign_id, prospect_id)
);
CREATE INDEX campaign_prospects_status_idx ON campaign_prospects (campaign_id, status);

CREATE TABLE deliveries (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  campaign_id  uuid NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
  count        int NOT NULL,
  email_status text NOT NULL DEFAULT 'pending',
  sent_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE suppression (
  hash       text PRIMARY KEY,
  kind       text NOT NULL CHECK (kind IN ('domain','name_city')),
  reason     text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE agent_tokens (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name         text NOT NULL,
  token_hash   text NOT NULL UNIQUE,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at   timestamptz
);

CREATE TABLE settings (
  key        text PRIMARY KEY,
  value      jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE alerts (
  id          bigserial PRIMARY KEY,
  kind        text NOT NULL,
  message     text NOT NULL,
  ref         text NOT NULL DEFAULT '',
  resolved_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX alerts_open_idx ON alerts (created_at) WHERE resolved_at IS NULL;

CREATE TABLE audit_logs (
  id         bigserial PRIMARY KEY,
  actor      text NOT NULL,
  action     text NOT NULL,
  object     text NOT NULL DEFAULT '',
  detail     jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Audit log hanya bisa ditambah.
CREATE FUNCTION audit_logs_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit_logs bersifat append-only';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER audit_logs_no_change BEFORE UPDATE OR DELETE ON audit_logs
  FOR EACH ROW EXECUTE FUNCTION audit_logs_append_only();

INSERT INTO packages (code, name, price, quota, days, active, sort) VALUES
  ('pilot',    'Pilot',    400000,  25, 30, true,  1),
  ('starter',  'Starter',  750000,  50, 30, true,  2),
  ('business', 'Business', 1500000, 100, 30, true,  3),
  ('growth',   'Growth',   2500000, 200, 30, false, 4);

INSERT INTO settings (key, value) VALUES
  ('autonomy_level', '"calibration"'),
  ('niche', '"kemasan-makanan"'),
  ('daily_job_limit', '6'),
  ('job_timeout_minutes', '60'),
  ('max_jobs_per_campaign', '4'),
  ('exclusivity_days', '90');
