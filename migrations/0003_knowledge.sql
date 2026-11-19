-- 0003：资料知识库与分站经验记忆。
-- 表族：documents / document_versions / chunks / embedding_spaces / chunk_embeddings /
--       retrieval_runs / retrieval_hits / conclusions / memories。
-- 沿用 0001 的 FORCE RLS、组合外键 sites(workspace_id,id) 与应用角色 mygo_seo_app。
-- 向量存储使用 BYTEA 小端 float32（不要求 pgvector），余弦计算在 Go 侧完成。

-- 资料文档：站点内以 doc_key 唯一；删除采用软删除，检索立即不可见。
CREATE TABLE documents (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  doc_key TEXT NOT NULL,
  doc_type TEXT NOT NULL DEFAULT 'note',
  title TEXT NOT NULL DEFAULT '',
  source_uri TEXT NOT NULL DEFAULT '',
  license TEXT NOT NULL DEFAULT '',
  -- 可见范围：site/public 参与常规检索；restricted/private 收紧后不可见。
  visibility TEXT NOT NULL DEFAULT 'site' CHECK (visibility IN ('site', 'public', 'restricted', 'private')),
  deleted_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, doc_key),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX documents_scope_idx ON documents (workspace_id, site_id, id);
CREATE INDEX documents_visible_idx ON documents (workspace_id, site_id) WHERE deleted_at IS NULL;

-- 文档版本：修订生成新版本，不覆盖历史事实；每个文档最多一个 is_current。
CREATE TABLE document_versions (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  document_id BIGINT NOT NULL,
  version_no INT NOT NULL CHECK (version_no > 0),
  content TEXT NOT NULL,
  content_sha256 TEXT NOT NULL,
  source_uri TEXT NOT NULL DEFAULT '',
  license TEXT NOT NULL DEFAULT '',
  observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  is_current BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (document_id, version_no),
  UNIQUE (document_id, content_sha256),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, document_id)
    REFERENCES documents(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX document_versions_current_uniq
  ON document_versions (document_id) WHERE is_current;

-- 分块：保留原文与字节位置；tsv 用 simple 配置，中文子串由 ILIKE 兜底。
CREATE TABLE chunks (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  document_version_id BIGINT NOT NULL,
  chunk_no INT NOT NULL CHECK (chunk_no >= 0),
  content TEXT NOT NULL,
  start_offset INT NOT NULL CHECK (start_offset >= 0),
  end_offset INT NOT NULL CHECK (end_offset >= start_offset),
  tsv TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (document_version_id, chunk_no),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, document_version_id)
    REFERENCES document_versions(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE INDEX chunks_version_idx ON chunks (workspace_id, site_id, document_version_id);
CREATE INDEX chunks_tsv_idx ON chunks USING GIN (tsv);

-- 向量空间：每个 space 固定 provider/model/revision/dimensions/distance/normalization；
-- 换模型建立新空间，旧空间保留可回滚，不同空间不混算距离。
CREATE TABLE embedding_spaces (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  revision TEXT NOT NULL DEFAULT '',
  dimensions INT NOT NULL CHECK (dimensions > 0),
  distance TEXT NOT NULL DEFAULT 'cosine',
  normalization TEXT NOT NULL DEFAULT 'none',
  status TEXT NOT NULL DEFAULT 'building' CHECK (status IN ('active', 'inactive', 'building')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, provider, model, revision, dimensions, distance, normalization),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX embedding_spaces_active_idx ON embedding_spaces (workspace_id, site_id, status);

-- 向量记录：chunk_id 与 memory_id 互斥；同一空间内按对象唯一，重复补算幂等。
-- 回滚依赖旧空间的行不被覆盖，因此不在此表内做单行更新复用。
CREATE TABLE chunk_embeddings (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  space_id BIGINT NOT NULL,
  chunk_id BIGINT,
  memory_id BIGINT,
  dim INT NOT NULL CHECK (dim > 0),
  -- float32 小端字节；不依赖 pgvector 扩展。
  embedding BYTEA NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK ((chunk_id IS NOT NULL) <> (memory_id IS NOT NULL)),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, space_id)
    REFERENCES embedding_spaces(workspace_id, site_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, chunk_id)
    REFERENCES chunks(workspace_id, site_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX chunk_embeddings_chunk_key
  ON chunk_embeddings (space_id, chunk_id) WHERE chunk_id IS NOT NULL;
CREATE UNIQUE INDEX chunk_embeddings_memory_key
  ON chunk_embeddings (space_id, memory_id) WHERE memory_id IS NOT NULL;
CREATE INDEX chunk_embeddings_space_idx ON chunk_embeddings (workspace_id, site_id, space_id);

-- 检索记录：保存查询、模式（keyword_only/hybrid）与实际使用的空间。
CREATE TABLE retrieval_runs (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  query TEXT NOT NULL,
  mode TEXT NOT NULL CHECK (mode IN ('keyword_only', 'hybrid')),
  space_id BIGINT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, space_id)
    REFERENCES embedding_spaces(workspace_id, site_id, id) ON DELETE SET NULL
);

CREATE INDEX retrieval_runs_scope_idx ON retrieval_runs (workspace_id, site_id, created_at DESC);

-- 检索命中：绑定 document_version + chunk + 原文位置，或绑定结论记忆。
CREATE TABLE retrieval_hits (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  run_id BIGINT NOT NULL,
  rank INT NOT NULL CHECK (rank > 0),
  kind TEXT NOT NULL CHECK (kind IN ('document', 'conclusion')),
  document_version_id BIGINT,
  chunk_id BIGINT,
  memory_id BIGINT,
  conclusion_id BIGINT,
  score DOUBLE PRECISION NOT NULL DEFAULT 0,
  source TEXT NOT NULL CHECK (source IN ('keyword', 'vector')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (run_id, rank),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, run_id)
    REFERENCES retrieval_runs(workspace_id, site_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, chunk_id)
    REFERENCES chunks(workspace_id, site_id, id) ON DELETE CASCADE
);

-- 经验结论：任务终态沉淀；同站同节点同类型同正文幂等。
CREATE TABLE conclusions (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  node_id TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'note',
  state TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL,
  body_sha256 TEXT NOT NULL,
  meta JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  UNIQUE (workspace_id, site_id, node_id, kind, state, body_sha256),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX conclusions_scope_idx ON conclusions (workspace_id, site_id, created_at DESC);

-- 长期记忆：正文按站点去重（不同站同文不共享）；embedding 记录在 chunk_embeddings。
CREATE TABLE memories (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id BIGINT NOT NULL,
  site_id BIGINT NOT NULL,
  conclusion_id BIGINT,
  agent TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'note',
  body TEXT NOT NULL,
  body_sha256 TEXT NOT NULL,
  meta JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, site_id, id),
  UNIQUE (workspace_id, site_id, body_sha256),
  FOREIGN KEY (workspace_id, site_id) REFERENCES sites(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, site_id, conclusion_id)
    REFERENCES conclusions(workspace_id, site_id, id) ON DELETE SET NULL
);

CREATE INDEX memories_scope_idx ON memories (workspace_id, site_id, created_at DESC);

-- 记忆向量外键补充：先建 memories 再补 chunk_embeddings 的 memory_id 组合外键。
ALTER TABLE chunk_embeddings
  ADD CONSTRAINT chunk_embeddings_memory_fk
  FOREIGN KEY (workspace_id, site_id, memory_id)
  REFERENCES memories(workspace_id, site_id, id) ON DELETE CASCADE;

ALTER TABLE retrieval_hits
  ADD CONSTRAINT retrieval_hits_memory_fk
  FOREIGN KEY (workspace_id, site_id, memory_id)
  REFERENCES memories(workspace_id, site_id, id) ON DELETE CASCADE;

ALTER TABLE retrieval_hits
  ADD CONSTRAINT retrieval_hits_conclusion_fk
  FOREIGN KEY (workspace_id, site_id, conclusion_id)
  REFERENCES conclusions(workspace_id, site_id, id) ON DELETE CASCADE;

ALTER TABLE retrieval_hits
  ADD CONSTRAINT retrieval_hits_version_fk
  FOREIGN KEY (workspace_id, site_id, document_version_id)
  REFERENCES document_versions(workspace_id, site_id, id) ON DELETE CASCADE;

-- RLS：全部知识库表沿用站点级策略，应用角色无 BYPASSRLS。
ALTER TABLE documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE documents FORCE ROW LEVEL SECURITY;
CREATE POLICY documents_site ON documents
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE document_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY document_versions_site ON document_versions
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY chunks_site ON chunks
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE embedding_spaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE embedding_spaces FORCE ROW LEVEL SECURITY;
CREATE POLICY embedding_spaces_site ON embedding_spaces
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE chunk_embeddings ENABLE ROW LEVEL SECURITY;
ALTER TABLE chunk_embeddings FORCE ROW LEVEL SECURITY;
CREATE POLICY chunk_embeddings_site ON chunk_embeddings
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE retrieval_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE retrieval_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY retrieval_runs_site ON retrieval_runs
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE retrieval_hits ENABLE ROW LEVEL SECURITY;
ALTER TABLE retrieval_hits FORCE ROW LEVEL SECURITY;
CREATE POLICY retrieval_hits_site ON retrieval_hits
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE conclusions ENABLE ROW LEVEL SECURITY;
ALTER TABLE conclusions FORCE ROW LEVEL SECURITY;
CREATE POLICY conclusions_site ON conclusions
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

ALTER TABLE memories ENABLE ROW LEVEL SECURITY;
ALTER TABLE memories FORCE ROW LEVEL SECURITY;
CREATE POLICY memories_site ON memories
  USING (workspace_id = current_workspace_id() AND site_id = current_site_id())
  WITH CHECK (workspace_id = current_workspace_id() AND site_id = current_site_id());

-- 应用角色授权：新表与新建序列需要单独授权，迁移角色与应用角色保持分离。
GRANT SELECT, INSERT, UPDATE, DELETE ON
  documents, document_versions, chunks, embedding_spaces, chunk_embeddings,
  retrieval_runs, retrieval_hits, conclusions, memories
  TO mygo_seo_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO mygo_seo_app;
