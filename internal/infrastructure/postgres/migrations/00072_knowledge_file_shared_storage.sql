-- +goose Up
-- PDF 原件改为按文件哈希命名：kb/<知识库ID>/<file_hash>.pdf。同一知识库内确认重复上传的文件共用一份原件，
-- storage_key 不再唯一；删除记录后，只有没有其他记录引用同一路径时才删除原件（由应用在路径锁内复核）。
DROP INDEX uk_knowledge_file_storage_key;
CREATE INDEX ix_knowledge_file_storage_key ON knowledge_file (storage_key) WHERE storage_key IS NOT NULL;

COMMENT ON COLUMN knowledge_file.storage_key IS '原件存储路径 kb/<知识库ID>/<文件哈希>.pdf，由系统按 file_hash 生成，不含用户文件名；同一知识库内重复上传的文件共用同一路径；仅 PDF 有值';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM knowledge_file WHERE storage_key IS NOT NULL GROUP BY storage_key HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'Cannot restore unique knowledge file storage keys while files share an original';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX ix_knowledge_file_storage_key;
CREATE UNIQUE INDEX uk_knowledge_file_storage_key ON knowledge_file (storage_key) WHERE storage_key IS NOT NULL;

COMMENT ON COLUMN knowledge_file.storage_key IS '原件存储路径，如 kb/<知识库ID>/<文件ID>.pdf，由系统生成，不含用户文件名；仅 PDF 有值';
