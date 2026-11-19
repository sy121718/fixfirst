-- 0001：核心表族、作用域、RLS、任务租约、审批、预算与 outbox。
-- 迁移角色与应用角色分离：本文件由迁移角色执行，运行期使用 mygo_seo_app。

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'mygo_seo_app') THEN
    CREATE ROLE mygo_seo_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'mygo_seo_bootstrap') THEN
    CREATE ROLE mygo_seo_bootstrap NOLOGIN NOSUPERUSER NOBYPASSRLS;
  END IF;
END
$$;

ALTER ROLE mygo_seo_app NOLOGIN NOSUPERUSER NOBYPASSRLS;
ALTER ROLE mygo_seo_bootstrap NOLOGIN NOSUPERUSER NOBYPASSRLS;

CREATE TABLE workspaces (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sites (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  site_key TEXT NOT NULL,
  domain TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, site_key)
);

CREATE TABLE provider_connections (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  provider TEXT NOT NULL,
  credential_ref TEXT,
  status TEXT NOT NULL DEFAULT 'disconnected',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
);

CREATE TABLE jobs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  state TEXT NOT NULL DEFAULT 'draft',
  version BIGINT NOT NULL DEFAULT 0,
  goal TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (id, workspace_id, site_id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX jobs_scope_state_idx ON jobs (workspace_id, site_id, state);

CREATE TABLE job_nodes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  state TEXT NOT NULL DEFAULT 'pending',
  version BIGINT NOT NULL DEFAULT 0,
  attempts INT NOT NULL DEFAULT 0,
  worker TEXT,
  lease_until TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (id, workspace_id, site_id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (job_id, workspace_id, site_id) REFERENCES jobs(id, workspace_id, site_id) ON DELETE CASCADE
);

CREATE INDEX job_nodes_claim_idx ON job_nodes (workspace_id, site_id, state, lease_until);

CREATE TABLE job_events (
  job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  kind TEXT NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (job_id, seq),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (job_id, workspace_id, site_id) REFERENCES jobs(id, workspace_id, site_id) ON DELETE CASCADE
);

CREATE TABLE tool_calls (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  job_node_id UUID REFERENCES job_nodes(id) ON DELETE CASCADE,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  operation TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  params_hash TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'started',
  attempt INT NOT NULL DEFAULT 1,
  remote_id TEXT,
  readback JSONB,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (job_node_id, workspace_id, site_id) REFERENCES job_nodes(id, workspace_id, site_id) ON DELETE CASCADE
);

CREATE INDEX tool_calls_unknown_idx ON tool_calls (workspace_id, site_id, status);

CREATE TABLE approvals (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  operation TEXT NOT NULL,
  target TEXT NOT NULL,
  params_hash TEXT NOT NULL,
  version BIGINT NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'pending',
  expires_at TIMESTAMPTZ NOT NULL,
  approved_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE budgets (
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  currency TEXT NOT NULL,
  limit_amount NUMERIC(18,6) NOT NULL CHECK (limit_amount >= 0),
  reserved_amount NUMERIC(18,6) NOT NULL DEFAULT 0 CHECK (reserved_amount >= 0),
  spent_amount NUMERIC(18,6) NOT NULL DEFAULT 0 CHECK (spent_amount >= 0),
  PRIMARY KEY (workspace_id, site_id, currency),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE budget_reservations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  currency TEXT NOT NULL,
  amount NUMERIC(18,6) NOT NULL CHECK (amount > 0),
  status TEXT NOT NULL DEFAULT 'reserved',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  settled_at TIMESTAMPTZ,
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE artifacts (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  kind TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  uri TEXT NOT NULL DEFAULT '',
  location TEXT NOT NULL DEFAULT '',
  observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE outbox (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  topic TEXT NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at TIMESTAMPTZ,
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE bootstrap_state (
  id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  workspace_id BIGINT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  completed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 作用域读取函数：SET LOCAL 在事务结束时自动清理，连接池复用不泄漏上下文。
CREATE OR REPLACE FUNCTION current_workspace_id() RETURNS BIGINT
LANGUAGE sql STABLE AS $$
  SELECT nullif(current_setting('app.workspace_id', true), '')::BIGINT
$$;

CREATE OR REPLACE FUNCTION current_site_id() RETURNS BIGINT
LANGUAGE sql STABLE AS $$
  SELECT nullif(current_setting('app.site_id', true), '')::BIGINT
$$;

ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
CREATE POLICY workspaces_app ON workspaces
  TO mygo_seo_app
  USING (id = current_workspace_id())
  WITH CHECK (false);
CREATE POLICY workspaces_bootstrap ON workspaces
  TO mygo_seo_bootstrap
  USING (true)
  WITH CHECK (true);

ALTER TABLE sites ENABLE ROW LEVEL SECURITY;
ALTER TABLE sites FORCE ROW LEVEL SECURITY;
CREATE POLICY sites_workspace ON sites
  USING (workspace_id = current_workspace_id())
  WITH CHECK (workspace_id = current_workspace_id());

ALTER TABLE provider_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE provider_connections FORCE ROW LEVEL SECURITY;
CREATE POLICY provider_connections_workspace ON provider_connections
  USING (workspace_id = current_workspace_id())
  WITH CHECK (workspace_id = current_workspace_id());

ALTER TABLE jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY jobs_site ON jobs
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE job_nodes ENABLE ROW LEVEL SECURITY;
ALTER TABLE job_nodes FORCE ROW LEVEL SECURITY;
CREATE POLICY job_nodes_site ON job_nodes
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE job_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE job_events FORCE ROW LEVEL SECURITY;
CREATE POLICY job_events_site ON job_events
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE tool_calls ENABLE ROW LEVEL SECURITY;
ALTER TABLE tool_calls FORCE ROW LEVEL SECURITY;
CREATE POLICY tool_calls_site ON tool_calls
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE approvals FORCE ROW LEVEL SECURITY;
CREATE POLICY approvals_site ON approvals
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE budgets FORCE ROW LEVEL SECURITY;
CREATE POLICY budgets_site ON budgets
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE budget_reservations ENABLE ROW LEVEL SECURITY;
ALTER TABLE budget_reservations FORCE ROW LEVEL SECURITY;
CREATE POLICY budget_reservations_site ON budget_reservations
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE artifacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE artifacts FORCE ROW LEVEL SECURITY;
CREATE POLICY artifacts_site ON artifacts
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY outbox_site ON outbox
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

GRANT USAGE ON SCHEMA public TO mygo_seo_app, mygo_seo_bootstrap;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO mygo_seo_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO mygo_seo_app;

-- 应用角色不得自行创建空间或改写初始化事实；bootstrap 使用独立狭窄角色。
REVOKE INSERT, UPDATE, DELETE ON workspaces FROM mygo_seo_app;
REVOKE ALL ON bootstrap_state FROM mygo_seo_app;
REVOKE ALL ON schema_migrations FROM mygo_seo_app;
GRANT SELECT ON workspaces TO mygo_seo_app;

GRANT SELECT ON bootstrap_state TO mygo_seo_bootstrap;
GRANT SELECT, INSERT ON workspaces TO mygo_seo_bootstrap;
GRANT INSERT ON bootstrap_state TO mygo_seo_bootstrap;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO mygo_seo_bootstrap;
