-- +goose Up
-- 执行迁移前由应用检查 pg_available_extensions 中存在 vector、pg_bigm 与 btree_gin（migrate.go），缺失时给出安装指引。
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pg_bigm;
-- btree_gin 为 PostgreSQL 自带 contrib，用于把 knowledge_base_id 与 pg_bigm 合进同一个 GIN 索引。
CREATE EXTENSION IF NOT EXISTS btree_gin;

-- 知识库 -----------------------------------------------------------------------
-- 删除知识库：同一事务内逻辑删除本表与其分类，物理删除其文章和文件（切块随之级联删除）；
-- 事务提交后删除该库的 HNSW 部分索引和本地目录 kb/<id>/ 下的原件。
CREATE TABLE knowledge_base (
    id BIGINT NOT NULL CONSTRAINT knowledge_base_id_check CHECK (id > 0),
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(32) NOT NULL DEFAULT 'READY'
        CONSTRAINT knowledge_base_status_check CHECK (status IN ('READY', 'REINDEXING', 'DISABLED')),
    name VARCHAR(128) NOT NULL
        CONSTRAINT knowledge_base_name_check CHECK (btrim(name) <> '' AND name = btrim(name)),
    description VARCHAR(2000) NOT NULL DEFAULT ''
        CONSTRAINT knowledge_base_description_check CHECK (description = btrim(description)),
    embedding_model_id BIGINT NOT NULL REFERENCES model(id),
    embedding_dimensions INTEGER NOT NULL
        CONSTRAINT knowledge_base_embedding_dimensions_check CHECK (embedding_dimensions BETWEEN 1 AND 2000),
    embedding_version INTEGER NOT NULL DEFAULT 1
        CONSTRAINT knowledge_base_embedding_version_check CHECK (embedding_version > 0),
    chunk_target_tokens INTEGER NOT NULL DEFAULT 400
        CONSTRAINT knowledge_base_chunk_target_tokens_check CHECK (chunk_target_tokens BETWEEN 50 AND 8000),
    chunk_max_tokens INTEGER NOT NULL DEFAULT 800
        CONSTRAINT knowledge_base_chunk_max_tokens_check CHECK (chunk_max_tokens BETWEEN 50 AND 8000),
    chunk_overlap_tokens INTEGER NOT NULL DEFAULT 50
        CONSTRAINT knowledge_base_chunk_overlap_tokens_check CHECK (chunk_overlap_tokens >= 0),
    chunk_config_version INTEGER NOT NULL DEFAULT 1
        CONSTRAINT knowledge_base_chunk_config_version_check CHECK (chunk_config_version > 0),
    reindex_started_at TIMESTAMPTZ,
    created_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_base_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_base_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_base_chunk_size CHECK (
        chunk_target_tokens <= chunk_max_tokens AND chunk_overlap_tokens < chunk_target_tokens
    ),
    CONSTRAINT ck_knowledge_base_reindex CHECK (
        (status = 'REINDEXING' AND reindex_started_at IS NOT NULL)
        OR
        (status <> 'REINDEXING' AND reindex_started_at IS NULL)
    ),
    PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_knowledge_base_name ON knowledge_base (name) WHERE is_deleted = false;
CREATE INDEX ix_knowledge_base_embedding_model ON knowledge_base (embedding_model_id) WHERE is_deleted = false;

COMMENT ON TABLE knowledge_base IS '知识库：检索范围与向量配置的边界；绑定唯一向量模型与维度，切换模型或切块参数时删除全部切块并重新处理全部文章和文件';
COMMENT ON COLUMN knowledge_base.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN knowledge_base.is_deleted IS '逻辑删除标识；删除时同事务物理删除其文章与切块；删除后不可恢复';
COMMENT ON COLUMN knowledge_base.status IS 'READY=可用；REINDEXING=重新处理中，旧切块已全部删除，照常混合检索但只能搜到已处理的内容；DISABLED=停用，不可检索';
COMMENT ON COLUMN knowledge_base.name IS '知识库名称，未删除记录内唯一';
COMMENT ON COLUMN knowledge_base.description IS '知识库说明';
COMMENT ON COLUMN knowledge_base.embedding_model_id IS '当前向量模型（model_type=EMBEDDING 的逻辑模型 ID）';
COMMENT ON COLUMN knowledge_base.embedding_dimensions IS '当前向量维度，不超过 2000（pgvector HNSW 上限）；每次调用显式传入并校验返回维度';
COMMENT ON COLUMN knowledge_base.embedding_version IS '向量代次；切换模型、维度或切块参数时递增；worker 写入前据此丢弃按旧配置算出的结果；HNSW 部分索引按代次命名';
-- 说明：切换模型或切块参数时，同一事务内删除该库全部 knowledge_chunk，并把文章和文件全部置为 PENDING；
-- 库里任何时刻只有一代切块。PDF 不重新解析（直接用已入库的文字）。
COMMENT ON COLUMN knowledge_base.chunk_target_tokens IS '切块目标长度（token），知识库级配置项';
COMMENT ON COLUMN knowledge_base.chunk_max_tokens IS '切块最大长度（token），不得超过向量模型 max_input_tokens，由应用校验';
COMMENT ON COLUMN knowledge_base.chunk_overlap_tokens IS '同章节内切开时的重叠长度（token），须小于目标长度';
COMMENT ON COLUMN knowledge_base.chunk_config_version IS '切块参数版本；修改切块参数时递增，用于判断文章是否需重新切块';
COMMENT ON COLUMN knowledge_base.reindex_started_at IS '重新处理开始时间，UTC；仅 REINDEXING 时有值；全部文章和文件处理完毕后清空并恢复 READY';
COMMENT ON COLUMN knowledge_base.created_by IS '创建者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_base.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_base.created_at IS '创建时间，UTC';
COMMENT ON COLUMN knowledge_base.updated_at IS '更新时间，UTC';
COMMENT ON CONSTRAINT ck_knowledge_base_chunk_size ON knowledge_base IS '切块参数关系：目标长度不超过最大长度，重叠长度小于目标长度';
COMMENT ON CONSTRAINT ck_knowledge_base_reindex ON knowledge_base IS '仅重新处理中记录开始时间';

-- 分类 -------------------------------------------------------------------------
-- 只负责组织与展示，可作为检索过滤条件；不带任何向量配置，移动、重命名、排序都无需重新向量化。
-- 文章和文件共用同一棵分类树。删除前由应用校验：存在未删除的子分类、文章或文件时禁止删除。
CREATE TABLE knowledge_category (
    id BIGINT NOT NULL CONSTRAINT knowledge_category_id_check CHECK (id > 0),
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    knowledge_base_id BIGINT NOT NULL REFERENCES knowledge_base(id),
    parent_id BIGINT REFERENCES knowledge_category(id),
    path VARCHAR(255) NOT NULL
        CONSTRAINT knowledge_category_path_check CHECK (path ~ '^(/[1-9][0-9]*)+/$'),
    depth SMALLINT NOT NULL
        CONSTRAINT knowledge_category_depth_check CHECK (depth BETWEEN 1 AND 3),
    name VARCHAR(128) NOT NULL
        CONSTRAINT knowledge_category_name_check CHECK (btrim(name) <> '' AND name = btrim(name)),
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_category_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_category_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_category_parent CHECK (
        (depth = 1 AND parent_id IS NULL)
        OR
        (depth > 1 AND parent_id IS NOT NULL AND parent_id <> id)
    ),
    PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_knowledge_category_name
    ON knowledge_category (knowledge_base_id, COALESCE(parent_id, 0), name) WHERE is_deleted = false;
CREATE INDEX ix_knowledge_category_parent
    ON knowledge_category (knowledge_base_id, parent_id, sort_order) WHERE is_deleted = false;
CREATE INDEX ix_knowledge_category_path
    ON knowledge_category (knowledge_base_id, path text_pattern_ops) WHERE is_deleted = false;

COMMENT ON TABLE knowledge_category IS '知识库分类：组织文章和文件的目录树（两者共用），最多 3 级；不影响向量配置';
COMMENT ON COLUMN knowledge_category.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN knowledge_category.is_deleted IS '逻辑删除标识；存在子分类、文章或文件时禁止删除；删除后不可恢复';
COMMENT ON COLUMN knowledge_category.knowledge_base_id IS '所属知识库 ID；父子分类必须属于同一知识库，由应用校验';
COMMENT ON COLUMN knowledge_category.parent_id IS '父分类 ID；一级分类为空';
COMMENT ON COLUMN knowledge_category.path IS '物化路径，含自身，如 /101/205/；按子树过滤时用前缀匹配';
COMMENT ON COLUMN knowledge_category.depth IS '层级，1～3；移动分类时须保证自身及子树不超过 3 级';
COMMENT ON COLUMN knowledge_category.name IS '分类名称，同一父级下未删除记录内唯一';
COMMENT ON COLUMN knowledge_category.sort_order IS '同级排序，数值越小越靠前';
COMMENT ON COLUMN knowledge_category.created_by IS '创建者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_category.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_category.created_at IS '创建时间，UTC';
COMMENT ON COLUMN knowledge_category.updated_at IS '更新时间，UTC';
COMMENT ON CONSTRAINT ck_knowledge_category_parent ON knowledge_category IS '一级分类无父级；其余层级必须有父级且不能指向自身';

-- 文章（后台编写，兼作处理队列） -----------------------------------------------
-- 文章只能在后台编写和编辑，正文固定为 Markdown；上传的文件进 knowledge_file，不再转成文章。
-- worker 领取（文件表同理）：
--   SELECT id FROM knowledge_article
--   WHERE (status = 'PENDING' AND next_attempt_at <= now())
--      OR (status = 'PROCESSING' AND locked_until < now())
--   ORDER BY next_attempt_at LIMIT n FOR UPDATE SKIP LOCKED;
-- 编辑正文：content_hash 变化时置为 PENDING 重新处理；仅改标题、分类或排序不重新处理。
-- 重新处理：同一事务内删除该库全部切块，把全部文章和文件置为 PENDING、计数归零，知识库置为 REINDEXING。
-- 删除文章为物理删除，切块随之级联删除。
CREATE TABLE knowledge_article (
    id BIGINT NOT NULL CONSTRAINT knowledge_article_id_check CHECK (id > 0),
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING'
        CONSTRAINT knowledge_article_status_check CHECK (status IN ('PENDING', 'PROCESSING', 'READY', 'FAILED')),
    knowledge_base_id BIGINT NOT NULL REFERENCES knowledge_base(id),
    category_id BIGINT REFERENCES knowledge_category(id),
    title VARCHAR(512) NOT NULL
        CONSTRAINT knowledge_article_title_check CHECK (btrim(title) <> '' AND title = btrim(title)),
    content TEXT NOT NULL
        CONSTRAINT knowledge_article_content_check CHECK (btrim(content) <> ''),
    content_hash CHAR(64) NOT NULL
        CONSTRAINT knowledge_article_content_hash_check CHECK (content_hash ~ '^[0-9a-f]{64}$'),
    byte_size INTEGER NOT NULL
        CONSTRAINT knowledge_article_byte_size_check CHECK (byte_size > 0),
    sort_order INTEGER NOT NULL DEFAULT 0,
    chunk_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_article_chunk_count_check CHECK (chunk_count >= 0),
    token_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_article_token_count_check CHECK (token_count >= 0),
    chunker_version INTEGER
        CONSTRAINT knowledge_article_chunker_version_check CHECK (chunker_version > 0),
    chunk_config_version INTEGER
        CONSTRAINT knowledge_article_chunk_config_version_check CHECK (chunk_config_version > 0),
    embedding_version INTEGER
        CONSTRAINT knowledge_article_embedding_version_check CHECK (embedding_version > 0),
    attempt_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_article_attempt_count_check CHECK (attempt_count >= 0),
    next_attempt_at TIMESTAMPTZ NOT NULL,
    locked_by VARCHAR(128),
    locked_until TIMESTAMPTZ,
    last_error VARCHAR(2000),
    processed_at TIMESTAMPTZ,
    created_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_article_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_article_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_article_lock CHECK (
        (status = 'PROCESSING' AND locked_by IS NOT NULL AND locked_until IS NOT NULL)
        OR
        (status <> 'PROCESSING' AND locked_by IS NULL AND locked_until IS NULL)
    ),
    PRIMARY KEY (id)
);
CREATE INDEX ix_knowledge_article_category
    ON knowledge_article (knowledge_base_id, category_id, sort_order);
CREATE INDEX ix_knowledge_article_base_status ON knowledge_article (knowledge_base_id, status);
CREATE INDEX ix_knowledge_article_pending ON knowledge_article (next_attempt_at)
    WHERE status = 'PENDING';
CREATE INDEX ix_knowledge_article_expired_lock ON knowledge_article (locked_until)
    WHERE status = 'PROCESSING';

COMMENT ON TABLE knowledge_article IS '知识库文章：后台编写的 Markdown 内容，可编辑，兼作切块向量化处理队列；物理删除';
COMMENT ON COLUMN knowledge_article.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN knowledge_article.knowledge_base_id IS '所属知识库 ID';
COMMENT ON COLUMN knowledge_article.category_id IS '所属分类 ID；为空表示未分类；分类须属于同一知识库，由应用校验';
COMMENT ON COLUMN knowledge_article.status IS 'PENDING=待处理；PROCESSING=处理中；READY=可检索；FAILED=超过重试次数';
COMMENT ON COLUMN knowledge_article.title IS '文章标题';
COMMENT ON COLUMN knowledge_article.content IS 'Markdown 正文全文；修改切块参数后据此重新切块；列表查询不得读取该列';
COMMENT ON COLUMN knowledge_article.content_hash IS '正文 SHA-256（小写 hex）；变化时触发重新处理';
COMMENT ON COLUMN knowledge_article.byte_size IS '正文字节数（UTF-8）';
COMMENT ON COLUMN knowledge_article.sort_order IS '同一分类内排序，数值越小越靠前';
COMMENT ON COLUMN knowledge_article.chunk_count IS '当前切块数';
COMMENT ON COLUMN knowledge_article.token_count IS '当前切块 token 总数';
COMMENT ON COLUMN knowledge_article.chunker_version IS '生成当前切块的规则版本（代码常量）；规则升级后据此判断需重新切块的文章';
COMMENT ON COLUMN knowledge_article.chunk_config_version IS '生成当前切块时的知识库切块参数版本';
COMMENT ON COLUMN knowledge_article.embedding_version IS '当前切块完成向量化时的知识库代次；重新处理入队时保留旧值，处理完成后更新';
COMMENT ON COLUMN knowledge_article.attempt_count IS '当前一轮处理已尝试次数；重新入队时归零';
COMMENT ON COLUMN knowledge_article.next_attempt_at IS '最早可处理时间，UTC；失败后按退避策略推后，始终重试同一服务商';
COMMENT ON COLUMN knowledge_article.locked_by IS '处理中 worker 标识；仅 PROCESSING 时有值';
COMMENT ON COLUMN knowledge_article.locked_until IS '锁过期时间，UTC；过期视为 worker 失联，可被重新领取';
COMMENT ON COLUMN knowledge_article.last_error IS '最近一次处理失败原因；成功后清空';
COMMENT ON COLUMN knowledge_article.processed_at IS '最近一次切块并向量化完成时间，UTC';
COMMENT ON COLUMN knowledge_article.created_by IS '创建者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_article.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_article.created_at IS '创建时间，UTC';
COMMENT ON COLUMN knowledge_article.updated_at IS '更新时间，UTC';
COMMENT ON CONSTRAINT ck_knowledge_article_lock ON knowledge_article IS '仅处理中的文章持有 worker 锁';

-- 文件（上传，只读，兼作处理队列） ---------------------------------------------
-- 上传后内容只读：可以改标题、移动分类、下载、重试、删除；要改内容只能删除后重新上传。
-- md/txt：上传时同步解码，正文写入 content，不保存原件（storage_* 为空），下载时按 content 返回。
-- pdf：上传时同步把原件写入本地存储，content 为空；worker 先解析出文字写入 content，再切块、向量化。
--      解析出的文字按页用换页符 \f 分隔，切块时据此计算页码。重新处理只重新切块，不重新解析。
-- 写入顺序：先写原件，再写数据库；数据库写入失败时删除原件。删除记录时先提交事务，再删除原件。
-- 删除文件为物理删除，切块随之级联删除。
CREATE TABLE knowledge_file (
    id BIGINT NOT NULL CONSTRAINT knowledge_file_id_check CHECK (id > 0),
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING'
        CONSTRAINT knowledge_file_status_check CHECK (status IN ('PENDING', 'PROCESSING', 'READY', 'FAILED')),
    knowledge_base_id BIGINT NOT NULL REFERENCES knowledge_base(id),
    category_id BIGINT REFERENCES knowledge_category(id),
    title VARCHAR(512) NOT NULL
        CONSTRAINT knowledge_file_title_check CHECK (btrim(title) <> '' AND title = btrim(title)),
    file_name VARCHAR(255) NOT NULL
        CONSTRAINT knowledge_file_file_name_check CHECK (btrim(file_name) <> ''),
    file_type VARCHAR(16) NOT NULL
        CONSTRAINT knowledge_file_file_type_check CHECK (file_type IN ('MARKDOWN', 'TEXT', 'PDF')),
    file_size BIGINT NOT NULL
        CONSTRAINT knowledge_file_file_size_check CHECK (file_size > 0),
    file_hash CHAR(64) NOT NULL
        CONSTRAINT knowledge_file_file_hash_check CHECK (file_hash ~ '^[0-9a-f]{64}$'),
    storage_driver VARCHAR(16)
        CONSTRAINT knowledge_file_storage_driver_check CHECK (storage_driver IN ('LOCAL')),
    storage_key VARCHAR(512)
        CONSTRAINT knowledge_file_storage_key_check CHECK (storage_key ~ '^[a-z0-9][a-z0-9/._-]*$' AND storage_key !~ '\.\.'),
    page_count INTEGER
        CONSTRAINT knowledge_file_page_count_check CHECK (page_count > 0),
    content TEXT,
    content_hash CHAR(64)
        CONSTRAINT knowledge_file_content_hash_check CHECK (content_hash ~ '^[0-9a-f]{64}$'),
    content_size INTEGER
        CONSTRAINT knowledge_file_content_size_check CHECK (content_size > 0),
    parser_version INTEGER
        CONSTRAINT knowledge_file_parser_version_check CHECK (parser_version > 0),
    parsed_at TIMESTAMPTZ,
    sort_order INTEGER NOT NULL DEFAULT 0,
    chunk_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_file_chunk_count_check CHECK (chunk_count >= 0),
    token_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_file_token_count_check CHECK (token_count >= 0),
    chunker_version INTEGER
        CONSTRAINT knowledge_file_chunker_version_check CHECK (chunker_version > 0),
    chunk_config_version INTEGER
        CONSTRAINT knowledge_file_chunk_config_version_check CHECK (chunk_config_version > 0),
    embedding_version INTEGER
        CONSTRAINT knowledge_file_embedding_version_check CHECK (embedding_version > 0),
    attempt_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_file_attempt_count_check CHECK (attempt_count >= 0),
    next_attempt_at TIMESTAMPTZ NOT NULL,
    locked_by VARCHAR(128),
    locked_until TIMESTAMPTZ,
    last_error VARCHAR(2000),
    processed_at TIMESTAMPTZ,
    created_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_file_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL CONSTRAINT knowledge_file_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_file_storage CHECK (
        (file_type = 'PDF' AND storage_driver IS NOT NULL AND storage_key IS NOT NULL)
        OR
        (file_type <> 'PDF' AND storage_driver IS NULL AND storage_key IS NULL AND page_count IS NULL)
    ),
    CONSTRAINT ck_knowledge_file_content CHECK (
        (content IS NULL AND content_hash IS NULL AND content_size IS NULL
            AND parser_version IS NULL AND parsed_at IS NULL)
        OR
        (content IS NOT NULL AND btrim(content) <> '' AND content_hash IS NOT NULL AND content_size IS NOT NULL
            AND parser_version IS NOT NULL AND parsed_at IS NOT NULL)
    ),
    CONSTRAINT ck_knowledge_file_text_content CHECK (file_type = 'PDF' OR content IS NOT NULL),
    CONSTRAINT ck_knowledge_file_ready CHECK (status <> 'READY' OR content IS NOT NULL),
    CONSTRAINT ck_knowledge_file_lock CHECK (
        (status = 'PROCESSING' AND locked_by IS NOT NULL AND locked_until IS NOT NULL)
        OR
        (status <> 'PROCESSING' AND locked_by IS NULL AND locked_until IS NULL)
    ),
    PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_knowledge_file_storage_key ON knowledge_file (storage_key) WHERE storage_key IS NOT NULL;
CREATE INDEX ix_knowledge_file_category
    ON knowledge_file (knowledge_base_id, category_id, sort_order);
CREATE INDEX ix_knowledge_file_base_status ON knowledge_file (knowledge_base_id, status);
CREATE INDEX ix_knowledge_file_file_hash ON knowledge_file (knowledge_base_id, file_hash);
CREATE INDEX ix_knowledge_file_pending ON knowledge_file (next_attempt_at)
    WHERE status = 'PENDING';
CREATE INDEX ix_knowledge_file_expired_lock ON knowledge_file (locked_until)
    WHERE status = 'PROCESSING';

COMMENT ON TABLE knowledge_file IS '知识库文件：上传的 md/txt/pdf，内容只读；兼作解析、切块、向量化处理队列；物理删除';
COMMENT ON COLUMN knowledge_file.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN knowledge_file.knowledge_base_id IS '所属知识库 ID';
COMMENT ON COLUMN knowledge_file.category_id IS '所属分类 ID（与文章共用分类树）；为空表示未分类；分类须属于同一知识库，由应用校验';
COMMENT ON COLUMN knowledge_file.status IS 'PENDING=待处理（含待解析）；PROCESSING=处理中；READY=可检索；FAILED=解析失败或超过重试次数';
COMMENT ON COLUMN knowledge_file.title IS '显示标题，可修改；md 取 front matter 或首个一级标题，否则取文件名（去扩展名）';
COMMENT ON COLUMN knowledge_file.file_name IS '上传时的原始文件名，仅用于展示和下载时的文件名，不参与存储路径';
COMMENT ON COLUMN knowledge_file.file_type IS '文件类型：MARKDOWN=.md/.markdown；TEXT=.txt；PDF=.pdf（校验 %PDF- 文件头）';
COMMENT ON COLUMN knowledge_file.file_size IS '上传文件的原始字节数';
COMMENT ON COLUMN knowledge_file.file_hash IS '上传文件原始字节的 SHA-256（小写 hex）；同一知识库内重复时提示，不做唯一约束';
COMMENT ON COLUMN knowledge_file.storage_driver IS '原件存储方式：LOCAL=本地目录；仅 PDF 有值；读取原件时按此选择实现，便于以后切换存储';
COMMENT ON COLUMN knowledge_file.storage_key IS '原件存储路径，如 kb/<知识库ID>/<文件ID>.pdf，由系统生成，不含用户文件名；仅 PDF 有值';
COMMENT ON COLUMN knowledge_file.page_count IS 'PDF 页数，解析后写入；非 PDF 为空';
COMMENT ON COLUMN knowledge_file.content IS '用于切块的正文：md/txt 为解码后的原文，pdf 为解析出的文字（页间以 \f 分隔）；PDF 未解析时为空；列表查询不得读取该列';
COMMENT ON COLUMN knowledge_file.content_hash IS '正文 SHA-256（小写 hex）；PDF 未解析时为空';
COMMENT ON COLUMN knowledge_file.content_size IS '正文字节数（UTF-8）；PDF 未解析时为空';
COMMENT ON COLUMN knowledge_file.parser_version IS '生成正文的解析规则版本（代码常量）；md/txt 为解码规则版本';
COMMENT ON COLUMN knowledge_file.parsed_at IS '正文生成时间，UTC；md/txt 为上传时间，pdf 为解析完成时间';
COMMENT ON COLUMN knowledge_file.sort_order IS '同一分类内排序，数值越小越靠前';
COMMENT ON COLUMN knowledge_file.chunk_count IS '当前切块数';
COMMENT ON COLUMN knowledge_file.token_count IS '当前切块 token 总数';
COMMENT ON COLUMN knowledge_file.chunker_version IS '生成当前切块的规则版本（代码常量）';
COMMENT ON COLUMN knowledge_file.chunk_config_version IS '生成当前切块时的知识库切块参数版本';
COMMENT ON COLUMN knowledge_file.embedding_version IS '当前切块完成向量化时的知识库代次；重新处理入队时保留旧值，处理完成后更新';
COMMENT ON COLUMN knowledge_file.attempt_count IS '当前一轮处理已尝试次数；重新入队时归零；不可重试的解析错误直接置为 FAILED';
COMMENT ON COLUMN knowledge_file.next_attempt_at IS '最早可处理时间，UTC；失败后按退避策略推后，始终重试同一服务商';
COMMENT ON COLUMN knowledge_file.locked_by IS '处理中 worker 标识；仅 PROCESSING 时有值';
COMMENT ON COLUMN knowledge_file.locked_until IS '锁过期时间，UTC；过期视为 worker 失联，可被重新领取';
COMMENT ON COLUMN knowledge_file.last_error IS '最近一次处理失败原因，如“未识别到文字，暂不支持扫描件”；成功后清空';
COMMENT ON COLUMN knowledge_file.processed_at IS '最近一次切块并向量化完成时间，UTC';
COMMENT ON COLUMN knowledge_file.created_by IS '上传者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_file.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN knowledge_file.created_at IS '上传时间，UTC';
COMMENT ON COLUMN knowledge_file.updated_at IS '更新时间，UTC';
COMMENT ON CONSTRAINT ck_knowledge_file_storage ON knowledge_file IS '仅 PDF 保存原件并记录页数；md/txt 不保存原件';
COMMENT ON CONSTRAINT ck_knowledge_file_content ON knowledge_file IS '正文及其哈希、大小、解析版本、生成时间须同时为空或同时有值';
COMMENT ON CONSTRAINT ck_knowledge_file_text_content ON knowledge_file IS 'md/txt 上传时即写入正文；只有 PDF 允许暂无正文（待解析）';
COMMENT ON CONSTRAINT ck_knowledge_file_ready ON knowledge_file IS '可检索的文件必须已有正文';
COMMENT ON CONSTRAINT ck_knowledge_file_lock ON knowledge_file IS '仅处理中的文件持有 worker 锁';

-- 切块（含向量，文章与文件共用） -----------------------------------------------
-- 每个切块恰好属于一篇文章或一个文件（ck_knowledge_chunk_source）。
-- embedding 列不固定维度，以容纳不同知识库的不同模型；HNSW 索引由应用在创建知识库或
-- 进入新代次时按库动态创建表达式部分索引，旧代次索引在确认重新处理的事务提交后删除，例如：
--   CREATE INDEX CONCURRENTLY ix_knowledge_chunk_hnsw_<kb_id>_<version>
--       ON knowledge_chunk USING hnsw ((embedding::vector(1024)) vector_cosine_ops)
--       WHERE knowledge_base_id = <kb_id> AND embedding_version = <version>;
-- 检索时 WHERE 条件与 ORDER BY 表达式需与索引完全一致才能命中。
-- 重新处理时先删除该库全部切块再逐项重新生成，不保留旧代次数据；检索条件里的 embedding_version 只为命中部分索引。
-- 编辑单篇文章时，只替换这一篇的切块。
-- 分类名不写入向量化文本，移动或重命名分类只需更新 category_id，无需重新向量化。
CREATE TABLE knowledge_chunk (
    id BIGINT NOT NULL CONSTRAINT knowledge_chunk_id_check CHECK (id > 0),
    knowledge_base_id BIGINT NOT NULL REFERENCES knowledge_base(id),
    knowledge_article_id BIGINT REFERENCES knowledge_article(id) ON DELETE CASCADE,
    knowledge_file_id BIGINT REFERENCES knowledge_file(id) ON DELETE CASCADE,
    category_id BIGINT REFERENCES knowledge_category(id),
    seq INTEGER NOT NULL CONSTRAINT knowledge_chunk_seq_check CHECK (seq >= 0),
    heading_path TEXT NOT NULL DEFAULT '',
    page_start INTEGER,
    page_end INTEGER,
    content TEXT NOT NULL CONSTRAINT knowledge_chunk_content_check CHECK (btrim(content) <> ''),
    content_lower TEXT NOT NULL,
    content_hash CHAR(64) NOT NULL
        CONSTRAINT knowledge_chunk_content_hash_check CHECK (content_hash ~ '^[0-9a-f]{64}$'),
    token_count INTEGER NOT NULL CONSTRAINT knowledge_chunk_token_count_check CHECK (token_count > 0),
    embedding vector,
    embedding_version INTEGER
        CONSTRAINT knowledge_chunk_embedding_version_check CHECK (embedding_version > 0),
    embedding_model_id BIGINT REFERENCES model(id),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_chunk_source CHECK (num_nonnulls(knowledge_article_id, knowledge_file_id) = 1),
    CONSTRAINT ck_knowledge_chunk_page CHECK (
        (page_start IS NULL AND page_end IS NULL)
        OR
        (knowledge_file_id IS NOT NULL AND page_start >= 1 AND page_end >= page_start)
    ),
    CONSTRAINT ck_knowledge_chunk_embedding CHECK (
        (embedding IS NULL AND embedding_version IS NULL AND embedding_model_id IS NULL)
        OR
        (embedding IS NOT NULL AND embedding_version IS NOT NULL AND embedding_model_id IS NOT NULL)
    ),
    PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_knowledge_chunk_article_seq ON knowledge_chunk (knowledge_article_id, seq)
    WHERE knowledge_article_id IS NOT NULL;
CREATE UNIQUE INDEX uk_knowledge_chunk_file_seq ON knowledge_chunk (knowledge_file_id, seq)
    WHERE knowledge_file_id IS NOT NULL;
CREATE INDEX ix_knowledge_chunk_base_category ON knowledge_chunk (knowledge_base_id, category_id);
CREATE INDEX ix_knowledge_chunk_base_hash ON knowledge_chunk (knowledge_base_id, content_hash);
-- 组合 GIN 索引：pg_bigm 没有 LIKE 选择率估算，单列索引常被按知识库过滤的 B 树索引抢走；
-- 合并后低频关键词稳定走本索引，高频关键词由优化器选择顺序扫描。
CREATE INDEX ix_knowledge_chunk_content_bigm
    ON knowledge_chunk USING gin (knowledge_base_id, content_lower gin_bigm_ops);

COMMENT ON TABLE knowledge_chunk IS '文章或文件的切块及其向量；随来源重新切块整体替换；知识库重新处理时全部删除；物理删除';
COMMENT ON COLUMN knowledge_chunk.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN knowledge_chunk.knowledge_base_id IS '所属知识库 ID（冗余，用于检索过滤与按库建部分索引）';
COMMENT ON COLUMN knowledge_chunk.knowledge_article_id IS '来源文章 ID；与 knowledge_file_id 恰好一个有值';
COMMENT ON COLUMN knowledge_chunk.knowledge_file_id IS '来源文件 ID；与 knowledge_article_id 恰好一个有值';
COMMENT ON COLUMN knowledge_chunk.category_id IS '所属分类 ID（冗余自文章或文件，用于按分类过滤检索）；来源移动分类时同步更新';
COMMENT ON COLUMN knowledge_chunk.seq IS '来源内顺序，从 0 开始；用于取相邻块';
COMMENT ON COLUMN knowledge_chunk.heading_path IS '来源内标题路径，如“考勤制度 > 请假流程”；随正文一起向量化，不含分类名；PDF 与纯文本为空';
COMMENT ON COLUMN knowledge_chunk.page_start IS 'PDF 切块的起始页码（从 1 开始）；非 PDF 为空';
COMMENT ON COLUMN knowledge_chunk.page_end IS 'PDF 切块的结束页码；切块跨页时大于 page_start；非 PDF 为空';
COMMENT ON COLUMN knowledge_chunk.content IS '切块正文（不含标题路径），原样返回给调用方';
COMMENT ON COLUMN knowledge_chunk.content_lower IS '正文小写形式，由应用写入；关键词检索在此列上用 pg_bigm 匹配，使英文不区分大小写';
COMMENT ON COLUMN knowledge_chunk.content_hash IS '标题路径+正文的 SHA-256（小写 hex）；同库同代次相同哈希可复用已有向量（文章与文件之间也可复用）';
COMMENT ON COLUMN knowledge_chunk.token_count IS '切块 token 数';
COMMENT ON COLUMN knowledge_chunk.embedding IS '向量值；维度由所属知识库当前代次决定，写入前校验；未向量化时为空';
COMMENT ON COLUMN knowledge_chunk.embedding_version IS '向量代次，对应 knowledge_base.embedding_version；用于命中按代次建立的 HNSW 部分索引；未向量化时为空';
COMMENT ON COLUMN knowledge_chunk.embedding_model_id IS '生成该向量的逻辑模型 ID，用于排查与审计；未向量化时为空';
COMMENT ON COLUMN knowledge_chunk.created_at IS '创建时间，UTC';
COMMENT ON COLUMN knowledge_chunk.updated_at IS '更新时间，UTC';
COMMENT ON CONSTRAINT ck_knowledge_chunk_source ON knowledge_chunk IS '切块恰好属于一篇文章或一个文件';
COMMENT ON CONSTRAINT ck_knowledge_chunk_page ON knowledge_chunk IS '仅文件切块可记录页码，起止页须同时为空或同时有值且起始页不大于结束页';
COMMENT ON CONSTRAINT ck_knowledge_chunk_embedding ON knowledge_chunk IS '向量、代次与模型须同时为空或同时有值';

-- +goose Down
-- 已有知识库数据时拒绝回滚，避免误删知识库内容。
-- 回滚只删表，不清理 KNOWLEDGE_FILE_DIR 中的 PDF 原件，需要时由运维手工删除；
-- 按知识库动态创建的 HNSW 索引随 knowledge_chunk 一起删除。
-- +goose StatementBegin
DO $$ BEGIN
IF EXISTS (SELECT 1 FROM knowledge_base) THEN
    RAISE EXCEPTION 'Cannot remove knowledge base tables while knowledge bases exist';
END IF;
END $$;
-- +goose StatementEnd
DROP TABLE knowledge_chunk;
DROP TABLE knowledge_file;
DROP TABLE knowledge_article;
DROP TABLE knowledge_category;
DROP TABLE knowledge_base;
-- 扩展保留，避免影响其他可能依赖它的对象
