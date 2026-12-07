# 部署与运维

[English](operations.md) | [简体中文](operations.zh-CN.md)

部署前完整检查 [`.env.example`](../.env.example)。Backend、Admin Web、数据库、Redis 和反向代理应按照各自的信任边界部署在合适的网络中。

## 进程管理

Backend 支持：

```text
zentrola start                         后台启动
zentrola restart                       重启受管进程
zentrola stop                          停止受管进程
zentrola status                        查看状态
zentrola serve                         前台运行
zentrola migrate                       执行数据库迁移
zentrola healthcheck                   检查 /health/live
zentrola password --username <name>    重置管理员密码
```

Windows 使用 `.\zentrola.exe`。后台运行状态和启动诊断保存在可执行文件旁的 `run/` 目录。

Admin Web 在前台运行。无人值守时，应交给操作系统服务管理器或容器进程管理器托管。

## 健康检查

```shell
curl -fsS http://127.0.0.1:9527/health/live
curl -i http://127.0.0.1:9527/health/ready
```

- `/health/live` 表示 Backend 能够响应 HTTP 请求。
- `/health/ready` 检查 PostgreSQL、Master Key 和管理员初始化状态。
- Readiness 通过不代表 Provider Credential 或上游模型可用。
- Redis 有意不纳入 readiness；缓存和路由冷却状态不可用时 Gateway 会 fail-open。会话固定路由使用同一个 Redis；Redis 不可用时，带 `previous_response_id` 的会话续传会返回 503，以免发送到错误账号。切换账号的请求若无法更新已有绑定，也会返回 503。订阅凭据刷新由 Gateway 与管理接口共用的 Redis 锁串行化；Redis 不可用时，OpenAI Codex 订阅的连接测试和重置卡兑换返回 503，避免与网关并发轮换 refresh token；网关刷新持锁超过 10 秒时返回 409。

## Nginx 多实例反向代理示例

参见 [`nginx-multi-instance.conf`](nginx-multi-instance.conf)。示例将两个 Backend 和两个 Admin Web 实例放在同一公网域名后面，按 `/v1/`、`/anthropic/` 和 `/api/` 路径分流。替换示例域名、证书路径和内网实例地址后，运行 `nginx -t` 检查配置，再重新加载 Nginx。

示例的 `client_max_body_size 64m` 与 `GATEWAY_MAX_BODY_BYTES` 的默认值 `67108864`（64 MiB）一致。若使用其他上限，两个配置应一起调整，并确认没有 Backend 仍显式设置旧值 `33554432`。模型接口关闭了 Nginx 响应缓冲，并把读取超时设为 16 分钟，以适配默认最长 15 分钟的 Gateway 请求和 SSE 流。

各 Backend 实例须连接同一 PostgreSQL、Redis，并使用相同的 `MASTER_KEY` 和 `ADMIN_JWT_SECRET`；Admin Web 的 `WEB_API_BASE_URL` 和 `WEB_GATEWAY_BASE_URL` 都应指向示例中的公网 HTTPS 域名。无需会话粘滞，单条 SSE 连接会保持在接收它的实例上。Nginx 开源版的上述配置只提供被动故障摘除；部署系统仍应在内网访问每个实例的 `/health/ready`，决定是否接入流量。滚动更新时先停止向旧实例分配新请求，再等待已有流式请求结束。

## 数据库迁移与升级

`MIGRATIONS_AUTO_APPLY=true` 会在 Backend 启动时执行前向迁移。生产环境如果需要受控变更，可以关闭自动迁移，并在启动新版本前执行 `zentrola migrate`。

从使用 `data/secrets/master.key` 的旧版本升级时，必须在首次启动新版前，将该文件的原内容完整写入所选通用配置文件的 `MASTER_KEY`。不要生成新值；确认新版可以读取已有 Provider Credential 后，再按秘密管理流程归档旧文件。

每次升级前：

1. 阅读 Release Notes。
2. 将 PostgreSQL 和当前 Master Key 作为同一恢复集备份。
3. 停止旧 Backend 实例或完成流量排空。
4. 执行前向迁移。
5. 如果版本修改了共享 API，应同时替换 Backend 和 Admin Web。
6. 验证 live、ready、管理员登录、服务商状态和一次已授权 Gateway 调用。

除非 Release Notes 明确要求并提供步骤，不要对生产数据执行破坏性迁移或 Down Migration。

### 必需的 PostgreSQL 扩展

知识库依赖 `vector`（pgvector 0.8 及以上）、`pg_bigm` 和 `btree_gin` 三个扩展。Backend 执行迁移前会检查 `pg_available_extensions`，缺少任何一个都会报错退出，并列出缺少的扩展。

- Compose 部署：使用 `longjianghu/postgres:17.11-alpine3.24`。它基于官方 `postgres:17.11-alpine3.24`，额外提供 pgvector 和 pg_bigm，原先使用 `postgres:17.11-alpine` 的数据卷可以直接沿用。先用 `pg_dump` 备份，再执行 `docker compose pull` 和 `docker compose up -d`。
- 外部数据库：在数据库服务器上安装 pgvector 和 pg_bigm。如果 Zentrola 使用的数据库账号没有创建扩展的权限，请在升级前由 DBA 在 Zentrola 数据库中执行 `CREATE EXTENSION vector; CREATE EXTENSION pg_bigm; CREATE EXTENSION btree_gin;`。`btree_gin` 随 PostgreSQL 自带。

### 升级到包含知识库的版本

知识库版本包含数据库迁移 `00066` 至 `00075`，并要求数据库提供上一节列出的扩展。除上面的通用步骤外，还需要：

1. **准备数据库扩展**：按上一节更换 Compose 数据库镜像，或在外部数据库安装 pgvector 与 pg_bigm。缺少扩展时新版本 Backend 会在迁移前报错退出，不会修改数据库。
2. **预留迁移时间**：`00069` 用 `CREATE INDEX CONCURRENTLY` 为 `usage_record` 新建按知识库查询的索引，不锁表，但用量记录很多时耗时较长。迁移中断后可以重新执行。
3. **同时替换 Backend 和 Admin Web**：模型管理接口删除了 `outputModalities` 字段（不兼容变更），旧客户端或脚本继续传入该字段时返回 `400`；模型新增了 `modelType`、`embeddingDimensions`、`supportsCustomDimensions` 和 `maxInputTokens`。已有模型自动设为对话模型，网关行为不变。向量模型的维度上限改为 2000：`00074` 会把已登记超过 2000 维且支持自定义维度的模型改为 2000 维；不支持自定义维度的模型保留原值，维度不变时仍可修改其他字段。
4. **检查原件目录**：PDF 原件默认保存在 `KNOWLEDGE_FILE_DIR=data/knowledge`。Compose 和容器部署已位于 `zentrola_data` 卷中，无需修改；二进制部署按 Backend 工作目录解析，请确认该目录可写并纳入备份；多实例部署必须改为共享目录。见[知识库文件存储](#知识库文件存储)。
5. **更新反向代理**：经过 Nginx 时，参照 [`nginx-multi-instance.conf`](nginx-multi-instance.conf) 为知识库上传路径增加单独的 `location`，放宽请求体上限与超时。
6. **更新备份范围**：之后的恢复集需要包含 `KNOWLEDGE_FILE_DIR`，并与 PostgreSQL 使用同一时间点的备份。

其余 `KNOWLEDGE_*` 配置项都有默认值，不填即可启动；需要调整时参照 `.env.example`。升级后验证时，除上面的检查项外，可以确认管理后台出现“知识库”菜单，并用一个向量模型创建知识库、上传文件、完成一次检索测试，见[知识库](knowledge-base.zh-CN.md)。

如需回滚到旧版本，请使用升级前的备份恢复。为避免丢失数据，这些迁移的 Down Migration 在已有相关数据时会拒绝执行，例如已创建向量或重排序模型、已有向量化或知识库用量记录、已创建知识库或已记录知识库操作日志。`00074` 的 Down Migration 也无法还原被调低的向量维度。

### 升级到 1.5.0

1.5.0 包含数据库迁移 `00076`，新增分组知识库授权表 `principal_group_knowledge_base_permission` 和两类操作日志。迁移只新增对象、不改动已有数据，执行很快。除上面的通用步骤外，还需要注意：

1. **同时替换 Backend 和 Admin Web**：新版管理后台在分组页授权知识库、在知识库页显示授权分组，依赖新版 Backend 的接口。旧客户端调用 `PUT /api/v1/groups/{id}` 时不传 `knowledgeBaseIds`，服务端会保留现有知识库授权。
2. **升级后为成员开放检索**：已有知识库默认没有授权给任何分组，成员和应用暂时都不能检索。需要开放时，在“用户分组”中为相应分组勾选知识库，见[成员与应用检索](knowledge-base.zh-CN.md#9-成员与应用检索)。
3. **留意用量与额度**：成员和应用检索时的向量化与重排序 Token 记在调用方名下，计入授权该知识库的分组，并受个人与分组月度额度限制；管理员“检索测试”和后台处理仍记在“系统（知识库）”名下。

如需回滚，请使用升级前的备份恢复。`00076` 的 Down Migration 在已有分组知识库授权日志时会拒绝执行。

## 备份与恢复

Master Key 仅保存在所选通用配置中。二进制部署默认为：

```text
.env 中的 MASTER_KEY
```

仓库 Compose 部署则使用 `compose.yaml` 顶部 `master-key-file` 中的值，并将其挂载为容器内的 `/app/.env`。

PostgreSQL 中的 Provider Credential 必须使用原 Master Key 才能解密，因此有效恢复集包括：

- PostgreSQL 数据
- 加密 Provider Credential 时使用的原 Master Key
- 包含 `MASTER_KEY` 的原始部署配置
- 知识库原件目录 `KNOWLEDGE_FILE_DIR`（见下文），需要与 PostgreSQL 使用同一时间点的备份

应在隔离环境定期验证恢复流程，并通过权限控制和加密保护备份。只有数据库而没有原 Master Key 时，相关 Provider Credential 必须重新录入。

仓库 Compose 服务栈停止时不会删除命名数据卷：

```shell
docker compose stop
```

`docker compose down -v` 会永久删除命名数据卷，不能作为日常停止命令使用。

## 知识库文件存储

知识库上传的 PDF 原件保存在本地目录中，解析出的文字保存在 PostgreSQL；Markdown 和纯文本文件只把正文存入数据库，不保存原件。

| 配置项 | 默认值 | 取值约束 | 作用 |
| --- | --- | --- | --- |
| `KNOWLEDGE_STORAGE_DRIVER` | `local` | 目前只支持 `local` | 原件的存储方式。 |
| `KNOWLEDGE_FILE_DIR` | `data/knowledge` | 非空路径 | 本地存储根目录；相对路径按 Backend 工作目录解析。 |
| `KNOWLEDGE_UPLOAD_MAX_BYTES` | `10485760` | `1` 至 `104857600` 的整数 | 单个上传文件的字节数上限（默认 10 MiB）。 |
| `KNOWLEDGE_UPLOAD_MAX_FILES` | `20` | `1` 至 `100` 的整数 | 每次上传最多的文件数，超出的文件不处理。 |
| `KNOWLEDGE_UPLOAD_READ_TIMEOUT` | `5m` | 大于 `0` 的 duration | 读取一次上传请求体的时限，替代普通接口的 `HTTP_BODY_READ_TIMEOUT`。 |
| `KNOWLEDGE_WORKER_INTERVAL` | `5s` | 大于 `0` 的 duration | 后台处理任务的轮询间隔。 |
| `KNOWLEDGE_WORKER_BATCH` | `4` | `1` 至 `64` 的整数 | 每轮领取的文章和文件数，也是每个实例的最大并发数。 |
| `KNOWLEDGE_WORKER_LOCK_TTL` | `10m` | 大于 `KNOWLEDGE_EMBED_TIMEOUT`、`KNOWLEDGE_PDF_PARSE_TIMEOUT` 和 `KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT` | 处理锁的有效期；处理中每隔三分之一有效期自动续期，实例退出未归还的项过期后由其他实例接手。 |
| `KNOWLEDGE_EMBED_TIMEOUT` | `60s` | 大于 `0` 的 duration | 单次向量化调用的超时。 |
| `KNOWLEDGE_PDF_MAX_PAGES` | `500` | `1` 至 `5000` 的整数 | 单个 PDF 的页数上限，超出时直接标记失败。 |
| `KNOWLEDGE_PDF_PARSE_TIMEOUT` | `2m` | 大于 `0` 的 duration，且小于 `KNOWLEDGE_WORKER_LOCK_TTL` | 单个 PDF 的解析超时。 |
| `KNOWLEDGE_PDF_VISION_MAX_PAGES` | `50` | `1` 至 `1000` 的整数 | 单个 PDF 交给知识库视觉模型转写的扫描页、乱码页上限，超出时整份文件标记失败。 |
| `KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT` | `2m` | 大于 `0` 的 duration，且小于 `KNOWLEDGE_WORKER_LOCK_TTL` | 单页渲染加转写的超时。 |
| `KNOWLEDGE_PDF_VISION_MAX_EDGE` | `2000` | `512` 至 `4096` 的整数 | 渲染页面图片的长边像素上限。 |

- 镜像的工作目录是 `/app`，默认目录即 `/app/data/knowledge`，位于 `zentrola_data` 卷中，Compose 部署无需额外挂载。
- Backend 启动时会创建该目录，并写入、读回、删除一个探测文件；目录不可写时直接退出，请检查挂载和权限。容器内以 `zentrola` 用户（uid 10001）运行，挂载宿主机目录时需允许该用户写入。
- 多实例或 Kubernetes 多副本部署时，该目录必须由所有 Backend 实例共享（例如 NFS 或 `ReadWriteMany` 的 PVC）。`hostPath` 和 `ReadWriteOnce` 卷只适用于单副本，否则其他实例会找不到原件。
- 每个 Backend 实例都运行后台处理任务：领取待处理的文章和文件，切块后调用知识库绑定的向量模型，用量记在内置的“知识库”主体名下。多实例之间用数据库行锁分工，无需额外配置；每个实例最多同时处理 `KNOWLEDGE_WORKER_BATCH` 项，处理完一项就补领下一项。向量化失败按 1、5、15、60 分钟退避，共尝试 5 次后标记为失败，可在后台重试；服务商以请求错误拒绝某个切块（如超过输入长度上限）时直接标记失败。新建知识库、修改向量配置或删除知识库后，向量索引在后台创建或清理，数据量大时需要几分钟，期间检索结果正确但较慢。PDF 由内置的 pdfium 引擎（WebAssembly，无需安装系统库）在后台提取文字，引擎在第一次解析时加载，约需数秒；扫描件（没有文字层）、加密、损坏或超过页数上限的 PDF 直接标记失败，不会重试。
- 上传请求体上限为 `KNOWLEDGE_UPLOAD_MAX_BYTES × KNOWLEDGE_UPLOAD_MAX_FILES` 再加 1 MiB。经过 Nginx 时需要为上传路径单独放宽 `client_max_body_size` 和超时，见 [`nginx-multi-instance.conf`](nginx-multi-instance.conf)；调整这两个配置项时同步修改 Nginx。
- 原件按文件内容的 SHA-256 命名，存放为 `kb/<知识库 ID>/<文件哈希>.pdf`，不使用上传时的文件名。同一知识库内确认重复上传的文件共用一份原件。写入时先写临时文件并落盘，再重命名为正式文件。
- 删除文件或知识库时，数据库事务提交后才清理原件，并且只在没有其他文件记录引用同一原件时才删除；删除失败只记录 `KNOWLEDGE_FILE_DELETE_FAILED` 日志，不影响操作结果。

## 成本结算与用量核算

Zentrola 会随 Backend 启动两个成本处理任务。两个任务都会在启动时立即执行一次，之后按照各自的间隔周期执行：

- 账期结算任务处理已经结束的个人订阅和 API Key 账期。个人订阅费用按照 Token 用量分摊，API Key 核算结果按月汇总为结算记录。
- API Key 核算任务根据调用发生时生效的价格版本，异步计算单次调用的输入、缓存输入和输出成本。

使用成本数据前，应先在 Admin Web 中为相应 Provider Credential 配置价格。个人订阅需要配置周期费用，API Key 需要为其模型映射配置每百万 Token 单价。价格缺失或不完整时，相关调用会保持待核算状态，不会生成虚构成本。

后台任务使用以下配置。时间值采用 Go duration 格式，例如 `500ms`、`1m` 和 `1h`。

| 配置项 | 默认值 | 取值约束 | 作用 |
| --- | --- | --- | --- |
| `BILLING_SETTLEMENT_INTERVAL` | `1h` | 大于 `0` 的 duration | 扫描已结束账期的间隔。 |
| `BILLING_SETTLEMENT_GRACE` | `10m` | 大于或等于 `0` 的 duration | 账期结束后的等待时间，为延迟写入的用量记录预留缓冲；只有确认不存在延迟写入时才建议设置为 `0s`。 |
| `BILLING_SETTLEMENT_TIMEOUT` | `5m` | 大于 `0` 的 duration | 单轮账期结算的最长执行时间。 |
| `BILLING_API_KEY_RATING_INTERVAL` | `1m` | 大于 `0` 的 duration | 扫描待核算 API Key 调用的间隔。 |
| `BILLING_API_KEY_RATING_TIMEOUT` | `50s` | 大于 `0` 的 duration | 单轮 API Key 核算的最长执行时间。 |
| `BILLING_API_KEY_RATING_PAGE_SIZE` | `500` | `1` 至 `5000` 的整数 | 每页最多读取的待核算用量记录数。 |

普通部署建议保留默认值。增大核算页大小可以更快消化积压，但会增加单轮数据库压力；缩短执行间隔可以提高成本数据的新鲜度，但会增加查询频率。如果 Usage 持久化或上游用量上报可能延迟，应适当增加结算等待时间。

多实例部署通过 Redis 锁保证每类任务同一时间只有一个 Backend 实例执行。这两个锁采用 fail-closed 策略：Redis 不可用时，成本核算和结算暂停，并在后续扫描时重试；大部分 Gateway 请求和已经持久化的 Usage 记录仍可用，但带 `previous_response_id` 的会话续传，以及无法更新已有会话绑定的请求会暂时失败，成本页面数据也可能滞后。如果处理没有推进，可在 Backend 日志中检查 `BILLING_SETTLEMENT_LOCK_FAILED`、`SUBSCRIPTION_BILLING_FAILED`、`API_KEY_BILLING_FAILED`、`API_KEY_RATING_LOCK_FAILED` 或 `API_KEY_RATING_FAILED`。

月度 Token 配额不使用环境变量。管理员在 Admin Web 中按用户、应用或 Group 增加额度或取消额度限制。用量累计与 Usage 记录在同一 PostgreSQL 事务中提交；Group 归属按调用发生时的成员关系和模型授权保存。

迁移 `00051` 会按升级时的成员关系和模型授权补齐当前 UTC 月的既有 Group 用量。升级前发生的历史成员变更无法从旧 Usage 记录中准确还原。

## 日志

主要配置：

```dotenv
LOG_LEVEL=info
LOG_FILE_PATH=./runtime/logs
LOG_FILE_MAX_SIZE_MB=100
LOG_FILE_MAX_BACKUPS=10
LOG_FILE_RETENTION_DAYS=7
```

- 控制台固定使用自动着色的 `pretty` 格式；支持 ANSI 的 IDE Run Console（包括 GoLand）也会着色。设置标准环境变量 `NO_COLOR` 可关闭颜色。
- Docker 和 Kubernetes：将 stdout 交由容器运行时或日志 Agent 轮转并采集。
- 没有日志 Agent 的单机：设置 `LOG_FILE_PATH`，启用应用管理的轮转日志。发布包的 `.env.example` 默认设置为 `./runtime/logs`；留空可关闭文件日志。文件使用无颜色的 `pretty` 格式，每条记录换行输出。
- `LOG_FILE_PATH` 是日志根目录。日志按 UTC 日期建目录；例如 `./runtime/logs` 会写入 `./runtime/logs/2026-09-17/app-1.log` 和 `error-1.log`。
- `app-*.log` 包含达到 `LOG_LEVEL` 的完整日志；`error-*.log` 是其中 `ERROR` 及以上记录的附加副本。两类文件分别按 `LOG_FILE_MAX_SIZE_MB` 轮转，并分别保留当前文件之外最多 `LOG_FILE_MAX_BACKUPS` 个历史分卷。
- `LOG_FILE_RETENTION_DAYS` 默认是 `7`，表示保留最近 7 个 UTC 自然日（含当天）；设为 `0` 可关闭按天清理。清理在启动和 UTC 跨日轮转时执行，与分卷数量限制同时生效。
- 日志清理是尽力而为的后台维护：目录不存在视为无需清理；删除失败只向 stderr 报告一次，不阻止服务启动或后续日志写入。
- 升级前已有的 `log-日期-序号.log` 不会自动迁移或删除。
- 使用 `--config` 时，相对目录以配置文件所在目录为基准；否则以进程工作目录为基准。
- 多个进程不能写入同一个日志目录。
- `APP_ENV=dev` 和 `APP_ENV=test` 会记录未经脱敏、未经截断的完整请求和响应正文，其中可能包含凭据、prompt、消息和模型输出。不得对外发送这些日志；`APP_ENV=prod` 不记录请求和响应正文。

访问日志摘要会排除敏感认证 Header。可以使用响应中的 `X-Trace-ID` 和 `X-Span-ID` 关联请求。

## 安全基线

- 通过 HTTPS 暴露 Admin Web 和 Gateway。
- CORS 只允许实际使用的 Admin Web Origin。
- 不要将 PostgreSQL 和 Redis 暴露到公网。
- 将 `.env`、Master Key、Provider Credential、管理员密码和 Virtual Key 作为秘密保存。
- 成员离职或权限变化后及时撤销 Virtual Key。
- 修改凭据、数据库结构或部署前先备份。
- 怀疑存在漏洞时按照 [SECURITY.zh-CN.md](../SECURITY.zh-CN.md) 处理。
