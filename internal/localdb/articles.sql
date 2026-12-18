-- 文章属于工作区；站点断开 Google 授权不删除本地记录。
CREATE TABLE IF NOT EXISTS articles (
    id TEXT PRIMARY KEY CHECK (id GLOB 'a_?*'),
    workspace_id INTEGER NOT NULL,
    title TEXT NOT NULL,
    slug TEXT NOT NULL DEFAULT '',
    excerpt TEXT NOT NULL DEFAULT '',
    format TEXT NOT NULL CHECK (format IN ('comparison','buying_guide','product_guide','flavour_guide','troubleshooting','regulatory_guide','technical_explainer')),
    body_html TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('draft','reviewing','approved','archived')),
    base_sha256 TEXT NOT NULL,
    rendered_sha256 TEXT NOT NULL DEFAULT '',
    source_run_id TEXT NOT NULL DEFAULT '',
    skill_snapshot_json TEXT NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS articles_workspace ON articles(workspace_id, updated_at DESC);
CREATE TABLE IF NOT EXISTS skill_snapshots (
    pkg_hash TEXT PRIMARY KEY,
    skill_name TEXT NOT NULL,
    manifest_version TEXT NOT NULL,
    skill_md TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS article_runs (
    id TEXT PRIMARY KEY,
    article_id TEXT NOT NULL REFERENCES articles(id),
    current_stage TEXT NOT NULL CHECK (current_stage IN ('topic','brief','draft','hard_gate','audit','revise','manifest','done')),
    revision_count INTEGER NOT NULL DEFAULT 0 CHECK (revision_count BETWEEN 0 AND 4),
    status TEXT NOT NULL CHECK (status IN ('running','paused','completed','failed','blocked')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, article_id)
);
CREATE TABLE IF NOT EXISTS article_run_stages (
    run_id TEXT NOT NULL REFERENCES article_runs(id),
    stage TEXT NOT NULL,
    revision_no INTEGER NOT NULL,
    attempt INTEGER NOT NULL,
    input_sha256 TEXT NOT NULL,
    output_json TEXT NOT NULL DEFAULT 'null',
    status TEXT NOT NULL CHECK (status IN ('claimed','in_flight','committed','failed','unknown')),
    claimed_by TEXT NOT NULL,
    claimed_at INTEGER NOT NULL,
    committed_at INTEGER,
    PRIMARY KEY (run_id, stage, revision_no, attempt)
);
CREATE UNIQUE INDEX IF NOT EXISTS article_run_one_active ON article_run_stages(run_id) WHERE status IN ('claimed','in_flight');
CREATE TABLE IF NOT EXISTS article_skill_reads (
    id INTEGER PRIMARY KEY,
    run_id TEXT NOT NULL,
    article_id TEXT NOT NULL,
    pkg_hash TEXT NOT NULL REFERENCES skill_snapshots(pkg_hash),
    file_path TEXT NOT NULL,
    file_sha256 TEXT NOT NULL,
    injected_range TEXT NOT NULL,
    content_snapshot TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (run_id, article_id) REFERENCES article_runs(id, article_id)
);
CREATE INDEX IF NOT EXISTS article_skill_reads_run ON article_skill_reads(run_id, id);
CREATE TABLE IF NOT EXISTS site_policies (
    site_key TEXT PRIMARY KEY CHECK (site_key <> '_shared'),
    industry_scope TEXT NOT NULL,
    market_code TEXT NOT NULL,
    image_policy TEXT NOT NULL,
    style_guide_md TEXT NOT NULL DEFAULT '',
    policy_sha256 TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS article_variants (
    id TEXT PRIMARY KEY,
    article_id TEXT NOT NULL REFERENCES articles(id),
    site_key TEXT NOT NULL CHECK (site_key <> '_shared'),
    version INTEGER NOT NULL CHECK (version > 0),
    body_html TEXT NOT NULL,
    seo_meta_json TEXT NOT NULL DEFAULT '{}',
    variant_sha256 TEXT NOT NULL,
    rendered_sha256 TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('manual','ai')),
    model TEXT NOT NULL DEFAULT '',
    base_sha256 TEXT NOT NULL,
    diff_json TEXT NOT NULL DEFAULT '{}',
    created_at INTEGER NOT NULL,
    approved_at INTEGER,
    status TEXT NOT NULL CHECK (status IN ('draft','approved','stale','superseded')),
    UNIQUE(article_id, site_key, version),
    UNIQUE(id, article_id),
    UNIQUE(id, article_id, site_key)
);
CREATE TABLE IF NOT EXISTS article_reviews (
    id INTEGER PRIMARY KEY,
    article_id TEXT NOT NULL REFERENCES articles(id),
    variant_id TEXT,
    draft_sha256 TEXT NOT NULL,
    rendered_sha256 TEXT NOT NULL,
    review_policy_sha256 TEXT NOT NULL,
    reviewer TEXT NOT NULL CHECK (trim(reviewer) <> ''),
    verdict TEXT NOT NULL CHECK (verdict IN ('pass','revise','reject','blocked')),
    checks_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (variant_id, article_id) REFERENCES article_variants(id, article_id)
);
CREATE INDEX IF NOT EXISTS article_reviews_latest ON article_reviews(article_id, variant_id, id DESC);
CREATE TABLE IF NOT EXISTS publish_channels (
    id TEXT PRIMARY KEY,
    site_key TEXT NOT NULL CHECK (site_key <> '_shared'),
    kind TEXT NOT NULL CHECK (kind IN ('wordpress','custom_http')),
    name TEXT NOT NULL,
    config_json TEXT NOT NULL,
    credential_ref TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(id, site_key)
);
CREATE INDEX IF NOT EXISTS publish_channels_site ON publish_channels(site_key, enabled);
CREATE TABLE IF NOT EXISTS publish_targets (
    id TEXT PRIMARY KEY,
    article_id TEXT NOT NULL REFERENCES articles(id),
    site_key TEXT NOT NULL CHECK (site_key <> '_shared'),
    channel_id TEXT NOT NULL,
    variant_id TEXT,
    status TEXT NOT NULL CHECK (status IN ('pending','generating','needs_review','approved','publishing','draft_confirmed','published','unknown','failed','blocked')),
    approval_id TEXT UNIQUE,
    approved_payload_json TEXT,
    approved_payload_sha256 TEXT,
    approved_at INTEGER,
    claimed_by TEXT,
    claimed_at INTEGER,
    idempotency_key TEXT UNIQUE,
    remote_id TEXT NOT NULL DEFAULT '',
    remote_url TEXT NOT NULL DEFAULT '',
    remote_status TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    published_at INTEGER,
    updated_at INTEGER NOT NULL,
    UNIQUE(article_id, site_key, channel_id),
    FOREIGN KEY (channel_id, site_key) REFERENCES publish_channels(id, site_key),
    FOREIGN KEY (variant_id, article_id, site_key) REFERENCES article_variants(id, article_id, site_key),
    CHECK (status NOT IN ('approved','publishing','unknown') OR (approval_id IS NOT NULL AND approved_payload_json IS NOT NULL AND approved_payload_sha256 IS NOT NULL AND approved_at IS NOT NULL)),
    CHECK (status NOT IN ('publishing','unknown') OR (claimed_by IS NOT NULL AND claimed_at IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS publish_targets_one_writer ON publish_targets(site_key) WHERE status = 'publishing';
CREATE TABLE IF NOT EXISTS publish_attempts (
    id INTEGER PRIMARY KEY,
    target_id TEXT NOT NULL REFERENCES publish_targets(id),
    approval_id TEXT NOT NULL,
    action TEXT NOT NULL,
    outcome TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS publish_attempts_target ON publish_attempts(target_id, id);
CREATE TABLE IF NOT EXISTS article_products (
    id INTEGER PRIMARY KEY,
    article_id TEXT NOT NULL REFERENCES articles(id),
    variant_id TEXT,
    site_key TEXT NOT NULL CHECK (site_key <> '_shared'),
    product_id TEXT NOT NULL,
    sku TEXT NOT NULL,
    product_content_hash TEXT NOT NULL,
    snapshot_json TEXT NOT NULL,
    verified_at INTEGER NOT NULL,
    FOREIGN KEY (variant_id, article_id, site_key) REFERENCES article_variants(id, article_id, site_key)
);
CREATE INDEX IF NOT EXISTS article_products_article ON article_products(article_id, variant_id);

-- 目标站准备稿是审批的唯一输入，远端执行仅使用领取后的冻结请求。
CREATE TABLE IF NOT EXISTS publish_preparations (
    target_id TEXT PRIMARY KEY REFERENCES publish_targets(id),
    payload_json TEXT NOT NULL,
    payload_sha256 TEXT NOT NULL,
    ready INTEGER NOT NULL CHECK (ready IN (0,1)),
    variant_id TEXT NOT NULL REFERENCES article_variants(id),
    review_id INTEGER REFERENCES article_reviews(id),
    policy_sha256 TEXT NOT NULL,
    gate_json TEXT NOT NULL,
    products_json TEXT NOT NULL,
    writer TEXT NOT NULL
);
