# Changelog / 变更记录

All notable changes to Zentrola are documented here. Dates use UTC. The project follows semantic versioning after `1.0.0`.

Zentrola 的重要变化记录在此。日期使用 UTC；从 `1.0.0` 起遵循语义化版本。

## [1.7.4] - 2026-12-22

### Added / 新增

- The dialog for custom (non-official) providers has a **Quick add** button in the model mapping area. Enter a model code and a name, both required, and the model is created as a text chat model, enabled, and selected for the provider right away. If an enabled model already uses the code, that model is selected instead of creating a duplicate. Disabled models still have to be enabled on the **Models** page, and embedding, rerank, and image-input models still have to be created there. Official providers accept only their own models, so they do not show this button.
- 三方服务商弹窗的模型映射区新增“快速添加”。填写模型编码和名称（均为必填）后，会立即新建并启用一个文本对话模型，并为该服务商勾选。编码已被某个启用的模型使用时直接勾选该模型，不重复创建。已停用的模型仍需到“模型”页启用，向量、重排和支持图片输入的模型仍需到“模型”页新建。官方服务商只能映射自家模型，因此不显示该按钮。
- **Test proxy** in the provider dialog requests a URL through the proxy settings currently in the form, before you save them. The URL defaults to `https://www.google.com`, and the provider's own endpoint addresses can be filled in with one click. Any HTTP response counts as a working proxy; a 403 is shown as a warning because the site may restrict the proxy's region or IP. Failures distinguish rejected proxy authentication, an unavailable proxy, a proxy that refuses the URL, an unreachable URL, and a timeout. The test sends no provider credentials and saves nothing. URLs typed by hand must be public HTTPS addresses.
- 服务商弹窗新增“测试代理”，保存之前就能用表单里当前填写的代理访问一个网址。网址默认为 `https://www.google.com`，也可一键填入该服务商的接口地址。收到任何 HTTP 响应都视为代理可用；返回 403 时单独提醒，因为网站可能限制了代理的出口地区或 IP。失败时会区分代理认证被拒、代理不可用、代理拒绝转发到该网址、网址无法访问和超时。测试不发送服务商凭据，也不保存配置。手动填写的网址只支持公网 HTTPS 地址。

### Changed / 变更

- Deleting a provider's last credential now disables the provider automatically and records the status change in the operation logs. Credentials that are only disabled still count as remaining. The confirmation dialog explains the effect before you delete.
- 删除服务商的最后一个凭据后，该服务商会自动停用，并在操作日志中记录状态变更。仅被停用、尚未删除的凭据仍算作剩余凭据。删除前的确认框会说明这一影响。
- Opening a provider's credential dialog no longer queries OpenAI subscription quota from the upstream; it shows the last recorded values. Select **Refresh quota** to update either type of subscription. If a refresh fails, the previous values stay on screen, and temporary errors offer a retry. Connection tests and gateway traffic still update quota as before.
- 打开服务商的凭据弹窗时，不再自动向上游查询 OpenAI 订阅的额度，只显示最近一次记录的数据。两类订阅都通过“刷新额度”手动更新。刷新失败时保留原有数据，临时性错误可直接重试。连接测试和网关转发仍会照常更新额度。
- A subscription whose quota has never been checked now shows **Not checked** as its runtime status, with a note that it is not routed until its quota is refreshed. The routing rule itself has not changed.
- 从未检查过额度的订阅，运行状态现在显示为“待检测”，并提示刷新额度之前不参与路由。路由规则本身没有变化。
- The **Change proxy credentials** switch is gone. Keep `******` in the proxy URL to reuse the saved username or password, type a new value to replace it, or remove both if the proxy needs no authentication.
- 移除“修改代理凭据”开关。代理地址中保留 `******` 表示沿用已保存的用户名或密码，填写新内容即为修改，两者都删除表示代理无需认证。
- The group dialog no longer has an **All models** view. The left column lists only enabled providers and opens on the first one; the model list, counts, search, and bulk selection on the right apply to the provider being viewed. If another provider's models fail to load, the dialog names it and offers a retry.
- 分组弹窗移除“全部模型”视图。左侧只列出启用的服务商，默认显示第一家；右侧的模型列表、计数、搜索和批量选择都只针对当前查看的服务商。其他服务商的模型加载失败时，会列出名称并提供重试。
- The publisher filter on the **Models** page and the publisher field in the model dialog now list only official publishers, including disabled ones. Models already assigned to another provider keep that publisher when edited.
- “模型”页的厂商筛选和模型弹窗的厂商字段现在只列出官方厂商，包括已停用的。已归属其他服务商的模型，编辑时仍保留原厂商。

### Fixed / 修复

- Content in the credential table no longer overlaps on narrow screens.
- 修复窄屏下凭据表格内容重叠的问题。

### Upgrade / 升级

- Upgrade the Backend and Admin Web together, then reload any Admin Web pages that are still open: an old page cannot save providers against the new Backend. There are no database migrations, dependency changes, or configuration changes.
- 请同时升级 Backend 和 Admin Web，并刷新仍打开着的管理页面，旧页面无法在新版 Backend 上保存服务商。没有数据库迁移、依赖变化或配置变化。
- API clients that create or edit providers (`POST /api/v1/providers`, `PUT /api/v1/providers/{id}`) must stop sending `updateProxyCredentials`; requests that still contain it are rejected with HTTP 400. The username and password in `proxyUrl` now take effect as submitted: send `******` to keep a saved value. A URL without them removes the saved proxy credentials, whereas they were previously kept unless the flag was set.
- 通过接口新增或编辑服务商（`POST /api/v1/providers`、`PUT /api/v1/providers/{id}`）的调用方必须停止发送 `updateProxyCredentials`，仍携带该字段的请求会返回 HTTP 400。`proxyUrl` 中的用户名和密码现在以提交内容为准：传 `******` 表示沿用已保存的值；地址中不带用户名和密码会清除已保存的代理凭据，而此前未设置该字段时会保留。
- New endpoint: `POST /api/v1/providers/test-proxy`. The quota refresh endpoint (`POST /api/v1/resources/{id}/refresh-quota`) may now also return `resetCredits`.
- 新增接口 `POST /api/v1/providers/test-proxy`。刷新额度接口（`POST /api/v1/resources/{id}/refresh-quota`）的响应可能新增 `resetCredits` 字段。
- After adding a subscription or replacing its credential, refresh its quota or run a connection test and make sure it succeeds: until a quota is recorded, the subscription receives no requests. Opening the credential dialog used to do this automatically for OpenAI subscriptions.
- 新增订阅或更换订阅凭据后，请刷新额度或执行一次连接测试，并确认成功；取得额度数据之前，该订阅不会接到请求。此前打开凭据弹窗会自动为 OpenAI 订阅完成这一步。
- To replace a provider's only credential, add the new one before deleting the old one. If the provider has been disabled, add a credential and then enable it manually. Avoid saving groups while it is disabled, because saving a group removes its access to disabled providers.
- 更换服务商唯一的凭据时，请先添加新凭据，再删除旧凭据。服务商已被自动停用的，补充凭据后需手动启用。停用期间请避免保存分组，否则会撤销该分组对它的授权。

## [1.7.3] - 2026-12-17

### Changed / 变更

- When creating or editing a group, **All models** lists each enabled model once if at least one enabled provider offers it. Search, bulk selection, and counts use the same list. Saving a group preserves existing grants for enabled models that temporarily have no enabled provider.
- 创建或编辑用户分组时，“全部模型”只列出至少一家启用服务商提供的启用模型，同一模型只显示一次。搜索、批量选择和计数都以此列表为准。已授权的启用模型若暂时没有启用的服务商提供，保存分组时仍会保留其授权。

### Fixed / 修复

- Chat Completions requests routed to Codex subscriptions no longer fail with `400 INVALID_REQUEST` just because they include `reasoning_effort` or `response_format`. The gateway maps these fields to `reasoning.effort` and `text.format` in Responses. It supports `text`, `json_object`, and `json_schema` and preserves the schema and its `strict` setting. Available reasoning levels and output formats depend on the upstream model.
- 通过 Codex 订阅调用 `/v1/chat/completions` 时，网关不再因请求携带 `reasoning_effort` 或 `response_format` 而返回 `400 INVALID_REQUEST`。网关将这两个参数分别转换为 Responses 的 `reasoning.effort` 和 `text.format`，支持 `text`、`json_object` 和 `json_schema`，并保留 JSON Schema 及其 `strict` 设置。可用的推理档位和输出格式取决于上游模型。
- Late responses from a closed group dialog can no longer overwrite the current dialog’s model list. If provider mappings fail to load, administrators can retry. The edit dialog waits for all required mappings before allowing changes to be saved.
- 关闭分组弹窗后，即使先前的请求延迟返回，也不会覆盖当前弹窗的模型列表。服务商映射加载失败时可重试，编辑分组时需等所需映射加载完成后才能保存。
- The English message for `MODEL_CATALOG_REQUEST_REJECTED` (HTTP 400) now also advises administrators to check the endpoint configuration.
- 模型目录请求被上游拒绝（HTTP 400，`MODEL_CATALOG_REQUEST_REJECTED`）时，英文提示补充了检查端点配置的建议。

### Security / 安全

- Admin Web now uses Vite 8.3.7 to fix [GHSA-p4f5-76q4-ffq7](https://github.com/advisories/GHSA-p4f5-76q4-ffq7), a remote code execution vulnerability in network-exposed Vite development servers. The packaged Admin Web serves static files and does not run the Vite development server.
- Admin Web 将 Vite 从 8.3.6 升级到 8.3.7，修复开发服务器暴露到网络时可能被远程执行代码的漏洞 [GHSA-p4f5-76q4-ffq7](https://github.com/advisories/GHSA-p4f5-76q4-ffq7)。发布包中的管理界面使用静态文件，不运行 Vite 开发服务器。

### Upgrade / 升级

- If you run Admin Web from source, run `npm ci` in `web` and restart the development server.
- 从源码运行管理界面的开发者请在 `web` 目录执行 `npm ci`，然后重启开发服务器。
- Upgrade the Backend and Admin Web together. No database migration or configuration change is required. Existing clients can continue sending the same requests. Clients that previously stripped `reasoning_effort` or `response_format` must send those fields again to use the corresponding options. Omitting `reasoning_effort` keeps the upstream default.
- 请同时升级 Backend 和 Admin Web。无需迁移数据库或修改配置，现有客户端可继续使用原有请求。此前为兼容网关而移除 `reasoning_effort` 或 `response_format` 的客户端，如需指定推理强度或输出格式，请恢复发送相应参数。省略 `reasoning_effort` 时沿用上游默认值。

## [1.7.2] - 2026-12-15

### Added / 新增

- The Backend can serve Go's `net/http/pprof` debug endpoints on a separate listener for diagnosing CPU, heap, and goroutine problems: set `PPROF_ADDR`, for example `127.0.0.1:6060`. It is off by default and is never mounted on the main HTTP port. These endpoints reveal heap contents and goroutine stacks that may contain Keys, Tokens, and upstream credentials, so only loopback addresses (`127.0.0.1`, `[::1]`, `localhost`) are accepted and any other address makes startup fail. Turn it on for an investigation and off again afterwards.
- Backend 可以在独立的监听地址上提供 Go 的 `net/http/pprof` 调试端点，用于排查 CPU、堆内存与 goroutine 问题：设置 `PPROF_ADDR`，例如 `127.0.0.1:6060`。默认关闭，也不会挂到主 HTTP 端口上。这些端点会暴露堆内存内容与 goroutine 栈，其中可能含 Key、Token 与上游凭据，因此只接受回环地址（`127.0.0.1`、`[::1]`、`localhost`），填其他地址会导致启动失败。排查时临时开启，用完关闭。

### Changed / 变更

- When every account behind the requested model is a subscription account that has reached its upstream quota, the gateway now returns `503 PROVIDER_QUOTA_EXHAUSTED` instead of the generic `RESOURCE_UNAVAILABLE`, so callers can tell a quota limit from a misconfigured account. If any of those accounts is unavailable for another reason — disabled, expired, blocked — or is an API Key account, the response stays `RESOURCE_UNAVAILABLE`. The message of `RESOURCE_UNAVAILABLE` now points at account status, validity, and quota rather than at a missing API Key.
- 请求的模型关联的账号全部是订阅账号、且都已达到上游额度上限时，网关返回 `503 PROVIDER_QUOTA_EXHAUSTED`，不再报笼统的 `RESOURCE_UNAVAILABLE`，调用方可以分清是额度用完还是账号配置有问题。其中只要有账号是因其他原因不可用（停用、过期、被封锁），或是 API Key 账号，仍返回 `RESOURCE_UNAVAILABLE`。`RESOURCE_UNAVAILABLE` 的提示文字改为指向账号状态、有效期与额度，不再只说缺少 API Key。
- The **Service health** panel on the home page is now **Service account status**, and its three states read **Recently available**, **Known unavailable**, and **Unconfirmed**, saying what each one is based on. An account that served a successful gateway request in the last 24 hours shows as recently available without a manual check. A blocked or quota-exhausted account is reported as unavailable ahead of a manual connectivity check result. The time beside each account is labeled as the last successful request, last failure, quota check, or manual check instead of a generic "last checked", and is hidden when there is none.
- 首页的“服务健康度”面板改名为“服务账号状态”，三种状态改为“近期可用”“已知不可用”“待确认”，并写明各自的判定依据。近 24 小时内有成功网关请求的账号直接显示为近期可用，不必手动检查；被封锁或订阅额度已耗尽的账号优先显示为不可用，不被手动连通性检查的结果盖过。账号旁的时间标明是最近成功请求、最近失败、额度检查还是手动检查，不再统一写“最近检查”，没有时间时不显示。
- A model catalog request answered with HTTP 400 now reports `MODEL_CATALOG_REQUEST_REJECTED` instead of the generic upstream failure, telling the administrator that the upstream rejected the request itself and that the credential and proxy configuration should be checked.
- 模型目录请求收到 HTTP 400 时返回 `MODEL_CATALOG_REQUEST_REJECTED`，不再报笼统的上游不可用，直接说明是上游拒绝了这次请求，应检查凭据与代理配置。
- The Backend now exits with a non-zero status when closing its Redis connections or the PDF engine fails during shutdown. These errors used to be ignored.
- Backend 关停时，关闭 Redis 连接或 PDF 引擎失败现在会以非零状态码退出，此前这类错误被忽略。

### Upgrade / 升级

- Replace the Backend and Admin Web together. There are no database migrations. The resource list API (`GET /api/v1/resources`) adds a `lastSuccessAt` field. Gateway clients that branch on error codes should handle the new `PROVIDER_QUOTA_EXHAUSTED`, which keeps HTTP status 503. `PPROF_ADDR` is a new optional setting; leaving it unset keeps the previous behavior.
- 同时替换 Backend 与 Admin Web。没有数据库迁移。服务账号列表接口（`GET /api/v1/resources`）新增 `lastSuccessAt` 字段。按错误码做判断的网关客户端需要处理新的 `PROVIDER_QUOTA_EXHAUSTED`，HTTP 状态码仍是 503。`PPROF_ADDR` 是新增的可选配置，不设置时行为与此前一致。

## [1.7.1] - 2026-12-13

### Changed / 变更

- The model publisher filter on the **Models** page, and the publisher field in the model dialog, now list the enabled providers instead of every official one: disabled providers are gone from both, and an enabled provider of any other type — a relay or a self-hosted gateway — now appears. Editing a model whose publisher has since been disabled keeps that publisher in the list, so saving no longer clears it.
- “模型”页的模型厂商筛选与模型弹窗的厂商字段现在列出启用的服务商，而不是全部官方服务商：停用的不再出现，其他类型的启用服务商（中转站、自建网关）也会列出。编辑发布方已被停用的模型时仍保留原厂商，保存不会把它清空。
- The hint in the model create dialog now explains the split between the model code clients call and the upstream code configured in provider mappings, and uses the standard info box. Secondary hint text and info boxes also share one set of styles across the console (knowledge base pages, the dashboard, confirmation dialogs, and form field hints), so spacing, color, and wrapping no longer differ from page to page.
- 新建模型弹窗的提示改为说明“客户端调用的模型编码”与“在服务商映射里配置的上游编码”的分工，并改用统一的信息框样式。控制台的次要说明文字与信息框也统一为同一套样式（知识库各页、首页、确认弹窗、表单字段说明），各页之间的间距、配色与折行不再不一致。

### Fixed / 修复

- Granting a provider in the group dialog now requires at least one of its models to be selected. Migration `00079` in 1.7.0 backfilled every existing group with all providers, and such a grant routes nothing while no model under it is selected; these empty grants are revoked once the mappings load. Selecting a model while viewing a provider grants that provider automatically, clearing its last model revokes it again, and the "at least one provider" rule applies only when at least one model is selected — so a group whose models are all cleared can still be saved.
- 分组弹窗里授权服务商现在以它名下至少勾选一个模型为前提。1.7.0 的迁移 `00079` 给历史分组回填了全部服务商，而名下一个模型都没勾时这条授权路由不到任何东西，这类空授权会在映射加载后撤销。在某家服务商的视图里勾选模型即自动补上它的授权，它的模型被取消到零则自动撤销；“至少勾选一个服务商”的校验只在勾了模型时才要求，模型全部取消的分组照样能保存。

### Upgrade / 升级

- Replace the Backend and Admin Web together. Only Admin Web changed in this release; there are no database migrations, API changes, or configuration changes.
- 同时替换 Backend 与 Admin Web 即可。本版只有管理界面的改动，没有数据库迁移、接口变化或配置变化。

## [1.7.0] - 2026-12-12

### Added / 新增

- A group now also decides which providers its members may route to. Provider access works like model access: denied by default, and a member in several groups gets the union of them. When the same model is mapped to several providers, different groups can therefore be sent to different upstreams — one group to the official provider, another to a relay. Group create and edit submit the whole provider set at once, and deleting a group or a provider revokes the matching grants in the same transaction. Knowledge base embedding, reranking, and page transcription run as the built-in system principal and are not filtered. `/me/upstream-quota` lists only the subscription accounts the caller can actually reach.
- 分组现在还决定成员可以路由到哪些服务商。服务商授权与模型授权一样默认拒绝，成员在多个分组时取并集。同一个模型映射到多个服务商时，不同分组因此可以走不同的上游——一个分组走官方，另一个走中转。分组的创建与编辑按整组提交服务商，删除分组或服务商时在同一事务内撤销对应授权。知识库的向量化、重排序与页面转写以内置系统主体运行，不受该过滤影响。`/me/upstream-quota` 只列出调用方实际走得到的订阅账号。
- Providers without a built-in catalog adapter can now sync models with an API Key credential: Zentrola reads `GET {base}/models` from the configured OpenAI endpoint, or `GET {base}/v1/models` from the Anthropic endpoint when no OpenAI endpoint is configured. Relay services and self-hosted gateways therefore no longer need every model created by hand on the **Models** page before it can be mapped. Private-network endpoints and provider proxies apply as configured; responses missing `object`, `owned_by`, or `has_more` are accepted, and entries with an invalid model code are skipped instead of failing the sync. Subscription credentials still work only for providers that have a built-in adapter.
- 没有内置目录适配器的服务商现在可以用 API Key 凭据同步模型：Zentrola 读取已配置 OpenAI 协议地址的 `GET {base}/models`，没有配置 OpenAI 协议地址时读取 Anthropic 协议地址的 `GET {base}/v1/models`。中转站和自建网关不必再先在“模型”页逐个新建模型才能建立映射。私有网络地址与服务商代理按配置生效；响应缺少 `object`、`owned_by`、`has_more` 时照常解析，模型编码无效的条目跳过而不是让整次同步失败。订阅凭据仍只支持有内置适配器的服务商。

### Changed / 变更

- Model sync records a model's publisher provider only when syncing from an official provider. A relay or self-hosted gateway that resells other vendors' models is no longer recorded as the publisher, and no longer backfills the publisher of existing models.
- 模型同步只在官方服务商的目录上记录模型发布方。转售其他厂商模型的中转站或自建网关不再被记成发布方，也不再回填已有模型的发布方。
- A model catalog request answered with HTTP 404 or 405 now reports `MODEL_CATALOG_NOT_FOUND` instead of the generic upstream failure, telling the administrator that the provider exposes no model catalog endpoint and that the models have to be selected by hand.
- 模型目录请求收到 HTTP 404 或 405 时返回 `MODEL_CATALOG_NOT_FOUND`，不再报笼统的上游不可用，直接说明该服务商没有模型目录接口、只能手工勾选模型。
- The group dialog replaces the separate provider and model fields with one selector: enabled providers on the left (selecting one grants routing through it, and its badge counts the selected models against the models it serves), and clicking a provider's name narrows the model list on the right to the models it actually provides. A fixed **All models** row at the top of the left column is where models without any provider mapping can still be found and revoked. Knowledge base access moves above it. Disabled providers are no longer listed, and their existing grants are revoked when the group is saved. Model access stays global: selecting a model under one provider grants it everywhere, and which provider handles a call is decided by routing and failover among the selected providers.
- 分组弹窗把原先分开的服务商和模型两块合成一个选择器：左栏列启用的服务商（勾选即授权经它路由，角标是“已选 / 该服务商提供的模型数”），点服务商名字时右栏只显示它实际提供的模型。左栏顶部固定的“全部模型”一行，用来查看和撤销没有任何服务商映射的模型。知识库授权移到了它前面。停用的服务商不再列出，保存分组时其已有授权一并撤销。模型授权仍是全局的：在某个服务商下勾选即在各处生效，实际由哪家处理取决于已授权服务商之间的路由与故障转移。

### Fixed / 修复

- Opening the group dialog no longer moves focus onto a field's help icon, whose bubble expanded and covered the form while the form controls were still loading and disabled.
- 打开分组弹窗时，焦点不再落到字段说明图标上——此前表单控件仍在加载、处于禁用状态，该图标的气泡随即展开盖住整个表单。
- The group create and edit dialogs share one loader for providers and for knowledge bases, and a stale response from the dialog opened first could overwrite the one opened after it. The edit dialog then showed nothing as granted while still reporting itself ready, so saving revoked that group's provider or knowledge base access.
- 分组的创建与编辑弹窗共用同一个服务商、知识库加载器，先打开的那次的过期响应会覆盖后打开的结果：编辑弹窗显示成一个都没授权、却仍报告加载完成，保存就把该分组的服务商或知识库授权撤销了。
- A disabled group whose granted providers had all been disabled could not be saved at all: no provider could be selected, yet saving still demanded at least one. Provider access is now left untouched when none can be selected, and the dialog says so.
- 已停用的分组若已授权的服务商恰好全被停用，弹窗完全无法保存：一个服务商都勾不上，保存却仍要求至少勾一个。现在一个都勾不上时不再改动服务商授权，弹窗里也写明了这一点。

### Security / 安全

- Build with Go 1.26.12 to fix five standard library advisories reachable from Zentrola: GO-2026-7052 and GO-2026-7051 (excessive CPU use when `ReverseProxy` forwards many trailers, and in IDNA processing), GO-2026-7049 (an HTTPS proxy's HTTP/2 connection pooled under the target authority), GO-2026-7039 (small field names pinning large `Content-Disposition` headers in memory), and GO-2026-7037 (excessive allocations in media type parsing).
- 使用 Go 1.26.12 构建，修复五条 Zentrola 会调用到的标准库公告：GO-2026-7052 与 GO-2026-7051（`ReverseProxy` 转发大量 trailer 以及 IDNA 处理时 CPU 消耗过高）、GO-2026-7049（HTTPS 代理的 HTTP/2 连接按目标 authority 复用连接池）、GO-2026-7039（短字段名使大的 `Content-Disposition` 头长期驻留内存）、GO-2026-7037（媒体类型解析分配过量）。

### Upgrade / 升级

- Replace the Backend and Admin Web together. Migration `00079` adds the group-to-provider permission table and backfills every existing group with all providers, including disabled ones, so routing behaves exactly as before the upgrade; review each group's providers afterwards if you want to narrow them. The group create API now requires `providerIds`; on edit, omitting it keeps the current grants and sending an empty array revokes them all. `/me/upstream-quota` returns only the subscription accounts the caller is allowed to route to. There are no configuration changes. Providers that already have an OpenAI or Anthropic endpoint start showing the model sync action in the provider list.
- 同时替换 Backend 与 Admin Web。迁移 `00079` 新增分组到服务商的授权表，并给现有分组回填全部服务商（含已停用的），升级前后的路由行为完全一致；想收窄范围的，升级后再逐个分组调整。分组创建接口现在要求传 `providerIds`；编辑时不传表示保留现有授权，传空数组表示全部撤销。`/me/upstream-quota` 只返回调用方可路由到的订阅账号。没有配置变化。已填写 OpenAI 或 Anthropic 协议地址的服务商会在列表中出现同步模型的操作。

## [1.6.2] - 2026-12-09

### Release / 发布

- Release bundles and container images now include the licenses of the PDFium WebAssembly module that the Backend embeds through `go-pdfium` for PDF text extraction: PDFium `chromium/8111` and the libraries compiled into it (such as FreeType, ICU, HarfBuzz, libjpeg-turbo, OpenJPEG, libpng, Little CMS, zlib, and Abseil), plus the Emscripten runtime libraries (musl, libc++, libc++abi, compiler-rt). `THIRD_PARTY_NOTICES.md` describes the module and carries the FreeType and Independent JPEG Group acknowledgements.
- 发布包和容器镜像补充了 Backend 经 `go-pdfium` 内嵌、用于提取 PDF 文字的 PDFium WebAssembly 模块的许可证：PDFium `chromium/8111` 及编译进模块的依赖库（如 FreeType、ICU、HarfBuzz、libjpeg-turbo、OpenJPEG、libpng、Little CMS、zlib、Abseil），以及 Emscripten 运行库（musl、libc++、libc++abi、compiler-rt）。`THIRD_PARTY_NOTICES.md` 增加了该模块的说明及 FreeType 与 Independent JPEG Group 的致谢。

### Upgrade / 升级

- Replace the Backend and Admin Web together. There are no code, database migration, API, or configuration changes.
- 同时替换 Backend 与 Admin Web 即可，没有代码改动、数据库迁移、接口变化或配置变化。

## [1.6.1] - 2026-12-09

### Security / 安全

- Upgrade `vue-i18n` in Admin Web to 11.4.27 to fix GHSA-9qc3-h48f-7h96 (CVE-2026-144408), a `sanitizeTranslatedHtml` bypass through unterminated attribute values, and GHSA-786j-gfwp-vhm5 (CVE-2026-144406), where the `escapeParameter` sanitizer could leave elements open. Third-party license notices are updated accordingly.
- 管理界面的 `vue-i18n` 升级至 11.4.27，修复 GHSA-9qc3-h48f-7h96（CVE-2026-144408）：属性值未闭合时可绕过 `sanitizeTranslatedHtml`；以及 GHSA-786j-gfwp-vhm5（CVE-2026-144406）：`escapeParameter` 处理后可能留下未闭合的元素。第三方许可证声明同步更新。

### Fixed / 修复

- The billing details table under **Cost Management** no longer scrolls horizontally in a 1440-pixel-wide window when the system uses a wider Chinese font.
- “成本管理”中的计费明细表在 1440 宽的窗口里不再因系统中文字体较宽而出现横向滚动。

### Release / 发布

- CI checks pass again: Go formatting is consistent across Go versions, a data race in a gateway test is fixed, and browser tests no longer depend on the runner's locale or on scroll timing.
- CI 检查恢复通过：Go 代码格式在各 Go 版本下保持一致，修复网关测试中的数据竞争，浏览器测试不再依赖运行环境的区域设置和滚动时机。

### Upgrade / 升级

- Replace the Backend and Admin Web together. There are no database migrations, API changes, or configuration changes.
- 同时替换 Backend 与 Admin Web 即可，没有数据库迁移、接口变化或配置变化。

## [1.6.0] - 2026-12-09

### Added / 新增

- PDF parsing now decides the text source page by page: pages with a usable text layer keep it, while scanned pages (mostly image with little text) and pages with garbled text are marked for transcription, and blank pages are skipped. Per-page results (source, status, failure reason, model, and token usage) are stored and can be viewed in **File Management**, and the file shows how many pages could not be read.
- PDF 解析改为逐页判断文字来源：文字层可用的页面直接使用，扫描页（以图片为主、文字很少）和乱码页标记为需要转写，空白页跳过；逐页结果（来源、状态、失败原因、模型与 Token 用量）会保存下来，可在“文件管理”中查看，文件也会显示没能取得文字的页数。
- A knowledge base can bind a vision model (a chat model that accepts image input). Pages that need transcription are rendered and sent to that model one at a time: body text and tables are transcribed verbatim, and charts become a `> [图表]` note listing only the labels and values printed on the chart. Calls go through the gateway's routing and failover and are recorded in usage under the system principal 知识库. Temporary model failures retry the whole file with backoff; rejected images, truncated or incomplete output (such as a table that stops midway), and refusals mark only that page as failed.
- 知识库可以绑定视觉模型（支持图片输入的对话模型）。需要转写的页面逐页渲染后交给该模型：正文和表格逐字转写，图表改为以 `> [图表]` 开头的说明，只列出图上标注的文字和数值。调用沿用网关的路由与故障转移，用量记在系统主体“知识库”下。模型临时失败时整个文件按退避重试；图片被拒、输出被截断或不完整（如表格写到一半）、模型拒答时只把该页记为失败。
- PDF files can be reparsed from the row's more-actions menu, either redoing every page or only the failed pages. Only-failed-pages reuses pages already transcribed by a model and sends no model calls when nothing has failed. Old chunks stay searchable until the new result replaces them.
- PDF 文件可在列表的“更多操作”中重新解析，可选“全部重新解析”或“只重做失败的页面”：后者复用已由模型转写成功的页面，没有失败页时不会调用模型。旧切块在新结果写回前仍可检索。
- The vision model and rerank model selectors in the knowledge base form support search.
- 知识库表单中的视觉模型和重排序模型下拉框支持搜索。

### Changed / 变更

- A chat model used as a knowledge base's vision model cannot be deleted or disabled, and its code, type, or image input cannot be removed until no knowledge base uses it.
- 被知识库用作视觉模型的对话模型，在仍被引用时不能删除、停用，也不能修改编码、类型或去掉图片输入。
- When a provider's endpoint resolves to a non-public address, the diagnosis now shows the rejected IP, and addresses in `198.18.0.0/15` include a hint that a proxy's fake-IP mode is likely the cause.
- 服务商地址解析到非公网地址时，诊断信息会给出被拒绝的 IP；属于 `198.18.0.0/15` 的地址还会提示可能是代理的 fake-IP 模式所致。

### Release / 发布

- GitHub Release notes are generated from the matching `CHANGELOG.md` section, and the release fails early when that section is missing. The notes list the published image tags.
- GitHub Release 说明改为从 `CHANGELOG.md` 中对应版本的一节自动生成，缺少该节时发布会提前失败；说明中会列出发布的镜像标签。

### Upgrade / 升级

- Replace the Backend and Admin Web together. Two database migrations (`00077_knowledge_file_page`, `00078_knowledge_vision_model`) run automatically on startup unless `MIGRATIONS_AUTO_APPLY=false`, in which case run the Backend's `migrate` command first. They add a table, nullable columns, and a column with a default, and extend the allowed operation log types; existing data is kept.
- 同时替换 Backend 与 Admin Web。本版有两个数据库迁移（`00077_knowledge_file_page`、`00078_knowledge_vision_model`），默认在启动时自动执行；设置了 `MIGRATIONS_AUTO_APPLY=false` 时请先执行 Backend 的 `migrate` 命令。迁移新增表、可空列和带默认值的列，并扩充操作日志的类型，不影响已有数据。
- New optional settings: `KNOWLEDGE_PDF_VISION_MAX_PAGES` (default `50`), `KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT` (default `2m`, must be shorter than the processing lock), and `KNOWLEDGE_PDF_VISION_MAX_EDGE` (default `2000`).
- 新增可选配置：`KNOWLEDGE_PDF_VISION_MAX_PAGES`（默认 `50`）、`KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT`（默认 `2m`，须小于处理锁有效期）、`KNOWLEDGE_PDF_VISION_MAX_EDGE`（默认 `2000`）。
- Existing PDF files are not reparsed automatically. To transcribe their scanned pages, bind a vision model to the knowledge base and reparse those files.
- 已有 PDF 文件不会自动重新解析；需要转写其中的扫描页时，先给知识库绑定视觉模型，再对这些文件执行重新解析。

## [1.5.2] - 2026-12-07

### Fixed / 修复

- Chat Completions requests routed to Google's OpenAI-compatible endpoint (`generativelanguage.googleapis.com/v1beta/openai` or `/v1/openai`) no longer fail when the client sends `store: false` or `store: null`; the unsupported field is removed before forwarding. Requests with `store: true` are rejected as invalid instead of being sent upstream.
- 转发到 Google OpenAI 兼容地址（`generativelanguage.googleapis.com/v1beta/openai` 或 `/v1/openai`）的 Chat Completions 请求在客户端携带 `store: false` 或 `store: null` 时不再失败：转发前会移除上游不支持的该字段；携带 `store: true` 的请求直接按参数错误拒绝，不会发往上游。

### Release / 发布

- The release workflow only moves the `latest` image tag when the version is the highest non-prerelease release tag, so patches to an older release line no longer move `latest` backwards.
- 发布工作流只在当前版本是全部正式版 tag 中最高的版本时更新 `latest` 镜像标签，旧版本线的补丁不再让 `latest` 回退。

### Documentation / 文档

- The README now defaults to Chinese, with the English version in `README.en.md`, and each language shows its own console screenshot.
- README 默认显示中文，英文版移至 `README.en.md`，并按语言展示对应的管理界面截图。

### Upgrade / 升级

- Replace the Backend and Admin Web together. There are no database migrations, API changes, or configuration changes.
- 同时替换 Backend 与 Admin Web 即可，没有数据库迁移、接口变化或配置变化。

## [1.5.1] - 2026-11-30

### Fixed / 修复

- The Knowledge base list no longer scrolls horizontally on common desktop widths, and the **Updated** column header is no longer covered by the pinned **Actions** column. The name column now takes the remaining width and the table needs at least 1100 pixels instead of about 1556.
- “知识库”列表在常见桌面宽度下不再出现横向滚动条，“更新时间”表头也不再被固定的“操作”列遮挡：名称列改为占用剩余宽度，表格最小宽度由约 1556 像素降到 1100 像素。
- The Models and Providers lists no longer scroll horizontally at a 1440-pixel window width; their minimum table width is reduced to 1120 pixels.
- “模型管理”和“服务商”列表在 1440 像素宽的窗口下不再横向滚动，表格最小宽度降到 1120 像素。

### Release / 发布

- The release workflow now builds and pushes the multi-architecture (`linux/amd64`, `linux/arm64`) image `longjianghu/zentrola:<version>` to Docker Hub, plus `latest` for non-prerelease versions, and appends the image digest to the release notes. The GitHub Release title is the version number only.
- 发布工作流自动构建并推送多架构（`linux/amd64`、`linux/arm64`）镜像 `longjianghu/zentrola:<版本号>` 到 Docker Hub，非预发布版本同时更新 `latest`，并在发布说明中追加镜像 digest；GitHub Release 标题只使用版本号。

### Upgrade / 升级

- Replace the Backend and Admin Web together. There are no database migrations, API changes, or configuration changes.
- 同时替换 Backend 与 Admin Web 即可，没有数据库迁移、接口变化或配置变化。

## [1.5.0] - 2026-11-30

### Added / 新增

- Knowledge bases can be granted to user groups. Members and applications in an enabled group can list the granted knowledge bases, read their categories, and search them with their Access Key through `GET /api/v1/me/knowledge-bases`, `GET /api/v1/me/knowledge-bases/{id}/categories`, and `POST /api/v1/me/knowledge-bases/{id}/search`. Access is denied by default and is the union of all groups. Administrators select the knowledge bases when creating or editing a group, or through `GET/PUT/DELETE /api/v1/groups/{id}/knowledge-bases[/{knowledgeBaseId}]`; `PUT /api/v1/groups/{id}` keeps the existing grants when `knowledgeBaseIds` is omitted. See [Knowledge base](docs/knowledge-base.md#9-search-by-members-and-applications).
- 知识库可以授权给用户分组。启用分组内的成员和应用可用 Access Key 通过 `GET /api/v1/me/knowledge-bases`、`GET /api/v1/me/knowledge-bases/{id}/categories`、`POST /api/v1/me/knowledge-bases/{id}/search` 列出已授权的知识库、读取分类并检索。默认拒绝，多个分组取并集。管理员在新建或编辑分组时勾选知识库，也可调用 `GET/PUT/DELETE /api/v1/groups/{id}/knowledge-bases[/{knowledgeBaseId}]`；`PUT /api/v1/groups/{id}` 不传 `knowledgeBaseIds` 时保留现有授权。见[知识库](docs/knowledge-base.zh-CN.md#9-成员与应用检索)。
- The knowledge base list and detail APIs return a read-only `authorizedGroups` field with the groups that grant each knowledge base. The Knowledge base page shows them in an **Authorized groups** column and in the edit dialog; access is still changed on the User groups page. After a knowledge base is created, the Admin Web reminds the administrator to grant it to a group.
- 知识库列表与详情接口返回只读的 `authorizedGroups`，列出授权了该知识库的分组；“知识库”页在“授权分组”列和编辑弹窗中展示，授权仍在“用户分组”页修改。新建知识库后，管理后台提示需要在分组中授权。

### Changed / 变更

- Embedding and rerank tokens of searches by members and applications are recorded under the caller and the groups that grant the knowledge base, and are subject to their monthly quotas (429 `BUDGET_EXCEEDED`). Background processing and the admin Search test are still recorded under the built-in system principal.
- 成员和应用检索时的向量化与重排序 Token 记在调用方及授权该知识库的分组名下，并受其月度额度限制（429 `BUDGET_EXCEEDED`）；后台处理与管理员“检索测试”仍记在内置系统主体名下。
- On the User groups page, the knowledge base explanation moves into a help icon next to the field label, and the delete confirmation states that knowledge base grants are removed as well.
- “用户分组”页的知识库说明改为字段标签旁的提示图标；删除分组的确认文案注明知识库授权也会失效。

### Database / 数据库

- Migration `00076` adds the table `principal_group_knowledge_base_permission` and the operation types `GROUP_KNOWLEDGE_BASE_GRANT` and `GROUP_KNOWLEDGE_BASE_REVOKE`. It only adds objects and is backward compatible.
- 迁移 `00076` 新增表 `principal_group_knowledge_base_permission` 与操作类型 `GROUP_KNOWLEDGE_BASE_GRANT`、`GROUP_KNOWLEDGE_BASE_REVOKE`，只新增对象，向后兼容。

### Upgrade / 升级

- Replace the Backend and Admin Web together; the Backend applies migration `00076` on startup. No configuration changes are required. Existing knowledge bases are not granted to any group after the upgrade, so members and applications cannot search them until an administrator grants them. See [Upgrade](docs/operations.md#upgrading-to-150).
- 同时替换 Backend 与 Admin Web，Backend 启动时自动执行迁移 `00076`，无需修改配置。升级后已有知识库默认没有授权给任何分组，管理员在分组中授权后，成员和应用才能检索。见[升级说明](docs/operations.zh-CN.md#升级到-150)。

## [1.4.1] - 2026-11-29

### Security / 安全

- Build with Go 1.26.11 to fix GO-2026-6859, a race on request headers when `http.MaxBytesReader` is used by the net/http HTTP/1 server.
- 使用 Go 1.26.11 构建，修复 GO-2026-6859：net/http HTTP/1 服务端使用 `http.MaxBytesReader` 时请求头存在竞态。
- Upgrade OpenTelemetry to 1.47.0 and `otelhttp` to 0.72.0 to fix GO-2026-6975 and GO-2026-6974: excessive memory use when parsing baggage, and a bypass of attribute length limits. Third-party license notices are updated accordingly.
- 升级 OpenTelemetry 至 1.47.0、`otelhttp` 至 0.72.0，修复 GO-2026-6975 与 GO-2026-6974：解析 baggage 时内存占用放大，以及属性长度限制可被绕过；第三方许可证声明同步更新。

### Documentation / 文档

- Remove the description of the article Markdown preview, which the knowledge base editor no longer provides.
- 删除知识库文档中关于文章 Markdown 预览的说明，编辑器已不再提供该功能。

### Upgrade / 升级

- No database migrations or configuration changes. Replace the Backend and Admin Web binaries or pull the new image.
- 不含数据库迁移和配置变更，替换 Backend 与 Admin Web 程序或拉取新镜像即可。

## [1.4.0] - 2026-11-29

### Added / 新增

- Knowledge bases can optionally select a rerank model, including one served by a different provider from the embedding model. Search reranks four times the requested result count (at least 20, at most 50) of RRF candidates through a compatible `/rerank` endpoint, sending at most 2,000 characters of each chunk, reports the score and latency, and falls back to RRF if reranking fails.
- 知识库可选配重排序模型，允许与向量模型使用不同服务商。检索会通过兼容 `/rerank` 接口重排返回条数 4 倍（至少 20 条、最多 50 条）的 RRF 候选，每个切块最多发送 2000 字，并展示评分与耗时；重排失败时回退原 RRF 顺序。
- Each knowledge base has a relevance threshold (default 0.5), the maximum cosine distance a vector candidate may have; keyword matches are not affected. The rerank model and the threshold are saved with the name and description through `PATCH /api/v1/knowledge-bases/{id}` (or with the vector settings through `reconfigure`) in one transaction, take effect on the next search, and do not reprocess content.
- Rerank requests to Qwen (DashScope) endpoints ending in `/compatible-mode/v1` are sent to `/compatible-api/v1/reranks` on the same host, which uses the same request and response format.
- 通义千问（DashScope）端点地址以 `/compatible-mode/v1` 结尾时，重排序请求发往同一域名下的 `/compatible-api/v1/reranks`，请求与响应格式相同。
- 每个知识库可设置相关度阈值（默认 0.5），即向量候选允许的最大余弦距离，关键词命中不受影响。重排序模型与该阈值随名称、说明经 `PATCH /api/v1/knowledge-bases/{id}`（或随向量配置经 `reconfigure`）在同一事务中保存，下次检索立即生效，无需重新处理内容。
- Add a built-in knowledge base. Administrators maintain knowledge bases, a shared category tree of up to 3 levels, Markdown articles written in the Admin Web, and uploaded `.md`, `.markdown`, `.txt`, and `.pdf` files under the new Knowledge base menu. Content is chunked by structure and embedded by a background worker on every Backend instance, and the Search test page runs hybrid search that fuses pgvector HNSW vector search and pg_bigm keyword search with RRF, with category filters, page ranges for PDFs, and automatic fallback to a single path. See [Knowledge base](docs/knowledge-base.md).
- 新增内置知识库。管理员在新的“知识库”菜单中维护知识库、最多 3 级且文章与文件共用的分类树、在后台编写的 Markdown 文章，以及上传的 `.md`、`.markdown`、`.txt`、`.pdf` 文件。内容按结构切块，由每个 Backend 实例上的后台任务向量化；“检索测试”页提供混合检索，用 RRF 融合 pgvector HNSW 向量检索与 pg_bigm 关键词检索，支持按分类过滤、PDF 结果带页码，任一路不可用时自动降级。见[知识库](docs/knowledge-base.zh-CN.md)。
- Extract text from PDFs with the built-in pdfium engine running as WebAssembly, so no system libraries are required. PDF originals are stored in `KNOWLEDGE_FILE_DIR`; scanned PDFs without a text layer are not supported yet and fail with a clear reason.
- PDF 文字由内置的 pdfium 引擎（以 WebAssembly 运行）提取，无需安装系统库。PDF 原件保存在 `KNOWLEDGE_FILE_DIR`；暂不支持没有文字层的扫描件，这类文件会直接失败并给出原因。
- Changing a knowledge base's embedding model, dimensions, or chunking parameters shows an impact estimate first. After confirmation, all existing chunks are deleted and every article and file is reprocessed; search keeps working with incomplete results and reports progress.
- 修改知识库的向量模型、维度或切块参数时先预估影响；确认后删除全部现有切块，所有文章和文件重新处理，期间检索照常可用但结果不完整，并显示处理进度。
- Add model types `CHAT`, `EMBEDDING`, and `RERANK`, with dimensions, custom-dimension support, and max input tokens for embedding models. Existing models become chat models.
- 模型新增类型 `CHAT`、`EMBEDDING`、`RERANK`，向量模型可配置维度、是否支持自定义维度和最大输入长度；已有模型自动设为对话模型。
- Add `POST /v1/embeddings` to the gateway. It accepts embedding models only, does not support streaming, routes to the first OpenAI-compatible provider mapping served by an API key, and records input tokens. Chat and image endpoints accept chat models only, and `GET /v1/models` lists chat models only.
- 网关新增 `POST /v1/embeddings`：只接受向量模型，不支持流式，路由到排序最前、以 API Key 接入的 OpenAI 兼容服务商映射，并记录输入 Token。对话与图片接口只接受对话模型，`GET /v1/models` 只列出对话模型。
- Embedding usage from knowledge base processing and search is recorded under a built-in system principal and shown as "System (knowledge base)" in usage analytics and cost management.
- 知识库后台处理与检索产生的向量化用量记在内置的系统主体名下，在用量分析和成本管理中显示为“系统（知识库）”。
- Add `KNOWLEDGE_STORAGE_DRIVER`, `KNOWLEDGE_FILE_DIR`, `KNOWLEDGE_UPLOAD_MAX_BYTES`, `KNOWLEDGE_UPLOAD_MAX_FILES`, `KNOWLEDGE_UPLOAD_READ_TIMEOUT`, `KNOWLEDGE_WORKER_INTERVAL`, `KNOWLEDGE_WORKER_BATCH`, `KNOWLEDGE_WORKER_LOCK_TTL`, `KNOWLEDGE_EMBED_TIMEOUT`, `KNOWLEDGE_PDF_MAX_PAGES`, and `KNOWLEDGE_PDF_PARSE_TIMEOUT`. All have defaults; see [Knowledge base file storage](docs/operations.md#knowledge-base-file-storage).
- 新增配置项 `KNOWLEDGE_STORAGE_DRIVER`、`KNOWLEDGE_FILE_DIR`、`KNOWLEDGE_UPLOAD_MAX_BYTES`、`KNOWLEDGE_UPLOAD_MAX_FILES`、`KNOWLEDGE_UPLOAD_READ_TIMEOUT`、`KNOWLEDGE_WORKER_INTERVAL`、`KNOWLEDGE_WORKER_BATCH`、`KNOWLEDGE_WORKER_LOCK_TTL`、`KNOWLEDGE_EMBED_TIMEOUT`、`KNOWLEDGE_PDF_MAX_PAGES`、`KNOWLEDGE_PDF_PARSE_TIMEOUT`，均有默认值，见[知识库文件存储](docs/operations.zh-CN.md#知识库文件存储)。

### Changed / 变更

- **Breaking:** the model management API removes `outputModalities`; requests that still send it return `400`.
- **不兼容变更**：模型管理接口删除 `outputModalities` 字段，继续传入时返回 `400`。
- An embedding model can be mapped to only one provider and has no failover. Adding a mapping for an embedding model already served by another provider returns `409 EMBEDDING_MODEL_SINGLE_PROVIDER`, and a model served by multiple providers cannot become an embedding model. Chat and rerank models keep multi-provider failover.
- 向量模型只能映射到一个服务商，不做故障转移：为已由其他服务商提供的向量模型添加映射时返回 `409 EMBEDDING_MODEL_SINGLE_PROVIDER`，已由多个服务商提供的模型不能改为向量模型。对话与重排序模型仍支持多服务商故障转移。
- An embedding model used by a knowledge base that is not deleted cannot be disabled or deleted, and its code, type, dimensions, custom-dimension support, and max input tokens cannot be changed. Its provider mapping cannot be removed or have its upstream model code changed, and a provider that maps it cannot be deleted. These operations return `409 EMBEDDING_MODEL_IN_USE`; switch the knowledge base to another model first.
- 被未删除知识库使用的向量模型不能停用或删除，也不能修改编码、类型、向量维度、是否支持自定义维度和最大输入长度；不能移除它的服务商映射或修改上游模型编码，也不能删除映射了它的服务商。这些操作返回 `409 EMBEDDING_MODEL_IN_USE`，需先在知识库中切换到其他模型。
- The Backend now requires the `vector` (pgvector 0.8 or later), `pg_bigm`, and `btree_gin` extensions and checks them before applying migrations, stopping with an error that lists missing extensions.
- Backend 现在依赖 `vector`（pgvector 0.8 及以上）、`pg_bigm` 和 `btree_gin` 扩展，执行迁移前会检查，缺少时报错退出并列出缺少的扩展。
- Add a separate `location` for knowledge base uploads to the Nginx example, raising the body size limit and timeouts for that path.
- Nginx 示例为知识库上传路径增加单独的 `location`，放宽该路径的请求体上限与超时。
- Add the go-pdfium and wazero dependencies and update the third-party license notices.
- Embedding model dimensions are limited to 2,000, the knowledge base index limit. Existing models that support custom dimensions and were registered above 2,000 are set to 2,000. Existing models without custom-dimension support keep their original value and can still be edited as long as the dimensions stay unchanged.
- 向量模型维度上限改为 2000，与知识库索引上限一致。已登记超过 2000 维且支持自定义维度的存量模型改为 2000 维；不支持自定义维度的存量模型保留原值，维度保持不变时仍可修改其他字段。
- 新增 go-pdfium 与 wazero 依赖，并同步第三方许可证声明。

### Documentation / 文档

- Document that `/v1/responses` through a Codex subscription requires `"stream": true`; a missing or `false` value returns `400 INVALID_REQUEST`, and `/v1/chat/completions` should be used for non-streaming results. Add `400 INVALID_REQUEST` troubleshooting, including non-ASCII `curl -d` bodies on the Windows command line.
- 补充说明通过 Codex 订阅调用 `/v1/responses` 时必须设置 `"stream": true`，缺少或为 `false` 时返回 `400 INVALID_REQUEST`，需要非流式结果时改用 `/v1/chat/completions`；常见问题新增 `400 INVALID_REQUEST` 排查，包括在 Windows 命令行用 `curl -d` 直接传入中文等非 ASCII 正文的情况。

### Upgrade notes / 升级说明

- Migrations `00066` to `00075` are applied at startup when `MIGRATIONS_AUTO_APPLY=true`; otherwise run `zentrola migrate` before starting the new version. `00069` builds an index on `usage_record` with `CREATE INDEX CONCURRENTLY` outside a transaction; it takes longer on large tables, and can be run again if interrupted.
- 升级需执行迁移 `00066` 至 `00075`：`MIGRATIONS_AUTO_APPLY=true` 时 Backend 启动会自动执行，否则请在启动新版本前运行 `zentrola migrate`。`00069` 在事务外以 `CREATE INDEX CONCURRENTLY` 为 `usage_record` 建索引，数据量大时耗时较长，中断后重新执行迁移即可。
- Before upgrading, provide the required extensions: Compose deployments use `longjianghu/postgres:17.11-alpine3.24` (introduced in 1.3.3); external databases need pgvector and pg_bigm installed, and an account allowed to create extensions or a DBA running `CREATE EXTENSION vector; CREATE EXTENSION pg_bigm; CREATE EXTENSION btree_gin;`.
- 升级前先准备扩展：Compose 部署使用 `longjianghu/postgres:17.11-alpine3.24`（1.3.3 起提供）；外部数据库需安装 pgvector 与 pg_bigm，并使用有权创建扩展的账号，或由 DBA 执行 `CREATE EXTENSION vector; CREATE EXTENSION pg_bigm; CREATE EXTENSION btree_gin;`。
- Replace Backend and Admin Web together, and update scripts that still send `outputModalities`.
- Backend 与 Admin Web 需同时替换，仍传入 `outputModalities` 的脚本需同步修改。
- PDF originals default to `data/knowledge`, inside the `zentrola_data` volume for Compose and container deployments. Binary deployments must make sure the directory is writable; multi-instance deployments must share it across all Backend instances. Back up this directory at the same point in time as PostgreSQL.
- PDF 原件默认保存在 `data/knowledge`，Compose 与容器部署中位于 `zentrola_data` 卷内；二进制部署需确认该目录可写，多实例部署必须让所有 Backend 实例共享该目录。备份时需与 PostgreSQL 使用同一时间点备份该目录。
- Down migrations refuse to run once related data exists, and the down migration of `00074` cannot restore embedding dimensions it lowered to 2,000; to roll back, restore the pre-upgrade backup. See [Upgrading to the knowledge base release](docs/operations.md#upgrading-to-the-knowledge-base-release).
- 已有相关数据时 Down Migration 会拒绝执行，`00074` 的 Down Migration 也无法还原被改为 2000 的向量维度，回滚请使用升级前的备份恢复。见[升级到包含知识库的版本](docs/operations.zh-CN.md#升级到包含知识库的版本)。

## [1.3.4] - 2026-11-20

### Changed / 变更

- Use the root `VERSION` file as the sole application version for the backend and frontend builds. Release bundles include it; CI, release tags, and container builds read it. The private npm package no longer duplicates the application version.
- 前后端构建统一使用根目录 `VERSION` 作为唯一应用版本号。发布包包含该文件；CI、发布标签和容器构建从中读取版本，私有 npm 包不再重复声明应用版本。

### Added / 新增

- Support WorkBuddy and DeepSeek Harness with Codex subscriptions through `/v1/chat/completions`. Zentrola converts supported Chat Completions requests and responses to and from the subscription's `/v1/responses` protocol, including streaming, conversation history, images, and function tools. Unsupported request fields return `400 INVALID_REQUEST`.
- 支持 WorkBuddy 和 DeepSeek Harness 通过 `/v1/chat/completions` 使用 Codex 订阅。Zentrola 在网关中转换受支持的 Chat Completions 请求与订阅所需的 `/v1/responses` 响应，包括流式输出、历史消息、图片和函数工具；不支持的请求字段返回 `400 INVALID_REQUEST`。

### Fixed / 修复

- Refresh Codex subscription tokens and access quota and reset-credit endpoints over HTTP without starting Codex app-server. Rotated tokens continue to use the Redis lock and conditional credential update. These Codex endpoints are not documented stable third-party APIs.
- Codex 订阅令牌刷新、额度查询及重置卡兑换改为直接调用 HTTP 接口，不再启动 Codex app-server；轮换令牌仍通过现有 Redis 锁与凭据条件更新保存。这些 Codex 接口不是公开承诺稳定的第三方 API。
- Build the application image from Alpine without bundling Codex CLI, and remove the unused Codex base image. Model catalog synchronization falls back to the verified client version when CLI is absent.
- 主应用镜像改为从 Alpine 构建，不再打包 Codex CLI，并移除不再使用的 Codex 基础镜像。未安装 CLI 时，模型目录同步使用已验证的内置客户端版本。
- Configure subscription model synchronization through `CODEX_CLIENT_VERSION` in `.env`, using the verified default `0.171.0` when empty. Startup no longer executes `codex --version`. This compatibility version is independent of the application `VERSION`; upstream catalog contents depend on it. Compose forwards the setting to the backend container.
- 订阅模型同步改用 `.env` 中的 `CODEX_CLIENT_VERSION`，留空时使用已验证的默认值 `0.171.0`，启动时不再执行 `codex --version`。该兼容版本与应用 `VERSION` 独立，上游返回的模型目录随其变化；Compose 会将配置传入后端容器。
- Accept matching `Authorization` and `X-Api-Key` headers from WorkBuddy, handle its message metadata, and accept DeepSeek Harness requests with `store: false`. Streaming usage is emitted only when `stream_options.include_usage` is true.
- 接受 WorkBuddy 同时发送且值一致的 `Authorization` 与 `X-Api-Key`，处理其消息元数据，并兼容 DeepSeek Harness 的 `store: false` 请求。仅在 `stream_options.include_usage` 为 true 时输出流式用量信息。

## [1.3.3] - 2026-11-08

### Changed / 变更

- The PostgreSQL service in `compose.yaml` now uses `longjianghu/postgres:17.11-alpine3.24`, which is built on the official `postgres:17.11-alpine3.24` and adds the pgvector and pg_bigm extensions (see `docker/postgres/README.md`). The image only ships the extension files and does not create the extensions. Data volumes created with `postgres:17.11-alpine` can be reused directly; back up with `pg_dump` before upgrading.
- `compose.yaml` 中的 PostgreSQL 改用 `longjianghu/postgres:17.11-alpine3.24`，基于官方 `postgres:17.11-alpine3.24`，额外提供 pgvector 与 pg_bigm 扩展（见 `docker/postgres/README.md`）。镜像只提供扩展文件，不会创建扩展。原先使用 `postgres:17.11-alpine` 的数据卷可直接沿用，升级前请先用 `pg_dump` 备份。
- The default Gateway request body limit `GATEWAY_MAX_BODY_BYTES` is raised from 32 MiB (`33554432`) to 64 MiB (`67108864`), matching `client_max_body_size 64m` in the Nginx example. Codex resends earlier generated images in every request of a conversation, so image generation could exceed 32 MiB and fail with `413 REQUEST_TOO_LARGE`. Requests below the limit are unaffected; each large request in flight is held in memory, so plan memory for concurrent large requests. Instances that set `33554432` explicitly, for example copied from an older `.env.example`, keep the old limit until the value is updated.
- 网关请求体默认上限 `GATEWAY_MAX_BODY_BYTES` 由 32 MiB（`33554432`）提高到 64 MiB（`67108864`），与 Nginx 示例的 `client_max_body_size 64m` 一致。Codex 会在同一会话的每次请求中重发此前生成的图片，生图时请求可能超过 32 MiB 并返回 `413 REQUEST_TOO_LARGE`。未超过上限的请求不受影响；处理中的大请求会整体占用内存，请按并发大请求数量预留内存。显式设置了 `33554432` 的实例（如从旧版 `.env.example` 复制）需修改该值后才会生效。

### Fixed / 修复

- The runtime status of a credential in the Providers credential list shows "Exhausted" when its quota is exhausted and has not reset yet, matching the dashboard service health and gateway routing. Previously it showed "Healthy". On the dashboard, a credential whose quota reset time has passed is no longer marked unavailable.
- 服务商凭据列表中，额度耗尽且未到重置时间的凭据，运行状态显示“额度耗尽”，与首页服务健康度及网关调度一致；此前显示“正常”。首页服务健康度不再把已过额度重置时间的凭据标为不可用。
- The quota check time of Claude subscription credentials is no longer truncated; the refresh button moves to the next line when the column is narrow.
- Claude 订阅凭据的额度检查时间不再被截断，列宽不足时“刷新额度”按钮换到下一行。

## [1.3.2] - 2026-10-29

### Documentation / 文档

- Reworked the project site to explain gateway requests, client-side management, and extending Zentrola through the Marketplace. Clarified Redis as a deployment requirement while retaining the documented fallback during temporary outages. Added a clearly labeled third-party referral link to the READMEs.
- 重写项目网站，说明 Gateway 请求、客户端内管理及通过 Marketplace 扩展 Zentrola。明确 Redis 是部署要求，同时保留临时故障时的回退说明，并在 README 中明确标注第三方推荐链接。

## [1.3.1] - 2026-10-29

### Added / 新增

- Administrators can enable or disable individual provider subscription credentials and API Keys with a routing status switch in the credential list. Disabled credentials are excluded from new gateway requests, model availability and provider activation; eligible credentials take over automatically. Manual enablement is separate from runtime health, and subscription authentication refresh continues while a credential is disabled.
- 管理员可在凭据列表中通过“调用状态”开关逐条启停服务商订阅凭据和 API Key。停用凭据不参与新网关请求、模型可用性判断和服务商启用验证，其他可用凭据自动接替。人工开关与运行故障状态独立，停用期间仍会刷新订阅认证材料。

### Fixed / 修复

- A provider whose credentials are all disabled still offers manual connection tests for those credentials.
- 服务商全部凭据停用时，仍可对这些凭据手动执行连接测试。
- Provider names and codes wrap in the Providers list instead of being truncated; the quick actions stay to the right of the name.
- 服务商列表中的名称和编码改为完整换行展示，不再截断，快捷操作图标仍位于名称右侧。
- Subscription quota queries made with a member Key (`GET /api/v1/me/upstream-quota`) no longer list disabled credentials or refresh their quota from the upstream.
- 成员 Key 查询订阅号额度（`GET /api/v1/me/upstream-quota`）时不再列出已停用凭据，也不再向上游刷新其额度。

### Migration / 迁移

- Migration `00065` adds `provider_credential.is_enabled` with a default of `TRUE`. Existing credentials remain enabled. The admin API exposes `isEnabled` and `PATCH /api/v1/resources/{id}/enabled`.
- 迁移 `00065` 新增默认值为 `TRUE` 的 `provider_credential.is_enabled`，现有凭据保持启用。管理接口新增 `isEnabled` 字段及 `PATCH /api/v1/resources/{id}/enabled`。
- Upstream conversations continued with `previous_response_id` remain tied to their original account and cannot resume through another credential after that account is disabled; start a new conversation to use automatic routing.
- 携带 `previous_response_id` 的上游会话仍绑定原账号；停用该账号后无法通过其他凭据续接，需开启新会话才能使用自动选路。

## [1.3.0] - 2026-10-23

### Added / 新增

- Member Access Keys can be granted admin access with a single checkbox when issued, or toggled later from the Key list (`PUT /api/v1/access-keys/{id}/management-permission`). Keys without it are ordinary Keys. A Key with admin access can view the quota of every provider subscription account its member can be routed to, one entry per account and without specifying a model (`GET /api/v1/me/upstream-quota`), and can manage ordinary members through MCP as described below. Members can query their current UTC-month Token usage and personal quota; model-specific remaining quota uses the smallest remaining amount across the member and applicable groups.
- 成员 Access Key 签发时可勾选“后台管理”，也可在 Key 列表中随时切换（`PUT /api/v1/access-keys/{id}/management-permission`）；未勾选的是普通 Key。具备后台管理权限的 Key 无需指定模型即可查看该成员可路由到的全部服务商订阅号额度，每个账号一条（`GET /api/v1/me/upstream-quota`），并可按下文通过 MCP 管理普通成员。成员可查询当前 UTC 月所有模型的 Token 总用量及个人额度；指定模型的剩余额度取个人与适用用户组中的最小值。
- Member Keys with admin access can, through MCP, list active groups (`GET /api/v1/me/manage/groups`), create ordinary members with an active first Key in at least one active group, issue ordinary Keys to any ordinary member, and enable or disable ordinary members (`PUT /api/v1/me/manage/members/{id}/status`). The operator's own member and members holding management permission cannot be targeted. Issuing a Key never changes member status and is rejected with `MEMBER_DISABLED` for disabled members. Disabling a member blocks all of its Keys immediately without revoking them, and re-enabling restores them; enabling requires at least one valid Key. These tools cannot create administrators or issue Keys to administrator accounts. Member creation, first-Key issuance, group assignment, and activation commit together. Newly issued Keys never inherit management permission.
- 具备后台管理权限的成员 Key 可通过 MCP 查询启用分组（`GET /api/v1/me/manage/groups`），创建普通成员（必须指定至少一个启用分组）及已启用的首把 Key，可为任意普通成员签发普通 Key，并可启停用普通成员（`PUT /api/v1/me/manage/members/{id}/status`）。操作者本人及持有管理授权的成员不能作为操作对象。签发 Key 不改变成员状态，停用成员签发时返回 `MEMBER_DISABLED`。停用后该成员全部 Key 立即无法认证但不注销，重新启用后恢复可用；启用要求成员至少有一把有效 Key。这些工具不能创建管理员，也不能为管理员账号签发 Key。创建成员、分组分配、签发首把 Key 与启用操作在同一事务提交；新 Key 不继承管理权限。
- The Admin Web sidebar shows the running backend version next to the brand name. Administrators can read it from `GET /api/v1/version`, which requires admin sign-in.
- 管理后台侧边栏在品牌名旁显示当前运行的后台版本号；管理员登录后可通过 `GET /api/v1/version` 查询。

### Changed / 变更

- Undeleted member names are now unique (ignoring leading and trailing whitespace) for both administrators and authorized Keys. Creating or renaming a member to an existing name returns `MEMBER_NAME_ALREADY_EXISTS`; no member or Key is created on conflict.
- 未删除成员的名称（忽略首尾空白）现在全局唯一，管理员与获授权 Key 均受约束；创建或改名为已有名称时返回 `MEMBER_NAME_ALREADY_EXISTS`，不会创建成员或 Key。
- Subscription quota queries serve snapshots younger than 5 minutes as is and refresh older accounts from the upstream on demand: Claude subscriptions send one minimal 1-Token inference, and Codex subscriptions read their rate limits without inference. Concurrent queries for the same account share one refresh; after a success the account is not refreshed again for 5 minutes, and after a failure for 1 minute. A query waits at most 15 seconds. When a refresh fails, is cooling down, or times out, the previous snapshot is returned with status `STALE` and the error code in `refreshError`; accounts never checked return `UNKNOWN`. Snapshots older than 24 hours are no longer hidden. Refreshes triggered by a Key are audited as system operations named after that Key.
- 订阅号额度查询中 5 分钟内的快照直接返回，更早的账号按需向上游刷新：Claude 订阅发送一次输出 1 个 Token 的最小推理请求，Codex 订阅只读查询额度、不消耗推理。同一账号的并发查询共享一次刷新；刷新成功后 5 分钟内、失败后 1 分钟内不再访问上游，单次查询最多等待 15 秒。刷新失败、冷却中或等待超时时返回原快照并标为 `STALE`，错误码见 `refreshError`；从未取得额度的账号返回 `UNKNOWN`。不再隐藏超过 24 小时的快照。由 Key 触发的刷新以系统操作记录审计，操作人名称为触发的 Key。
- Manual subscription quota refresh (`POST /api/v1/resources/{id}/refresh-quota`) now also supports Codex subscriptions. It reads quota only, saves any rotated credential, and does not change credential runtime status. `QUOTA_REFRESH_UNSUPPORTED` is now returned only for non-subscription resources.
- 手动刷新订阅额度（`POST /api/v1/resources/{id}/refresh-quota`）新增支持 Codex 订阅：只读取额度并保存上游轮换的凭据，不改变凭据运行状态。`QUOTA_REFRESH_UNSUPPORTED` 现在只对非订阅凭据返回。
- The Admin Web dashboard replaces the current model provider list with service health by provider and credential. Subscription and API Key tags show available, unavailable, or unverified status; hovering over a status dot shows the reason and last check time, and supported credentials can be checked on demand. Long names are truncated with the full name available on hover.
- 管理后台首页将“当前模型服务商”替换为按服务商和凭据展示的“服务健康度”。订阅号和 API Key 标签显示可用、不可用或待验证状态；悬停状态点可查看原因及最近检查时间，支持检测的凭据可按需重新检查。长名称会截断，悬停可查看完整名称。

### Upgrade / 升级

- Database migrations `00059`–`00062` add per-Key authorization columns, associate new usage records with Access Keys, index recent Key usage, and extend audit event and operator types. Historical usage records have no Access Key association. No configuration change is required.
- 数据库迁移 `00059`–`00062` 新增单 Key 授权字段、为新用量记录关联 Access Key、建立最近用量索引，并扩展审计事件和操作人类型；历史用量记录没有 Access Key 关联。无需配置变更。
- Migration `00063` adds a unique index on undeleted member names. If duplicate names exist, the migration fails without changing data and the error message includes a query that lists them; rename the duplicates and restart.
- 迁移 `00063` 为未删除成员名称建立唯一索引。若已存在重名成员，迁移会失败且不修改数据，错误信息附带查询重名成员的 SQL；改名后重新启动即可。
- Migration `00064` merges the per-Key quota and member-management columns into a single `can_manage` admin-access column. Keys that had member-management permission keep admin access; Keys that only had quota viewing become ordinary Keys and must be granted admin access again if needed.
- 迁移 `00064` 将单 Key 的额度查看与成员管理两个授权字段合并为单一的后台管理字段 `can_manage`。原有成员管理授权的 Key 保留后台管理权限；仅有额度查看授权的 Key 变为普通 Key，如有需要请重新授权。
- The Zentrola plugin for Codex and Claude Code must be updated to `0.4.2` or later; earlier versions reject the new `STALE` subscription quota status as invalid data. Restart the client session after updating so that the MCP server reloads.
- Codex 与 Claude Code 的 Zentrola 插件需更新到 `0.4.2` 或更高版本；更早的版本会把新增的订阅号额度状态 `STALE` 当作无效数据。更新后需重开客户端会话，使 MCP 服务重新加载。
- Release bundles no longer include a `VERSION` file. The release version comes from `APP_VERSION` in `.env.example` and is embedded into the backend at build time; `APP_VERSION` in a local `.env` is ignored at runtime and can be removed.
- 发布包不再包含 `VERSION` 文件。发布版本号取自 `.env.example` 的 `APP_VERSION`，在编译时嵌入后台；运行时会忽略本地 `.env` 中的 `APP_VERSION`，可以删除。

## [1.2.2] - 2026-10-20

### Added / 新增

- The Anthropic-compatible gateway provides `GET /anthropic/v1/models`, listing logical models available to the authenticated member. It supports `limit` (1–1000), `before_id`, and `after_id` pagination parameters; without `limit`, it returns all available models.
- Anthropic 兼容网关新增 `GET /anthropic/v1/models`，列出当前成员可用的逻辑模型。支持分页参数 `limit`（1–1000）、`before_id` 和 `after_id`；未传 `limit` 时返回全部可用模型。

### Changed / 变更

- xAI no longer supports model catalog sync. The xAI preset provider is kept, and its models are configured manually.
- xAI 不再支持模型目录同步；xAI 预置服务商保留，模型改为手动配置。

### Fixed / 修复

- Claude Desktop and other clients that discover models through `/anthropic/v1/models` no longer fail the connection test with HTTP 404.
- 修复 Claude 桌面端等通过 `/anthropic/v1/models` 发现模型的客户端在连接测试时返回 HTTP 404 的问题。

## [1.2.1] - 2026-10-20

### Added / 新增

- Anthropic official model catalog sync: model synchronization reads `/v1/models` with an API Key, or with a Claude Code subscription token when no supported API Key is configured. Deprecated models are skipped, and image input support is recorded from the catalog.
- OpenAI model catalog sync with Codex subscriptions: when no API Key is available, model synchronization reads the ChatGPT Codex catalog with a Codex subscription credential. Hidden models are skipped, image input support is recorded, and model names follow the same rules as API Key sync. Expired access tokens are not refreshed during sync and return `SUBSCRIPTION_CREDENTIAL_EXPIRED`.
- Manual quota refresh for Claude subscriptions: the credential list can send one minimal request (1 output token, preferring a Haiku model mapping) and read only the unified rate limits from the response headers. It uses a tiny amount of subscription quota, may start a new 5-hour window, and does not change the credential runtime status. Refreshes are audited as `RESOURCE_QUOTA_REFRESH`.
- `CLAUDE_CODE_VERSION` sets the client version declared by all Claude subscription requests (`User-Agent: claude-cli/<version> (external, cli)`); it defaults to a built-in version when empty, and must use the `x.y.z` format. When the upstream rejects a Claude subscription request, the backend logs the upstream `error.type` and truncated `error.message`.
- Anthropic 官方模型目录同步：优先使用 API Key 读取 `/v1/models`，没有可用 API Key 时使用 Claude Code 订阅 Token；已弃用的模型不会同步，并按目录记录是否支持图片输入。
- OpenAI 模型目录支持 Codex 订阅同步：没有可用 API Key 时，使用 Codex 订阅凭据读取 ChatGPT Codex 模型目录；跳过隐藏模型，记录是否支持图片输入，模型名称与 API Key 同步规则一致。同步时不刷新已过期的访问令牌，并返回 `SUBSCRIPTION_CREDENTIAL_EXPIRED`。
- Claude 订阅手动刷新额度：凭据列表可发送一次最小请求（输出 1 个 Token，优先使用 Haiku 模型映射），只从响应头读取统一限额。会消耗极少量订阅额度，可能开启新的 5 小时窗口，不改变凭据运行状态；刷新记录为审计事件 `RESOURCE_QUOTA_REFRESH`。
- 新增 `CLAUDE_CODE_VERSION`，统一设置所有 Claude 订阅请求声明的客户端版本（`User-Agent: claude-cli/<版本> (external, cli)`）；留空时使用内置默认版本，必须为 `x.y.z` 格式。Claude 订阅请求被上游拒绝时，后端日志会记录上游的 `error.type` 和截断后的 `error.message`。
- `GATEWAY_STREAM_IDLE_TIMEOUT` (default `300s`, `0` disables it) stops an upstream response, including SSE, that sends no data for longer than the configured time; the request is recorded as `UPSTREAM_TIMEOUT`.
- Operation log APIs (`/api/v1/operation-logs` and `/api/v1/applications/{id}/operations`) accept `keyword`, `type`, and `result` filters. The Admin Web searches operation logs on the server and adds operation type and result filters.
- Separate cache write pricing for API Key credentials: model prices accept an optional cache write price per million tokens, usage records store cache write tokens (`cache_creation_input_tokens`), and cost details show cache write tokens, price, and cost. When no cache write price is configured, cache writes are rated at the input price.
- 新增 `GATEWAY_STREAM_IDLE_TIMEOUT`（默认 `300s`，`0` 表示关闭）：上游响应（含 SSE）连续无数据超过该时长即中断，并记录为 `UPSTREAM_TIMEOUT`。
- 操作日志接口（`/api/v1/operation-logs` 与 `/api/v1/applications/{id}/operations`）支持 `keyword`、`type`、`result` 筛选；管理端改为服务端搜索操作日志，并新增操作类型与结果筛选。
- API Key 凭据支持缓存写入单独计价：模型价格可选填缓存写入每百万 Token 单价，用量记录保存缓存写入 Token（`cache_creation_input_tokens`），成本详情展示缓存写入 Token、单价与成本；未配置缓存写入单价时按输入单价核算。

### Changed / 变更

- Claude subscription connection tests now send one minimal request to the selected model instead of reading the usage endpoint. Quota status, reset time, and check time are updated from the unified 5-hour and 7-day rate limits returned in the response. Enabling a provider with a Claude subscription also requires choosing a model mapping.
- Claude subscription quota data is also synced from gateway responses, at most once every 5 minutes per credential unless the quota status or reset time changes. When the quota is exhausted, the gateway stops routing to that credential until the reset time.
- Provider-level model sync skips credentials whose runtime status is `BLOCKED`, so a failing API Key no longer prevents a healthy subscription credential from being used. If every credential is blocked, the previous order (API Key first, then priority) still applies so the real upstream error is returned.
- Claude subscription requests always use the version declared by `CLAUDE_CODE_VERSION` and no longer forward the client's own `User-Agent`.
- Claude 订阅连接测试改为向所选模型发送一次最小请求，不再读取额度接口；额度状态、重置时间和检查时间改为根据响应中的 5 小时、7 天统一限额更新。使用 Claude 订阅启用服务商时需要选择模型映射。
- 网关转发 Claude 订阅请求时也会同步额度：额度状态或重置时间不变时，每个凭据最多每 5 分钟写入一次；额度耗尽后网关在重置前不再路由到该凭据。
- 服务商级模型同步会跳过运行状态为 `BLOCKED` 的凭据，避免失效的 API Key 导致正常的订阅凭据始终用不上；全部凭据都被封禁时，仍按 API Key 优先、再按优先级的顺序选择，以返回上游的真实错误。
- Claude 订阅请求统一使用 `CLAUDE_CODE_VERSION` 声明的版本，不再透传客户端的 `User-Agent`。
- Anthropic usage is recorded with OpenAI semantics: input tokens now include cache writes and cache reads, and cached input tokens are cache reads. Monthly Token quotas therefore count cached prompts. Cache writes are rated at the cache write price, or at the input price when none is configured.
- Streaming OpenAI Chat requests always ask the upstream for usage (`stream_options.include_usage`). If the client did not request it, the extra usage chunk is removed from the response; a stream that ends without usage is recorded as `FAILED` with `UPSTREAM_RESPONSE_INCOMPLETE`.
- Subscription prices whose effective time is earlier than the end of an already billed period can no longer be added, moved, or deleted; the check waits for an in-progress subscription settlement of the same credential, and amount-only changes are still allowed and settled through adjustments. If a price change is saved after a settlement has read the prices, that settlement no longer bills the credential at the old price; the period is recalculated in the next run. Model price changes rejected by billing history return `409 CONFLICT` instead of `503`.
- Model sync no longer overwrites the display name or publisher of an existing model.
- The current-month cost allocation prorates subscription fees by the overlap between the query window and the current billing period, instead of counting the full period fee.
- Codex app-server processes only inherit an allowlist of environment variables, and app-server errors no longer block a subscription permanently.
- Proxy connections are reused per proxy configuration, and per-request proxy logs are written at Debug level. Upstream credentials may be up to 16 KiB.
- The Admin Web shows a UTC marker next to date ranges, shows price effective dates in UTC, and uses the same provider health rules on the home page and the provider page.
- Anthropic 用量改按 OpenAI 口径记录：输入 Token 包含缓存写入与缓存读取，缓存输入 Token 为缓存读取。月度 Token 配额因此会计入缓存提示；缓存写入按缓存写入单价核算，未配置时按输入单价核算。
- OpenAI Chat 流式请求统一向上游请求用量（`stream_options.include_usage`）；客户端未请求时会从响应中剥离额外的用量分片。流结束仍没有用量时记为 `FAILED`（`UPSTREAM_RESPONSE_INCOMPLETE`）。
- 生效时间早于已出账账期结束时间的订阅价格不能再新增、移动或删除，该检查会等待同一凭据进行中的订阅结算完成；只改金额仍然允许，通过调整单结算。结算读取价格后才保存的价格变更不会再让该轮结算按旧价格出账，相应账期在下一轮结算重新计算。被计费历史拒绝的模型价格变更返回 `409 CONFLICT`，不再返回 `503`。
- 模型同步不再覆盖已有模型的显示名称和发布方。
- 当月预计费用分摊按查询窗口与当前账期的重叠时长折算订阅费用，不再计入整期费用。
- Codex app-server 子进程只继承白名单环境变量；app-server 返回的错误不再导致订阅被永久封禁。
- 代理连接按代理配置复用，逐请求的代理日志降为 Debug 级别；上游凭据长度上限放宽到 16 KiB。
- 管理端在日期范围旁标注 UTC，价格生效日期按 UTC 展示，首页与服务商页使用同一套服务商运行状态判定。

### Fixed / 修复

- Gateway requests routed to Claude Code subscription credentials no longer fail with HTTP 429: the gateway prepends the Claude Code system prompt when it is missing (keeping the client's system prompt and `cache_control`), merges the `claude-code-20250219` beta, and applies the same handling to `/v1/messages/count_tokens`. API Key routing is unchanged.
- Claude subscription connection tests no longer fail with HTTP 429: the probe now identifies itself as Claude Code and accepts responses that contain only a signed thinking block.
- Claude subscription OAuth tokens are sent only to `https://api.anthropic.com` by the gateway and connection tests, even when the provider endpoint points to another host.
- Enabling a provider with a Claude subscription rechecks that the tested model mapping is still valid, matching the API Key behavior.
- 网关路由到 Claude Code 订阅凭据的请求不再返回 HTTP 429：缺少 Claude Code 系统提示时，网关会将其插入到最前面（保留客户端原有系统提示和 `cache_control`），合并 `claude-code-20250219` beta，`/v1/messages/count_tokens` 也按相同方式处理。API Key 路由行为不变。
- Claude 订阅连接测试不再返回 HTTP 429：探测请求会声明 Claude Code 身份，并接受只包含带签名思考块的响应。
- 网关和连接测试只会把 Claude 订阅 OAuth Token 发往 `https://api.anthropic.com`，即使服务商端点指向其他主机。
- 使用 Claude 订阅启用服务商时，会与 API Key 一样复核被测试的模型映射仍然有效。
- Anthropic calls that used prompt caching were classified as `INCOMPLETE_TOKENS` and not billed; they are now rated normally. Cross-protocol conversions keep cached Token fields.
- Backfilling an earlier subscription price could create billing periods that overlapped issued charges; settlement and the database now reject overlapping periods.
- Usage rating and API Key settlement no longer rescan all history on every run, a failing record no longer blocks the rest of the run, and billing workers log sanitized error details.
- Responses streams whose final event exceeds 256 KiB, such as image generation results, no longer lose usage or get recorded as failed.
- A client disconnect no longer marks Redis as unavailable or invalidates gateway caches on every instance.
- Concurrent failover in the same session no longer discards a successful upstream response with `503`, and a busy subscription refresh lock no longer cools down a credential that is still valid.
- When converting OpenAI streams to Anthropic, an upstream stream that ends early is reported as an error instead of a normal completion. Non-standard upstream 4xx bodies keep their status code and no longer cool down every candidate credential.
- Codex app-server timeouts are classified as `UPSTREAM_TIMEOUT`, and the whole app-server process tree is stopped. Management probes and reset-credit redemption hold the subscription refresh lock and keep rotated credentials on version conflicts.
- In the Admin Web, lists no longer show stale results after filters change during loading, quota status no longer fails for more than 100 rows, deleted credentials no longer reappear after concurrent reloads, price dates no longer show one day off west of UTC, and CSV export works reliably for long ranges. Missing English error text and full-width punctuation on English pages were fixed.
- A client disconnect during a Codex subscription refresh no longer stops the app-server midway, so a rotated refresh token is no longer lost; refresh failures after the client has gone no longer cool down the credential.
- Redis dial timeouts are no longer mistaken for a client disconnect, so route state and gateway caches stop calling an unreachable Redis for a short time as intended.
- OpenAI Chat and Responses requests routed to an Anthropic endpoint now record cache write tokens, so cache writes are rated at the cache write price instead of the input price. Total input tokens still include cache writes and cache reads.
- After a successful Codex app-server session, the credential file is read only after the app-server has exited, so a token written back on shutdown is no longer missed.
- Gateway request bodies preallocate at most 1 MiB from the declared `Content-Length` and grow as data arrives, so a slow client declaring a size close to `GATEWAY_MAX_BODY_BYTES` no longer reserves the whole buffer up front. The body size limit is unchanged.
- Management subscription probes and reset-credit redemption now take the same Redis subscription refresh lock as the gateway. Previously they held a PostgreSQL lock that the gateway does not use when Redis coordination is configured, so both sides could rotate the same refresh token at once. They wait up to 10 seconds for a gateway refresh to finish and then return `409 CONFLICT`; they return `503` when Redis is unavailable.
- If the reported cache write tokens plus cache read tokens exceed total input, the gateway drops only the cache write count (rated at the input price) instead of failing to save the usage record.
- A gateway request waiting for another instance to finish refreshing an expired subscription credential stops waiting as soon as the client disconnects, instead of polling the lock for up to 10 seconds.
- On Windows, the Codex app-server starts suspended and resumes only after joining the process-tree job, so child processes it spawns right away are also stopped on timeout or cancellation.
- Usage rating reserves up to half of each run for re-rating after price corrections, so a backlog of unrated usage no longer delays corrected costs, and a run that rates exactly the remaining records no longer reports `API_KEY_RATING_FAILED`.
- When an upstream ignores `Accept-Encoding: identity` and returns gzip, the gateway decompresses the response before forwarding it. Usage is now recorded for these responses, and the usage chunk the gateway requested on the client's behalf is removed. Other encodings are still forwarded unchanged.
- When subscription settlement uses up the run timeout, the billing worker skips API Key settlement for that run instead of starting it with an expired context and logging a misleading `API_KEY_BILLING_FAILED`. The `SUBSCRIPTION_BILLING_FAILED` log now includes the counts completed before the failure.
- 使用提示缓存的 Anthropic 调用此前被归为 `INCOMPLETE_TOKENS` 而不计费，现已正常核算；跨协议转换保留缓存 Token 字段。
- 补录更早生效的订阅价格可能生成与已出账单据重叠的账期；结算与数据库现在都会拒绝重叠账期。
- 用量核算和 API Key 结算不再每轮重扫全部历史，单条失败不再阻塞整轮，计费任务日志记录脱敏后的错误详情。
- Responses 流的终止事件超过 256 KiB（如图像生成结果）时，不再丢失用量或被记为失败。
- 客户端断开连接不再被当作 Redis 不可用，也不再导致所有实例的网关缓存失效。
- 同一会话并发故障转移时不再以 `503` 丢弃已成功的上游响应；订阅刷新锁被占用时不再冷却仍然有效的凭据。
- OpenAI 流转换为 Anthropic 时，上游提前结束会返回错误事件，不再伪装成正常完成；非标准格式的上游 4xx 保留原状态码，不再冷却所有候选凭据。
- Codex app-server 超时归类为 `UPSTREAM_TIMEOUT`，并终止整棵进程树；管理端订阅探测与重置卡兑换持有订阅刷新锁，版本冲突时保留轮换后的凭据。
- 管理端修复：加载中切换筛选后列表仍显示旧结果、超过 100 行时额度状态查询失败、并发刷新后已删除的凭据重新出现、西半球时区价格日期差一天、长时间范围 CSV 导出不稳定，以及英文界面缺失错误文案和混用全角标点。
- Codex 订阅刷新期间客户端断开连接不再中途终止 app-server，已轮换的 refresh token 不会因此丢失；客户端已断开后的刷新失败不再冷却该凭据。
- Redis 拨号超时不再被误判为客户端断开，路由状态与网关缓存在 Redis 不可达时会按预期短暂停止访问 Redis。
- 经 OpenAI Chat 或 Responses 协议路由到 Anthropic 端点的请求会记录缓存写入 Token，缓存写入按缓存写入单价核算，不再按输入单价计费；总输入 Token 仍包含缓存写入与缓存读取。
- Codex app-server 会话成功后，等 app-server 退出再读取凭据文件，不再遗漏退出时才写回的 Token。
- 网关按客户端声明的 `Content-Length` 预分配请求体缓冲区时最多分配 1 MiB，之后随数据到达增长；声明接近 `GATEWAY_MAX_BODY_BYTES` 的慢速连接不再立即占用整块内存。请求体大小上限不变。
- 管理端订阅探测与重置卡兑换改为获取与网关相同的 Redis 订阅刷新锁。此前它们持有的 PostgreSQL 锁在配置 Redis 协调后网关并不使用，两侧可能同时轮换同一 refresh token。现在最多等待 10 秒让网关刷新完成，超时返回 `409 CONFLICT`，Redis 不可用时返回 `503`。
- 上游报告的缓存写入与缓存读取之和超过总输入时，网关只放弃缓存写入计数（按输入单价核算），不再导致整条用量记录写入失败。
- 网关请求等待其他实例刷新已过期的订阅凭据时，客户端断开即停止等待，不再继续轮询刷新锁长达 10 秒。
- Windows 下 Codex app-server 以挂起状态启动，加入进程树 Job 后才恢复运行，启动瞬间派生的子进程在超时或取消时同样会被终止。
- 用量核算每轮最多用一半额度处理价格纠错后的重算，未核算用量积压时纠错成本不再被长期推迟；恰好处理完剩余记录的一轮不再报告 `API_KEY_RATING_FAILED`。
- 上游无视 `Accept-Encoding: identity` 返回 gzip 时，网关先解压再转发：这类响应现在能记录用量，网关代客户端开启的 usage chunk 也会被剥离。其他编码仍原样转发。
- 订阅结算耗尽本轮超时后，计费任务本轮不再以已失效的 context 继续 API Key 结算，也不再额外记录误导性的 `API_KEY_BILLING_FAILED`；`SUBSCRIPTION_BILLING_FAILED` 日志同时输出失败前已完成的汇总。

### Database / 数据库

- Added migration `00055` to allow the `RESOURCE_QUOTA_REFRESH` audit event. Rolling it back is refused once quota refresh audit records exist.
- 新增 `00055` 迁移，允许记录 `RESOURCE_QUOTA_REFRESH` 审计事件；已存在额度刷新审计记录时拒绝回滚。
- Added migration `00056` with a price-consistency SQL function and a trigger that rejects partially overlapping subscription charges. Existing overlapping charges are not changed.
- 新增 `00056` 迁移：增加价格一致性 SQL 函数，以及拒绝订阅账期部分重叠的触发器；不修改已存在的重叠单据。
- Added migration `00057` with cache-write Token, price, and cost columns on usage records, model prices, and usage ratings. The new checks on `usage_record` and `usage_rating` are added as `NOT VALID`, so existing rows are not scanned.
- 新增 `00057` 迁移：为用量记录、模型价格和用量核算增加缓存写入 Token、单价与成本字段；`usage_record` 与 `usage_rating` 上的新约束以 `NOT VALID` 方式添加，不扫描历史记录。
- Added migration `00058`, which builds the usage rating scan indexes on `usage_record` and `usage_rating` with `CREATE INDEX CONCURRENTLY` outside a transaction.
- 新增 `00058` 迁移：在事务外以 `CREATE INDEX CONCURRENTLY` 方式为 `usage_record` 与 `usage_rating` 建立用量核算扫描索引。

### Upgrade notes / 升级说明

- No configuration changes are required: `CLAUDE_CODE_VERSION` and `GATEWAY_STREAM_IDLE_TIMEOUT` are optional. Upgrading needs migrations `00055` to `00058`, which are applied at startup when `MIGRATIONS_AUTO_APPLY=true`; otherwise run `zentrola migrate` before starting the new version. Migration `00058` builds indexes on `usage_record` and `usage_rating` concurrently without blocking writes, but it waits for running transactions and takes longer on large tables. If it is interrupted, run the migration again; it rebuilds the leftover indexes.
- Anthropic input Token counts and monthly quota usage increase after the upgrade because cached prompts are now counted. OpenAI-compatible upstreams that reject `stream_options` will fail streaming Chat requests.
- 无需修改现有配置，`CLAUDE_CODE_VERSION` 与 `GATEWAY_STREAM_IDLE_TIMEOUT` 均为可选项。升级时需执行迁移 `00055` 至 `00058`：`MIGRATIONS_AUTO_APPLY=true` 时 Backend 启动会自动执行，否则请在启动新版本前运行 `zentrola migrate`。`00058` 在 `usage_record` 与 `usage_rating` 上并发建索引，不阻塞写入，但会等待正在运行的事务结束，数据量大时耗时较长；执行中断后重新执行迁移即可，会重建遗留的索引。
- 升级后 Anthropic 输入 Token 与月度配额用量会因计入缓存提示而增加；不支持 `stream_options` 的 OpenAI 兼容上游会导致 Chat 流式请求失败。

## [1.2.0] - 2026-10-13

### Added / 新增

- Provider priority and failover: each model uses providers in configured priority order, with lower numbers taking precedence. If the current provider is unavailable, requests try the next available provider.
- Session-level account distribution: within the selected provider, available subscription accounts take precedence. If none are available, requests use an API Key. New sessions are distributed across multiple subscription accounts, and later requests in the same session keep using the selected account. If that account is deleted or becomes unavailable, a request that is safe to retry can switch to another available account; the session binding updates after a successful response.
- 服务商优先级与故障切换：按模型配置服务商的使用顺序，优先级数字越小越先使用；当前服务商不可用时，自动尝试下一个可用服务商。
- 会话级账号分流：在选中的服务商内，优先使用可用订阅账号；没有可用订阅账号时使用 API Key 兜底。多个新会话会在订阅账号之间分流，同一会话继续使用已选账号。已选账号被删除或不可用时，允许安全重试的请求可切换到其他可用账号；新账号成功响应后才更新会话绑定。

## [1.1.0] - 2026-10-08

### Added / 新增

- Added application principals, App Key lifecycle management, Group membership, usage attribution, and administrative audit records for service-to-service model access.
- Added effective-dated credential pricing: per-million-token input, cached-input, and output prices for API keys, plus recurring period fees for personal subscriptions.
- Added automated personal-subscription allocation and API-key usage rating, with correction records when effective prices or subscription fees change.
- Added configurable background workers for billing-period settlement and asynchronous API-key usage rating, coordinated across Backend instances through Redis locks.
- Added a cost overview for the current month, cost allocation by user and application, token-usage rankings, and billing details with filters, CSV export, and per-call cost breakdowns.
- Added independent monthly Token quotas for users, applications, and Groups. The Admin Web shows used and remaining Tokens; quota progress changes from blue to amber at 50% and to red at 80%, while requests are rejected when any applicable quota reaches 100%.
- Added audited quota adjustments, including adding quota, removing a quota limit without deleting usage history, common amount presets, and optional adjustment reasons.
- Added a provider activation flow that lets administrators choose a credential and, where applicable, a protocol and model mapping, then enables the provider only after a successful connection test.
- Added `expiry=all|unexpired` filtering to user and application key APIs and list controls; the Admin Web shows valid keys by default.
- 新增应用主体、App Key 生命周期、Group 归属、用量归属和管理操作审计，支持应用以独立身份调用模型。
- 新增带生效时间的凭证价格历史：API Key 支持输入、缓存输入和输出的每百万 Token 单价，个人订阅支持周期费用。
- 新增个人订阅费用自动分摊和 API Key 用量核算；价格或订阅费用变更后可生成差额调整记录。
- 新增可配置的账期结算和 API Key 异步核算后台任务，通过 Redis 锁协调多个 Backend 实例。
- 新增默认展示当月的成本概览、按用户和应用划分的费用分摊、Token 用量排行，以及支持筛选、CSV 导出和单次调用成本拆解的计费明细。
- 新增用户、应用和 Group 相互独立的月度 Token 配额。管理端展示已用量和剩余量，进度条在 50% 时由蓝色变为橙色、80% 时变为红色；任一适用配额达到 100% 后拒绝请求。
- 新增带审计记录的配额调整，支持增加额度、保留历史用量并取消额度限制、常用额度快捷值和选填调整原因。
- 新增服务商启用前的连接选择与验证流程，可指定凭证及适用的协议、模型映射，测试成功后才启用服务商。
- 用户和应用密钥接口及列表新增 `expiry=all|unexpired` 筛选；管理端默认展示有效密钥。

### Changed / 变更

- Updated usage and cost analytics to include applications alongside users, models, providers, credentials, and Groups.
- Unified row actions in user, application, Group, model, and provider tables under a vertical-more menu, with consistent fixed-column hover behavior and responsive column widths.
- Changed Docker Compose images from the pinned `1.0.1` tag to `latest`.
- Simplified billing-detail filters to date range, caller, model, and billing type; added user and application name suggestions and moved search actions beside the filters.
- Distinguished personal-subscription allocation from per-token billing in billing details, removed redundant summary cards, and simplified the detail title and layout.
- Localized principal types, protocols, call statuses, billing types, and rating results in cost CSV exports according to the Admin Web language. Requests without a supported `Accept-Language` retain raw enum codes.
- Hid the dashboard's current-model-provider section when empty, while keeping an error and retry action visible if loading fails.
- Kept actions visible at the bottom of common dialogs.
- Removed the Dockerfile's dependency on a remote syntax image.
- 用量与成本分析增加应用维度，并继续支持用户、模型、服务商、凭证和 Group 等维度。
- 用户、应用、Group、模型和服务商列表统一使用竖向更多操作菜单，并统一固定列悬停样式和响应式列宽。
- Docker Compose 镜像由固定的 `1.0.1` 标签调整为 `latest`。
- 计费明细筛选精简为日期范围、调用方、模型和计费方式；用户与应用支持名称联想选择，查询操作移至筛选项旁。
- 计费明细区分个人订阅分摊与按 Token 调用计费，移除重复的汇总卡片，并精简详情标题和布局。
- 成本 CSV 根据管理端语言格式化主体类型、协议、调用状态、计费方式和计费处理结果；未指定受支持语言时保留原始枚举值。
- 仪表盘无当前模型服务商时隐藏区块；加载失败时仍显示错误和重试入口。
- 常用弹窗的操作按钮固定在底部。
- 移除 Dockerfile 对远程语法镜像的依赖。

### Fixed / 修复

- Prevented row-action popovers from expanding table overflow, limited the interface to one open row menu at a time, and removed unnecessary horizontal scrolling from user and application lists at common desktop widths.
- Fixed current-month subscription costs and estimated allocation so configured active subscription fees are visible before final period settlement.
- Aligned key-dialog content widths and action columns, displayed `-` for unavailable key actions, refreshed valid-key lists when a key expires, and omitted empty codes from usage rankings.
- Made key revocation set the expiry to the revocation time and aligned historical revoked-key expiry values through database migrations.
- 修复行操作浮层撑开表格滚动区域的问题，同一时间仅允许展开一个行菜单，并消除用户和应用列表在常见桌面宽度下不必要的横向滚动。
- 修复当月订阅费用及预计分摊展示，使已配置且生效的订阅费用在账期最终结算前也能进入成本概览。
- 修正密钥弹窗内容宽度和操作列对齐，无可用操作时显示 `-`；密钥在弹窗打开期间过期时刷新有效列表；用量排行不再显示空编码占位符。
- 撤销密钥时将到期时间设为撤销时间，并通过数据库迁移修正历史撤销记录。

### Database / 数据库

- Added migrations `00044` through `00051` for application principals, credential price histories, billing documents and API-key usage ratings, monthly Token quotas, removable quota limits, and transactional quota totals with call-time Group attribution.
- Added migrations `00052` and `00053` to align revoked-key expiry with its revocation time, including historical records with a pre-existing expiry.
- 新增 `00044` 至 `00051` 迁移，用于应用主体、凭证价格历史、成本单据与 API Key 用量核算、月度 Token 配额、取消配额限制，以及调用时 Group 归属和事务内累计用量。
- 新增 `00052` 和 `00053` 迁移，使撤销密钥的到期时间与撤销时间一致，包括原本设置过到期时间的历史记录。

## [1.0.1] - 2026-10-04

### Changed / 变更

- Refined backend module boundaries, input validation, error diagnostics, and release quality checks.
- Improved proxy failure diagnostics while keeping credentials and other secrets out of logs.
- 优化后台模块边界、参数校验、错误诊断和发布质量检查。
- 改进代理故障诊断，同时避免在日志中输出凭据等敏感信息。

### Fixed / 修复

- Prevented concurrent resource-state writes and subscription credential refreshes from overwriting newer changes.
- Fixed the missing connection-test protocol label and a `ResizeObserver` error during rapid page navigation.
- 修复并发资源状态写回及订阅凭据刷新覆盖较新修改的问题。
- 修复连接测试结果中的协议文案缺失，以及快速切换页面时的 `ResizeObserver` 异常。

### Database / 数据库

- Added migration `00043_provider_credential_version.sql` for credential version checks.
- 新增 `00043_provider_credential_version.sql`，用于凭据版本校验。

## [1.0.0] - 2026-10-01

### Added / 新增

- Model-governance MVP with administrator, member, Group, provider, logical-model, credential, Virtual Key, usage, and operation-log management.
- OpenAI- and Anthropic-compatible gateways with protocol conversion, streaming, tool calls, and provider failover.
- Chinese and English Admin Web, standalone release bundles, and Docker Compose deployment.
- 模型治理 MVP，包括管理员、成员、分组、服务商、逻辑模型、凭据、Virtual Key、用量和操作日志管理。
- 支持协议转换、流式响应、工具调用和服务商故障切换的 OpenAI/Anthropic 兼容网关。
- 中英文管理界面、独立发布包和 Docker Compose 部署方式。

[1.7.4]: https://github.com/zentrola/zentrola/releases/tag/v1.7.4
[1.7.3]: https://github.com/zentrola/zentrola/releases/tag/v1.7.3
[1.7.2]: https://github.com/zentrola/zentrola/releases/tag/v1.7.2
[1.7.1]: https://github.com/zentrola/zentrola/releases/tag/v1.7.1
[1.7.0]: https://github.com/zentrola/zentrola/releases/tag/v1.7.0
[1.6.2]: https://github.com/zentrola/zentrola/releases/tag/v1.6.2
[1.6.1]: https://github.com/zentrola/zentrola/releases/tag/v1.6.1
[1.6.0]: https://github.com/zentrola/zentrola/releases/tag/v1.6.0
[1.5.2]: https://github.com/zentrola/zentrola/releases/tag/v1.5.2
[1.5.1]: https://github.com/zentrola/zentrola/releases/tag/v1.5.1
[1.5.0]: https://github.com/zentrola/zentrola/releases/tag/v1.5.0
[1.4.1]: https://github.com/zentrola/zentrola/releases/tag/v1.4.1
[1.4.0]: https://github.com/zentrola/zentrola/releases/tag/v1.4.0
[1.3.4]: https://github.com/zentrola/zentrola/releases/tag/v1.3.4
[1.3.3]: https://github.com/zentrola/zentrola/releases/tag/v1.3.3
[1.3.2]: https://github.com/zentrola/zentrola/releases/tag/v1.3.2
[1.3.1]: https://github.com/zentrola/zentrola/releases/tag/v1.3.1
[1.3.0]: https://github.com/zentrola/zentrola/releases/tag/v1.3.0
[1.2.2]: https://github.com/zentrola/zentrola/releases/tag/v1.2.2
[1.2.1]: https://github.com/zentrola/zentrola/releases/tag/v1.2.1
[1.2.0]: https://github.com/zentrola/zentrola/releases/tag/v1.2.0
[1.1.0]: https://github.com/zentrola/zentrola/releases/tag/v1.1.0
[1.0.1]: https://github.com/zentrola/zentrola/releases/tag/v1.0.1
[1.0.0]: https://github.com/zentrola/zentrola/releases/tag/v1.0.0
