# 仓库指南

## 项目结构与模块组织

Zentrola 由 Go 后端和 Vue 管理界面组成。程序入口位于 `cmd/server` 和 `cmd/web`。后端按层组织在 `internal/` 下：`domain` 存放核心类型，`application` 存放用例，`infrastructure` 包含 PostgreSQL 与上游服务适配器，`transport/http` 负责 HTTP 处理与路由。数据库迁移、手写查询和 sqlc 生成代码分别位于 `internal/infrastructure/postgres/{migrations,queries,dbgen}`。Vue 3/TypeScript 源码位于 `web/src`，路由页面放在 `pages/`，共享组件放在 `components/`，Playwright 测试位于 `web/tests`。运维脚本统一放在 `scripts/`。

## 构建、测试与开发命令

- `go run ./cmd/server`：启动本地 API，默认监听 9527 端口。
- `go test ./...`：运行 Go 测试；PostgreSQL 集成测试需设置 `ZENTROLA_INTEGRATION=1`。
- `go build ./cmd/server ./cmd/web`：编译两个 Go 程序。
- `golangci-lint run`：运行 Go 静态检查，配置见 `.golangci.yml`；固定使用 golangci-lint 2.16.0，本机用 `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0` 安装。`golangci-lint fmt` 按 `gci` 规则整理 import 分组。
- `sqlc generate`：在迁移或查询变更后重新生成 `dbgen`；固定使用 sqlc 1.30.0。
- `pwsh scripts/Generate-ApiDocs.ps1`：新增或修改接口及其 Swaggo 注释后重新生成 `internal/transport/http/apidocs/swagger.json`；`swagger_test` 会拒绝缺少文档的路由，不要手动修改该文件。
- `cd web && npm ci`：按 lockfile 安装依赖；要求 Node 22.18+，推荐 Node 24 LTS。
- `cd web && npm run dev`：在 9528 端口启动 Vite，并将 `/api` 代理到后端。
- `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/Dev.ps1 start|stop|restart|status`：在 Windows 上后台启停本地 Backend 与 Admin Web，日志位于 `.cache/dev/`；不管理 PostgreSQL 和 Redis。
- `cd web && npm run build`：执行类型检查并生成 `web/dist`。
- `cd web && npm test`：运行使用模拟 API 的 Playwright 测试。

## 编码风格与命名约定

Go 代码必须经过 `gofmt` 与 `golangci-lint run`；包名使用简短的小写单词，导出标识符使用 PascalCase，测试以 `*_test.go` 命名并与实现放在同一包中。保持依赖方向：transport 调用 application 服务，domain 不得依赖 infrastructure——这条由 `.golangci.yml` 的 `depguard` 规则强制，新增跨层 import 会在 CI 失败。import 按标准库、第三方、`github.com/zentrola/zentrola` 三段分组。确属有意为之的告警用 `//nolint:<linter> // <原因>` 标注，不要整文件或整目录关闭检查。不要手动修改 `dbgen`。前端遵循 `.prettierrc.json`：不使用分号、使用单引号、每行最多 100 字符并保留尾随逗号。Vue 组件使用 PascalCase（如 `MemberKeys.vue`），TypeScript 工具函数使用 camelCase。

### 前端本地化占位符

界面字段没有记录或没有可展示的值时，无论中文还是英文界面，都必须统一使用半角连字符 `-` 作为占位符。新增或修改页面、组件、国际化文案及相关测试时都必须遵循此规则，不得使用全角破折号 `—` 表示空值。

### 时间与时区

所有后端接口的日期时间参数与响应字段必须统一使用 UTC RFC 3339 格式，并以 `Z` 表示 UTC（例如 `2026-09-15T03:20:00Z`）；客户端不得传入本地时间或其他时区偏移。服务端生成业务时间必须使用 `time.Now().UTC()`，接收、计算、持久化及返回 `time.Time` 前必须确保其为 UTC；PostgreSQL 时间字段统一使用 `TIMESTAMPTZ`。禁止依据服务器本地时区计算日期边界或格式化接口响应，本地化展示只能在客户端展示层处理。仅用于耗时、超时和 Unix 时间戳计算的时间值不受格式约束；面向人工阅读的本地时间日志必须显式包含时区偏移，不能输出无时区信息的本地时间。

## 测试规范

验证逻辑和服务行为应编写聚焦的 Go 表驱动测试。Playwright 文件命名为 `*.spec.ts`，默认浏览器测试必须使用模拟 API。提交前运行 `go test ./...`、`npm run build` 和 `npm test`；改动存储层、迁移或事务时还要运行 `ZENTROLA_INTEGRATION=1 go test ./internal/infrastructure/postgres/`，它读取根目录 `.env` 的 PostgreSQL 配置（进程环境变量优先）并在随机 schema 中执行；数据库必须提供 pgvector 与 pg_bigm，可用 `docker/postgres` 构建的镜像，测试会把扩展安装到 `public`。不得将真实服务凭据写入测试数据、截图或日志。

### 基准测试与性能分析

基准测试放在 `*_bench_test.go`，与被测代码同包，只覆盖不依赖数据库和网络的纯 CPU 路径（当前是协议转换 `internal/application/gateway` 与切块 `internal/domain/knowledge`）。一律用 `for b.Loop()` 而不是 `for i := 0; i < b.N; i++`，并调用 `b.ReportAllocs()`；输入规模用子测试分档（如 `turns=1/8/32`），以便看出耗时随输入增长的趋势。

- `go test -run '^$' -bench . -benchmem ./internal/application/gateway/`：只跑基准，不跑普通测试。
- 比较改动前后用 `benchstat`：两次分别 `-count=10` 输出到文件，再 `benchstat old.txt new.txt`；单次运行的波动不足以判断快慢。
- CI 不跑基准（跑一次的数字在共享 runner 上没有可比性），它们只用于本机对照。

线上或本地排查实际瓶颈用 pprof：设 `PPROF_ADDR=127.0.0.1:6060` 启动服务后，`go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=30` 看 CPU，`.../heap` 看堆，`.../goroutine?debug=2` 看 goroutine 堆积。该端点只接受回环地址，详见「安全与配置」。

### 在本机复现 CI

本机通过而 CI 失败时，用 `git archive` 把要复现的提交导出到仓库外的临时目录，在 Docker 容器里按 CI 的环境运行，排查流程见 `ci-failure-guide`。Windows 的 Git Bash 里在命令前加 `MSYS_NO_PATHCONV=1`，挂载路径用 `cygpath -w` 转换。

- 后端竞态检测：用 `golang` 官方镜像、设 `GOTOOLCHAIN` 为 `go.mod` 里的版本，并以普通用户运行（`useradd -m -u 1001 runner` 后 `su runner -c ...`）。root 或 Windows 下运行时，部分数据竞争不会出现。
- 前端测试：用 `ubuntu:24.04` 镜像，从 nodejs.org 下载 Node 24，设 `CI=true`，依次执行 `npm ci`、`npm run format:check`、`npm run build`、`npx playwright install --with-deps chromium`、`npm test`。导出时要带上仓库根目录的 `VERSION`，Vite 配置会读取它。不要用 `node` 官方镜像代替：它基于 Debian，中文字体和 GitHub runner 不同，布局类测试的结果对不上。

`layout.spec.ts` 中的“列表表格在 1440 宽窗口下不横向滚动”对系统字体敏感。CI 使用的文泉驿字体比本机字体宽，计费明细表曾因此超出 2px。给列表加列或调宽列时，要给 1440 宽下的可用宽度留出余量，并在上面的 Ubuntu 容器里跑一遍这条测试，不能只看本机结果。

## Commit 与 Pull Request 规范

近期 commit 使用简洁、祈使语气的中文摘要，不添加类型前缀，例如 `完善命令行进程管理`。每个 commit 只包含一项完整变更。Pull Request 应说明行为及配置变化、列出验证命令、关联 issue，并为可见的 UI 变更附截图。明确标注数据库迁移、生成文件、兼容性风险和必要的环境配置更新。

## 安全与配置

从合适的 `.env.*.example` 复制本地配置；禁止提交 `.env`、凭据、JWT 或测试产物。不要通过 `VITE_*` 暴露秘密。数据库破坏性命令及 `docker compose down -v` 属于不可逆操作，仅在意图明确时执行。

`PPROF_ADDR` 默认为空即关闭。pprof 端点会导出堆内存内容、goroutine 栈和命令行参数，其中可能含 Key、Token 与上游凭据，因此配置校验只接受回环地址（`127.0.0.1`、`[::1]`、`localhost`），填 `:6060`、`0.0.0.0:6060` 或任何可路由地址都会导致启动失败；它也不会挂到主 HTTP 端口上。生产环境按需临时开启、排查完关闭，不要写进长期配置，也不要用端口转发把它暴露出去。
