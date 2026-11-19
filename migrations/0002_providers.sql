-- 0002：提供方原始数据持久化。沿用例隔离：所有站点数据带组合外键到 sites(workspace_id, id)，
-- 启用并强制 RLS；应用角色为 mygo_seo_app，迁移角色与应用角色分离。

CREATE TABLE collections (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  provider TEXT NOT NULL,
  kind TEXT NOT NULL,
  source TEXT NOT NULL,
  status TEXT NOT NULL,
  range_start DATE,
  range_end DATE,
  dimensions JSONB NOT NULL DEFAULT '[]'::jsonb,
  observed_at TIMESTAMPTZ NOT NULL,
  warnings JSONB NOT NULL DEFAULT '[]'::jsonb,
  row_count INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX collections_scope_idx ON collections (workspace_id, site_id, provider, kind, created_at DESC);

CREATE TABLE raw_artifacts (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  collection_id BIGINT NOT NULL,
  kind TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  body JSONB,
  observed_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, collection_id)
    REFERENCES collections(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE INDEX raw_artifacts_collection_idx ON raw_artifacts (workspace_id, site_id, collection_id);

-- 通用行表：键与指标以 jsonb 保存，保留“缺失不等于 0”的原貌。
CREATE TABLE collection_rows (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  collection_id BIGINT NOT NULL,
  row_index INT NOT NULL,
  keys JSONB NOT NULL DEFAULT '[]'::jsonb,
  metrics JSONB NOT NULL DEFAULT '{}'::jsonb,
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, collection_id)
    REFERENCES collections(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE INDEX collection_rows_collection_idx ON collection_rows (workspace_id, site_id, collection_id, row_index);

-- GSC 搜索分析的结构化行：指标可空，用于区分“上游未返回”和 0。
CREATE TABLE gsc_rows (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  collection_id BIGINT NOT NULL,
  row_index INT NOT NULL,
  search_type TEXT NOT NULL DEFAULT 'web',
  data_state TEXT NOT NULL DEFAULT 'final',
  query TEXT,
  page TEXT,
  country TEXT,
  device TEXT,
  search_appearance TEXT,
  clicks NUMERIC,
  impressions NUMERIC,
  ctr NUMERIC,
  position NUMERIC,
  dimensions JSONB NOT NULL DEFAULT '[]'::jsonb,
  keys JSONB NOT NULL DEFAULT '[]'::jsonb,
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, collection_id)
    REFERENCES collections(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE INDEX gsc_rows_collection_idx ON gsc_rows (workspace_id, site_id, collection_id, row_index);

-- GA4 报表的结构化行：指标保存在 jsonb 中，缺失键即上游未返回。
CREATE TABLE ga4_rows (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  collection_id BIGINT NOT NULL,
  row_index INT NOT NULL,
  property_id TEXT NOT NULL,
  dimensions JSONB NOT NULL DEFAULT '[]'::jsonb,
  metrics JSONB NOT NULL DEFAULT '{}'::jsonb,
  metadata JSONB,
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, collection_id)
    REFERENCES collections(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE INDEX ga4_rows_collection_idx ON ga4_rows (workspace_id, site_id, collection_id, row_index);

ALTER TABLE collections ENABLE ROW LEVEL SECURITY;
ALTER TABLE collections FORCE ROW LEVEL SECURITY;
CREATE POLICY collections_site ON collections
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE raw_artifacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE raw_artifacts FORCE ROW LEVEL SECURITY;
CREATE POLICY raw_artifacts_site ON raw_artifacts
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE collection_rows ENABLE ROW LEVEL SECURITY;
ALTER TABLE collection_rows FORCE ROW LEVEL SECURITY;
CREATE POLICY collection_rows_site ON collection_rows
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE gsc_rows ENABLE ROW LEVEL SECURITY;
ALTER TABLE gsc_rows FORCE ROW LEVEL SECURITY;
CREATE POLICY gsc_rows_site ON gsc_rows
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE ga4_rows ENABLE ROW LEVEL SECURITY;
ALTER TABLE ga4_rows FORCE ROW LEVEL SECURITY;
CREATE POLICY ga4_rows_site ON ga4_rows
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON collections, raw_artifacts, collection_rows, gsc_rows, ga4_rows
  TO mygo_seo_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO mygo_seo_app;
