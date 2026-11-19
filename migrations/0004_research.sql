-- 0004：研究提供方任务、用量账本与研究缓存；沿用 0001 的 FORCE RLS 与组合外键。

-- 提供方异步任务：付费发起后立即持久化 task ID。断线时以 unknown 状态保留，
-- 只能经免费轮询或人工核对续取，不允许盲目重发付费请求。
CREATE TABLE provider_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  provider TEXT NOT NULL,
  action TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  provider_task_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  cost_amount NUMERIC(18,6),
  currency TEXT NOT NULL DEFAULT 'USD',
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX provider_tasks_lookup_idx
  ON provider_tasks (workspace_id, site_id, provider_task_id);
CREATE INDEX provider_tasks_status_idx
  ON provider_tasks (workspace_id, site_id, status);

-- 用量账本：预估、预留、实际均为 numeric；实际费用未知时 actual 为 NULL，
-- 显示层必须输出 unknown，不得折算为 0。
CREATE TABLE usage_ledger (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  provider TEXT NOT NULL,
  action TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  reservation_id UUID,
  currency TEXT NOT NULL DEFAULT 'USD',
  estimated NUMERIC(18,6),
  reserved NUMERIC(18,6),
  actual NUMERIC(18,6),
  cost_source TEXT NOT NULL DEFAULT 'unknown',
  cache_hit BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX usage_ledger_scope_idx ON usage_ledger (workspace_id, site_id, created_at);

-- 研究结果缓存：按请求键复用，不重复计费；refresh 绕过读取并重新计费。
CREATE TABLE research_cache (
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  cache_key TEXT NOT NULL,
  provider TEXT NOT NULL,
  action TEXT NOT NULL,
  payload JSONB NOT NULL,
  currency TEXT NOT NULL DEFAULT 'USD',
  cost_amount NUMERIC(18,6),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (workspace_id, site_id, cache_key),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX research_cache_expiry_idx ON research_cache (workspace_id, site_id, expires_at);

ALTER TABLE provider_tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE provider_tasks FORCE ROW LEVEL SECURITY;
CREATE POLICY provider_tasks_site ON provider_tasks
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE usage_ledger ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_ledger FORCE ROW LEVEL SECURITY;
CREATE POLICY usage_ledger_site ON usage_ledger
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE research_cache ENABLE ROW LEVEL SECURITY;
ALTER TABLE research_cache FORCE ROW LEVEL SECURITY;
CREATE POLICY research_cache_site ON research_cache
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON provider_tasks, usage_ledger, research_cache TO mygo_seo_app;
GRANT USAGE, SELECT ON SEQUENCE usage_ledger_id_seq TO mygo_seo_app;
