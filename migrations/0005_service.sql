-- 0005：常驻服务最小表族：机器/凭据、持久计划与运行记录、通知 outbox、
-- URL Inspection 配额、机器同步记录与冲突审计。
-- 沿用 0001 的 FORCE RLS、组合外键 sites(workspace_id, id) 与 mygo_seo_app 授权模型。
-- 本迁移不引入新秘密存储：机器凭据只保存摘要；webhook 签名密钥由服务内存中的密钥环保存，不入库。

-- 机器绑定：凭据只保存 SHA-256 摘要，撤销后不可认证；轮换提升 credential_version。
CREATE TABLE machines (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL,
  credential_version INT NOT NULL DEFAULT 1 CHECK (credential_version > 0),
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ,
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, name)
);

-- 持久计划：唯一键 = 工作区 + 站点 + 计划类型 + 计划键，重复登记复用同一行。
CREATE TABLE scheduled_jobs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  kind TEXT NOT NULL,
  schedule_key TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  hour INT NOT NULL CHECK (hour BETWEEN 0 AND 23),
  minute INT NOT NULL CHECK (minute BETWEEN 0 AND 59),
  weekday INT NOT NULL DEFAULT 1 CHECK (weekday BETWEEN 0 AND 6),
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  UNIQUE (workspace_id, site_id, kind, schedule_key),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

-- 运行记录：同一计划同一周期最多一次，唯一键承担跨进程去重。
CREATE TABLE scheduled_job_runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  schedule_id UUID NOT NULL,
  period_key TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'running',
  detail JSONB NOT NULL DEFAULT '{}'::jsonb,
  started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  UNIQUE (schedule_id, period_key),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (schedule_id, workspace_id, site_id)
    REFERENCES scheduled_jobs(id, workspace_id, site_id) ON DELETE CASCADE
);

CREATE INDEX scheduled_job_runs_scope_idx
  ON scheduled_job_runs (workspace_id, site_id, started_at);

-- 通知 outbox：去重键限制同一站点同一事件只入队一次。
-- 签名版本在投递时取当前密钥版本，密钥轮换不改写历史行。
CREATE TABLE notification_outbox (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  dedupe_key TEXT NOT NULL,
  event_type TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'delivered', 'failed')),
  attempts INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_attempt_at TIMESTAMPTZ,
  last_error TEXT,
  delivered_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, dedupe_key),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX notification_outbox_due_idx
  ON notification_outbox (workspace_id, site_id, status, next_attempt_at);

-- URL Inspection 配额：按站点/日期/配额类型计数；超额必须显式失败并保留计数证据。
CREATE TABLE quota_usage (
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  quota_kind TEXT NOT NULL,
  quota_day DATE NOT NULL,
  used INT NOT NULL DEFAULT 0 CHECK (used >= 0),
  limit_amount INT NOT NULL CHECK (limit_amount >= 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, site_id, quota_kind, quota_day),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

-- 机器同步记录：以版本与来源时间戳裁决冲突，冲突不覆盖本地内容。
CREATE TABLE sync_records (
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  version BIGINT NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  source_updated_at TIMESTAMPTZ NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, site_id, entity, entity_id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

-- 冲突审计：保留被拒批次的版本、时间与原因，供人工裁决。
CREATE TABLE sync_conflicts (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  reason TEXT NOT NULL,
  incoming_version BIGINT NOT NULL,
  local_version BIGINT NOT NULL,
  incoming_at TIMESTAMPTZ NOT NULL,
  local_at TIMESTAMPTZ NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX sync_conflicts_scope_idx
  ON sync_conflicts (workspace_id, site_id, created_at);

-- 机器属于工作区级对象；撤销后认证与任务领取必须失败。
ALTER TABLE machines ENABLE ROW LEVEL SECURITY;
ALTER TABLE machines FORCE ROW LEVEL SECURITY;
CREATE POLICY machines_workspace ON machines
  USING (workspace_id = current_workspace_id())
  WITH CHECK (workspace_id = current_workspace_id());

ALTER TABLE scheduled_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE scheduled_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY scheduled_jobs_site ON scheduled_jobs
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE scheduled_job_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE scheduled_job_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY scheduled_job_runs_site ON scheduled_job_runs
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE notification_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY notification_outbox_site ON notification_outbox
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE quota_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE quota_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY quota_usage_site ON quota_usage
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE sync_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE sync_records FORCE ROW LEVEL SECURITY;
CREATE POLICY sync_records_site ON sync_records
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE sync_conflicts ENABLE ROW LEVEL SECURITY;
ALTER TABLE sync_conflicts FORCE ROW LEVEL SECURITY;
CREATE POLICY sync_conflicts_site ON sync_conflicts
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON
  machines, scheduled_jobs, scheduled_job_runs, notification_outbox,
  quota_usage, sync_records, sync_conflicts
  TO mygo_seo_app;
GRANT USAGE, SELECT ON SEQUENCE sync_conflicts_id_seq TO mygo_seo_app;
