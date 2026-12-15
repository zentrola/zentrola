-- +goose Up
-- PDF 逐页判断来源：每页记录来源（文字层、需要多模态转写、空白页）、处理状态、判断指标和规范化后的文字。
-- 随文件解析整体写入；删除文件时级联物理删除。解析版本 3 之前的文件没有逐页记录。
CREATE TABLE knowledge_file_page (
    status VARCHAR(16) NOT NULL
        CONSTRAINT knowledge_file_page_status_check CHECK (status IN ('DONE', 'FAILED')),
    knowledge_file_id BIGINT NOT NULL REFERENCES knowledge_file(id) ON DELETE CASCADE,
    page_no INTEGER NOT NULL CONSTRAINT knowledge_file_page_page_no_check CHECK (page_no > 0),
    source VARCHAR(16) NOT NULL
        CONSTRAINT knowledge_file_page_source_check CHECK (source IN ('TEXT_LAYER', 'VISION', 'SKIPPED')),
    text_chars INTEGER NOT NULL CONSTRAINT knowledge_file_page_text_chars_check CHECK (text_chars >= 0),
    garbled_ratio REAL NOT NULL
        CONSTRAINT knowledge_file_page_garbled_ratio_check CHECK (garbled_ratio >= 0 AND garbled_ratio <= 1),
    image_coverage REAL NOT NULL
        CONSTRAINT knowledge_file_page_image_coverage_check CHECK (image_coverage >= 0 AND image_coverage <= 1),
    invisible_text BOOLEAN NOT NULL,
    content TEXT NOT NULL DEFAULT '',
    last_error VARCHAR(500),
    parser_version INTEGER NOT NULL CONSTRAINT knowledge_file_page_parser_version_check CHECK (parser_version > 0),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT ck_knowledge_file_page_failed CHECK ((status = 'FAILED') = (last_error IS NOT NULL)),
    PRIMARY KEY (knowledge_file_id, page_no)
);
COMMENT ON TABLE knowledge_file_page IS 'PDF 逐页解析结果；随文件解析整体写入，删除文件时级联物理删除';
COMMENT ON COLUMN knowledge_file_page.status IS '处理状态：DONE=已取得文字或无需处理；FAILED=没能取得文字';
COMMENT ON COLUMN knowledge_file_page.knowledge_file_id IS '所属文件 ID';
COMMENT ON COLUMN knowledge_file_page.page_no IS '页码，从 1 开始';
COMMENT ON COLUMN knowledge_file_page.source IS '文字来源：TEXT_LAYER=文字层；VISION=扫描页或乱码页，需要多模态模型转写；SKIPPED=空白页';
COMMENT ON COLUMN knowledge_file_page.text_chars IS '原始文字层的非空白字符数';
COMMENT ON COLUMN knowledge_file_page.garbled_ratio IS '原始文字层中替换符、私有区字符和控制字符的占比，0～1';
COMMENT ON COLUMN knowledge_file_page.image_coverage IS '图片面积占页面面积的比例，0～1';
COMMENT ON COLUMN knowledge_file_page.invisible_text IS '文字对象是否大多不可见，通常是扫描件上叠加的 OCR 文字层';
COMMENT ON COLUMN knowledge_file_page.content IS '这一页规范化后的文字；没有取得文字时为空字符串';
COMMENT ON COLUMN knowledge_file_page.last_error IS '没能取得文字的原因，面向管理员展示；仅 FAILED 有值';
COMMENT ON COLUMN knowledge_file_page.parser_version IS '写入这一页时的 PDF 解析规则版本';
COMMENT ON COLUMN knowledge_file_page.created_at IS '创建时间，UTC';
COMMENT ON COLUMN knowledge_file_page.updated_at IS '更新时间，UTC';

ALTER TABLE knowledge_file
    ADD COLUMN failed_page_count INTEGER NOT NULL DEFAULT 0
        CONSTRAINT knowledge_file_failed_page_count_check CHECK (failed_page_count >= 0);
COMMENT ON COLUMN knowledge_file.failed_page_count IS 'PDF 没能取得文字的页数；文件仍可为 READY，缺失的页面检索不到';

-- +goose Down
ALTER TABLE knowledge_file DROP COLUMN failed_page_count;
DROP TABLE knowledge_file_page;
