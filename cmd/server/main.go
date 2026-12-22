package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/zentrola/zentrola"
	billingapp "github.com/zentrola/zentrola/internal/application/billing"
	"github.com/zentrola/zentrola/internal/application/gateway"
	"github.com/zentrola/zentrola/internal/application/health"
	knowledgeapp "github.com/zentrola/zentrola/internal/application/knowledge"
	"github.com/zentrola/zentrola/internal/application/management"
	quotaapp "github.com/zentrola/zentrola/internal/application/quota"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	usageapp "github.com/zentrola/zentrola/internal/application/usage"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/anthropic"
	"github.com/zentrola/zentrola/internal/infrastructure/anthropicclaude"
	"github.com/zentrola/zentrola/internal/infrastructure/config"
	localfiles "github.com/zentrola/zentrola/internal/infrastructure/filestore/local"
	"github.com/zentrola/zentrola/internal/infrastructure/gatewaycache"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/logging"
	"github.com/zentrola/zentrola/internal/infrastructure/modelcatalog"
	"github.com/zentrola/zentrola/internal/infrastructure/openai"
	"github.com/zentrola/zentrola/internal/infrastructure/openaicodex"
	"github.com/zentrola/zentrola/internal/infrastructure/pdftext"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres"
	"github.com/zentrola/zentrola/internal/infrastructure/provider"
	"github.com/zentrola/zentrola/internal/infrastructure/redisstate"
	cryptosec "github.com/zentrola/zentrola/internal/infrastructure/security"
	"github.com/zentrola/zentrola/internal/infrastructure/telemetry"
	httptransport "github.com/zentrola/zentrola/internal/transport/http"
)

// @title Zentrola API
// @version 1.0
// @description 企业 AI Coding 能力治理平台。管理接口先登录获取 data.token，再在 Authorize 中填写 AdminBearer（Bearer + 空格 + Token）。Gateway 使用成员 Access Key，与管理员 Token 分开。JSON 中的业务 ID 使用字符串。
// @BasePath /
// @securityDefinitions.apikey AdminBearer
// @in header
// @name Authorization
// @description 管理员登录返回的 Token，填写：Bearer <token>。
// @securityDefinitions.apikey GatewayBearer
// @in header
// @name Authorization
// @description 成员 Access Key，填写：Bearer <access-key>。可用于 OpenAI 或 Anthropic 接口。
// @securityDefinitions.apikey GatewayKey
// @in header
// @name x-api-key
// @description 成员 Access Key 原文，仅用于 Anthropic 接口；不要同时发送 Authorization。
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		// run 的错误只包含安全诊断，不输出原始数据库错误或配置对象。
		slog.Error("zentrola stopped", "error", err.Error())
		// 后台子进程会关闭控制台日志，并把常规日志写入配置的日志文件。
		// run 返回时文件 writer 已经 flush/close，因此最终错误额外写到 stderr，
		// 由进程管理器保存到 run/server.log，避免致命错误丢失。
		if os.Getenv("ZENTROLA_BACKGROUND_CHILD") == "1" {
			_, _ = fmt.Fprintln(os.Stderr, "zentrola stopped:", err)
		}
		os.Exit(1)
	}
}

func run(args []string, output io.Writer) (runErr error) {
	command, err := parseCommand(args)
	if err != nil {
		return err
	}
	if command.help {
		return writeHelp(output, command.name)
	}
	mode := command.name
	runtimePath, err := executableRuntimeDir()
	if err != nil {
		return err
	}
	if mode == "stop" || mode == "status" || mode == "restart" || mode == "start" {
		return manageProcess(command, runtimePath, output)
	}
	if mode == "healthcheck" && !command.configProvided {
		addr, found, err := currentManagedAddress(runtimePath)
		if err != nil {
			return err
		}
		if found {
			return healthcheck(addr, output)
		}
	}
	var selection configSelection
	child := mode == "serve" && os.Getenv("ZENTROLA_BACKGROUND_CHILD") == "1"
	if child {
		selection = configSelection{path: os.Getenv("ZENTROLA_CHILD_CONFIG"), pinned: os.Getenv("ZENTROLA_CHILD_PINNED") == "1"}
		if !filepath.IsAbs(selection.path) {
			return errors.New("invalid background server config path")
		}
		if selection.pinned {
			err = requireConfigFile(selection.path)
		}
	} else {
		selection, err = selectConfig(command)
	}
	if err != nil {
		return err
	}
	if child {
		return managedChild(command, selection, runtimePath, output)
	}
	if mode == "healthcheck" {
		addr := os.Getenv("HTTP_ADDR")
		if selection.pinned {
			addr, err = config.LoadHealthcheckAddress(selection.path)
			if err != nil {
				return err
			}
		}
		if err := healthcheck(addr, output); err != nil {
			return fmt.Errorf("health check failed: %w", err)
		}
		return nil
	}
	cfg, err := loadCommandConfig(selection.path)
	if err != nil {
		return err
	}
	if err := applyPort(&cfg, command.port); err != nil {
		return err
	}
	return runService(command, selection, cfg, nil, output)
}

func runService(command commandOptions, selection configSelection, cfg config.Config, managed *managedProcess, output io.Writer) (runErr error) {
	mode := command.name
	// 显式指定配置后，配置中的相对运行路径必须稳定。
	if selection.pinned {
		previous, err := os.Getwd()
		if err != nil {
			return errors.New("cannot read the current working directory")
		}
		if err := os.Chdir(filepath.Dir(selection.path)); err != nil {
			return errors.New("cannot enter the config file directory")
		}
		//nolint:errcheck // 恢复工作目录，失败时进程已在退出路径上
		defer os.Chdir(previous)
	}
	var master *cryptosec.MasterKey
	if mode == "serve" || mode == "start" {
		loadedMaster, err := cryptosec.LoadMasterKey(cfg.Security.MasterKey)
		if err != nil {
			return err
		}
		master = loadedMaster
	}
	var logFile, errorLogFile *logging.AsyncWriter
	if cfg.LogFilePath != "" {
		opened, errorOpened, openErr := logging.OpenRotatingFiles(
			cfg.LogFilePath, cfg.LogFileMaxSizeMB, cfg.LogFileMaxBackups, cfg.LogFileRetentionDays,
		)
		if openErr != nil {
			if errors.Is(openErr, logging.ErrFileInUse) {
				return errors.New("log directory is already in use by another process")
			}
			return errors.New("cannot open log directory")
		}
		logFile = logging.NewAsyncWriter(opened, os.Stderr, 4096)
		errorLogFile = logging.NewAsyncWriter(errorOpened, os.Stderr, 1024)
		defer func() {
			flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := errors.Join(errorLogFile.Close(flush), logFile.Close(flush)); err != nil {
				runErr = errors.Join(runErr, errors.New("cannot flush log file"))
			}
		}()
	}
	var console io.Writer = os.Stdout
	// 内置后台模式已经把 stdout/stderr 重定向到 run/server.log；启用应用日志文件时
	// 关闭常规控制台副本，避免同一条日志写入两个文件。
	if managed != nil && logFile != nil {
		console = nil
	}
	consoleColor := "auto"
	if managed != nil {
		// 内置后台进程的 stdout 是日志文件，不能写入 ANSI 颜色码。
		consoleColor = "never"
	}
	logger := logging.NewWithOptions(logging.Options{
		Console:       console,
		ConsoleFormat: "pretty",
		Color:         consoleColor,
		File:          logFile,
		ErrorFile:     errorLogFile,
		ErrorOutput:   os.Stderr,
		Level:         cfg.LogLevel,
		AddSource:     true,
	})
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tracerProvider := telemetry.Setup()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := telemetry.Shutdown(shutdown, tracerProvider); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot shut down telemetry"))
		}
	}()
	if managed != nil {
		cancelWatch := context.AfterFunc(managed.ctx, stop)
		defer cancelWatch()
	}
	// 先占用端口，避免端口冲突时已经迁移数据库或触碰资源凭证。
	var listener net.Listener
	if mode == "serve" || mode == "start" {
		var err error
		listener, err = net.Listen("tcp", cfg.HTTPAddr)
		if err != nil {
			return errors.New("cannot listen on HTTP_ADDR; port may already be in use")
		}
		defer listener.Close()
	}
	startup, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	pool, err := postgres.Open(startup, cfg.Postgres, logger)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.AutoMigrate || mode == "migrate" {
		if err := postgres.Migrate(startup, pool); err != nil {
			return err
		}
		logger.Info("database migrations complete")
	}
	if mode == "migrate" {
		return nil
	}
	ids := idgen.New(pool)
	if mode == "password" {
		passwords, err := cryptosec.NewPasswords(12)
		if err != nil {
			return err
		}
		reset := appsec.NewPasswordReset(postgres.NewSecurityStore(pool, ids, logger), passwords)
		return resetPassword(startup, output, command.username, reset.Reset)
	}
	// 知识库原件目录在启动时自检：不可写时直接退出，避免上传时才发现挂载或权限问题。
	knowledgeFiles, err := localfiles.New(cfg.Knowledge.FileDir)
	if err != nil {
		return err
	}
	if err := knowledgeFiles.Check(startup); err != nil {
		return fmt.Errorf("knowledge file directory is not writable; check the KNOWLEDGE_FILE_DIR mount and permissions: %w", err)
	}
	logger.Info("knowledge file storage ready", "storage_driver", cfg.Knowledge.StorageDriver, "file_dir", knowledgeFiles.Root())
	credentials, err := cryptosec.NewCredentials(master)
	if err != nil {
		return err
	}
	tokens, err := cryptosec.NewJWT(cfg.Security.JWTSecret)
	if err != nil {
		return err
	}
	if err := tokens.ValidateIndependentMaster(master); err != nil {
		return err
	}
	passwords, err := cryptosec.NewPasswords(12)
	if err != nil {
		return err
	}
	securityStore := postgres.NewSecurityStore(pool, ids, logger)
	adminService := appsec.NewAdmin(securityStore, passwords, tokens, admin.LoginPolicy{MaxFailures: cfg.Security.MaxLoginFailures, LockDuration: cfg.Security.LoginLockDuration})
	setup, err := adminService.SetupStatus(startup)
	if err != nil {
		return err
	}
	if setup.Required {
		logger.Info("administrator setup required; open the management page to create the first administrator")
	}
	if err := securityStore.ValidateCredentials(startup, credentials); err != nil {
		return err
	}
	gatewayCache := gatewaycache.New(gatewaycache.Config{
		Host: cfg.Redis.Host, Port: cfg.Redis.Port, Database: cfg.Redis.Database, Password: cfg.Redis.Password,
		Namespace: gatewaycache.Namespace(cfg.Environment), GenerationNamespace: gatewaycache.BaseNamespace(cfg.Environment),
		IdentityTTL: cfg.Gateway.IdentityCacheTTL, RouteTTL: cfg.Gateway.RouteCacheTTL,
		Logger: logger,
	})
	defer func() {
		if err := gatewayCache.Close(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	cacheProbe, cacheProbeCancel := context.WithTimeout(startup, time.Second)
	if err := gatewayCache.Ping(cacheProbe); err != nil {
		logger.Warn("Gateway Redis cache unavailable; requests will use PostgreSQL", "error_code", "REDIS_UNAVAILABLE")
	}
	// 启动时递增稳定 generation，避免上次进程在失效失败后退出而遗留可见旧缓存。
	gatewayCache.Clear(cacheProbe, "application_startup")
	cacheProbeCancel()
	keyService := appsec.NewKeys(gatewaycache.NewKeyStore(securityStore, gatewayCache, logger), ids)
	connectionTester := anthropic.NewConnectionTester(logger)
	connectionTester.UseClaudeCodeVersion(cfg.Gateway.ClaudeCodeVersion)
	codexSubscription := openaicodex.New(
		cfg.Gateway.CodexExecutable,
		openaicodex.WithRefreshAhead(cfg.Gateway.SubscriptionRefreshAhead),
		openaicodex.WithLogger(logger),
	)
	claudeSubscription := anthropicclaude.New()
	anthropicClient := anthropic.NewGatewayClient(cfg.Gateway.HeaderTimeout, logger)
	anthropicClient.UseClaudeCodeVersion(cfg.Gateway.ClaudeCodeVersion)
	anthropicClient.UseStreamIdleTimeout(cfg.Gateway.StreamIdleTimeout)
	defer anthropicClient.CloseIdleConnections()
	openaiClient := openai.NewGatewayClient(cfg.Gateway.HeaderTimeout, logger)
	openaiClient.UseStreamIdleTimeout(cfg.Gateway.StreamIdleTimeout)
	defer openaiClient.CloseIdleConnections()
	compatibleUpstream := gateway.NewCompatibleUpstream(anthropicClient, openaiClient)
	routeState := redisstate.New(cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.Database, cfg.Redis.Password)
	defer func() {
		if err := routeState.Close(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	redisProbe, redisProbeCancel := context.WithTimeout(startup, time.Second)
	if err := routeState.Ping(redisProbe); err != nil {
		logger.Warn("route state Redis unavailable; cooldown state will fail open", "error_code", "REDIS_UNAVAILABLE")
	}
	redisProbeCancel()
	postgresManagementStore := postgres.NewManagementStore(pool, ids, logger)
	managementStore := gatewaycache.NewManagementStore(postgresManagementStore, gatewayCache, logger)
	modelDiscoverer := modelcatalog.NewDiscoverer(logger)
	modelDiscoverer.UseCodexClientVersion(startup, cfg.Gateway.CodexClientVersion)
	managementService := management.New(
		managementStore, ids, credentials, connectionTester,
		management.WithModelDiscoverer(modelDiscoverer),
		management.WithProxyTester(provider.NewProxyTester(logger)),
		management.WithSubscriptionAdapter(codexSubscription),
		management.WithSubscriptionAdapter(claudeSubscription),
		management.WithPriceStore(postgresManagementStore),
		// 与网关共用 Redis 订阅刷新锁：网关注入协调器后只持有这把锁。
		management.WithSubscriptionRefreshCoordinator(routeState),
	)
	quotaService := quotaapp.New(postgres.NewQuotaStore(pool, logger), logger)
	gatewayStore := gatewaycache.NewGatewayStore(postgres.NewGatewayStore(pool, logger), gatewayCache, logger)
	anthropicClient.ObserveSubscriptionResponses(anthropicclaude.NewQuotaObserver(gatewayStore, logger))
	// 用量写入器先于网关服务创建：知识库内部向量化由网关服务直接提交用量；
	// 它的 defer 也因此更晚执行，关闭时能写完其他组件提交的用量。
	usageStore := postgres.NewUsageStore(pool, logger)
	usageWriter, err := usageapp.NewWriter(usageStore, logger, usageapp.Options{QueueSize: cfg.Usage.QueueSize, BatchSize: cfg.Usage.BatchSize, FlushInterval: cfg.Usage.FlushInterval, WriteTimeout: cfg.Usage.WriteTimeout})
	if err != nil {
		return err
	}
	defer func() {
		flush, done := context.WithTimeout(context.Background(), cfg.Usage.ShutdownTimeout)
		defer done()
		if err := usageWriter.Close(flush); err != nil {
			runErr = errors.Join(runErr, err)
		}
		m := usageWriter.Metrics()
		logger.Info("usage writer stopped", "persisted", m.Persisted, "failed", m.Failed, "pending", m.Pending)
	}()
	gatewayService := gateway.New(
		gatewayStore, credentials, compatibleUpstream,
		gateway.WithRouteState(routeState),
		gateway.WithSessionRouteBinding(routeState),
		gateway.WithTokenQuotaAdmission(quotaService),
		gateway.WithActiveRouteRecorder(gatewayCache),
		gateway.WithSubscriptionRefreshCoordinator(routeState),
		gateway.WithCredentialRefreshTimeout(cfg.Gateway.SubscriptionRefreshCredentialTimeout),
		gateway.WithSubscriptionRefresher(codexSubscription),
		gateway.WithSubscriptionRefresher(claudeSubscription),
		gateway.WithUsageSubmitter(usageWriter),
	)
	subscriptionWorker, err := gateway.NewSubscriptionRefreshWorker(
		gatewayService, logger, cfg.Gateway.SubscriptionRefreshInterval, cfg.Gateway.SubscriptionRunTimeout,
		gateway.WithSubscriptionRefreshConcurrency(cfg.Gateway.SubscriptionRefreshConcurrency),
		gateway.WithSubscriptionRefreshCredentialTimeout(cfg.Gateway.SubscriptionRefreshCredentialTimeout),
	)
	if err != nil {
		return err
	}
	logger.Info("subscription refresh worker started",
		"refresh_ahead", cfg.Gateway.SubscriptionRefreshAhead,
		"interval", cfg.Gateway.SubscriptionRefreshInterval,
		"run_timeout", cfg.Gateway.SubscriptionRunTimeout,
		"concurrency", cfg.Gateway.SubscriptionRefreshConcurrency,
		"credential_timeout", cfg.Gateway.SubscriptionRefreshCredentialTimeout)
	defer func() {
		workerShutdown, workerCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer workerCancel()
		if err := subscriptionWorker.Close(workerShutdown); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot stop subscription refresh worker"))
		}
	}()
	// 知识库服务依赖网关的内部向量化（检索时把问题向量化），在网关服务之后创建。
	knowledgeStore := postgres.NewKnowledgeStore(pool, ids, logger)
	knowledgeService := knowledgeapp.New(
		knowledgeStore, ids, postgres.NewKnowledgeVectorIndexes(pool, logger),
		knowledgeapp.WithLogger(logger), knowledgeapp.WithFileStore(knowledgeFiles),
		knowledgeapp.WithUploadLimits(cfg.Knowledge.UploadMaxBytes, cfg.Knowledge.UploadMaxFiles),
		knowledgeapp.WithSearch(postgres.NewKnowledgeSearchStore(pool, logger), knowledgeEmbedder{gatewayService}),
		knowledgeapp.WithReranker(knowledgeReranker{gatewayService}),
		knowledgeapp.WithCallerStore(knowledgeStore),
	)
	// 建索引在后台执行，退出时在期限内等待；中断留下的无效索引会在下次维护或处理时重建，不影响退出结果。
	defer func() {
		indexShutdown, indexCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer indexCancel()
		if err := knowledgeService.Close(indexShutdown); err != nil {
			logger.Warn("knowledge vector index maintenance interrupted by shutdown", "error_code", "KNOWLEDGE_VECTOR_INDEX_FAILED")
		}
	}()
	// PDF 引擎在第一次解析时加载；实例数与每轮领取数一致。处理任务先关闭，引擎后关闭。
	pdfExtractor := pdftext.New(cfg.Knowledge.WorkerBatch, logger)
	defer func() {
		if err := pdfExtractor.Close(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}()
	knowledgeProcessor, err := knowledgeapp.NewProcessor(
		postgres.NewKnowledgeWorkerStore(pool, logger), knowledgeEmbedder{gatewayService}, postgres.NewKnowledgeVectorIndexes(pool, logger),
		logger, knowledgeapp.ProcessorOptions{
			Owner: knowledgeWorkerOwner(), Interval: cfg.Knowledge.WorkerInterval, Batch: cfg.Knowledge.WorkerBatch,
			LockTTL: cfg.Knowledge.WorkerLockTTL, EmbedTimeout: cfg.Knowledge.EmbedTimeout,
		},
		knowledgeapp.WithPDFParsing(knowledgeFiles, pdfExtractor, cfg.Knowledge.PDFMaxPages, cfg.Knowledge.PDFParseTimeout),
		knowledgeapp.WithPDFVision(pdfExtractor, knowledgeTranscriber{gatewayService}, cfg.Knowledge.PDFVisionMaxPages,
			cfg.Knowledge.PDFVisionPageTimeout, cfg.Knowledge.PDFVisionMaxEdge),
	)
	if err != nil {
		return err
	}
	knowledgeProcessor.Start()
	logger.Info("knowledge processing worker started",
		"interval", cfg.Knowledge.WorkerInterval, "batch", cfg.Knowledge.WorkerBatch,
		"lock_ttl", cfg.Knowledge.WorkerLockTTL, "embed_timeout", cfg.Knowledge.EmbedTimeout)
	defer func() {
		workerShutdown, workerCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer workerCancel()
		if err := knowledgeProcessor.Close(workerShutdown); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot stop knowledge processing worker"))
		}
	}()
	billingStore := postgres.NewBillingStore(pool)
	billingService := billingapp.New(billingStore, ids)
	ratingWorker, err := billingapp.NewRatingWorker(
		billingService, routeState, logger, cfg.Billing.RatingInterval,
		cfg.Billing.RatingTimeout, cfg.Billing.RatingPageSize,
	)
	if err != nil {
		return err
	}
	logger.Info("api key usage rating worker started",
		"interval", cfg.Billing.RatingInterval,
		"run_timeout", cfg.Billing.RatingTimeout,
		"page_size", cfg.Billing.RatingPageSize)
	defer func() {
		workerShutdown, workerCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer workerCancel()
		if err := ratingWorker.Close(workerShutdown); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot stop api key usage rating worker"))
		}
	}()
	billingWorker, err := billingapp.NewWorker(
		billingService, routeState, logger, cfg.Billing.SettlementInterval,
		cfg.Billing.SettlementGrace, cfg.Billing.SettlementTimeout,
	)
	if err != nil {
		return err
	}
	logger.Info("billing settlement worker started",
		"interval", cfg.Billing.SettlementInterval,
		"grace", cfg.Billing.SettlementGrace,
		"run_timeout", cfg.Billing.SettlementTimeout)
	defer func() {
		workerShutdown, workerCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer workerCancel()
		if err := billingWorker.Close(workerShutdown); err != nil {
			runErr = errors.Join(runErr, errors.New("cannot stop billing settlement worker"))
		}
	}()
	gatewayOptions := httptransport.GatewayOptions{
		MaxBodyBytes: cfg.Gateway.MaxBodyBytes, RequestTimeout: cfg.Gateway.RequestTimeout,
		BodyReadTimeout: cfg.Gateway.BodyReadTimeout, WriteTimeout: cfg.Gateway.WriteTimeout,
		Development: cfg.Gateway.Development,
	}
	gatewayHandler := httptransport.NewGatewayHandler(gatewayService, gatewayOptions, logger, usageWriter)
	openaiHandler := httptransport.NewOpenAIGatewayHandler(gatewayService, gatewayOptions, logger, usageWriter)
	cancel()

	readiness := health.New(
		health.Check{Name: "postgres", Run: pool.Ping},
		health.Check{Name: "master_key", Run: master.Check},
		health.Check{Name: "admin", Run: adminService.Check},
	)
	var active sync.WaitGroup
	var admission sync.Mutex
	stopping := false
	router := httptransport.NewRouter(logger, readiness, httptransport.CORSOptions{Enabled: cfg.CORS.Enabled, Origins: cfg.CORS.Origins}, cfg.HealthTimeout, cfg.Environment, &httptransport.SecurityHandlers{Admin: adminService, Keys: keyService, MemberProvisioning: appsec.NewMemberProvisioning(keyService, postgres.NewMemberProvisionStore(pool, ids, logger), gatewayCache), Management: managementService, Applications: management.NewApplications(managementStore, ids), Knowledge: knowledgeService, Gateway: gatewayHandler, OpenAI: openaiHandler, ActiveModels: gatewayCache, Usage: usageapp.NewQuery(usageStore), SelfQuota: usageapp.NewSelfQuota(postgres.NewSelfQuotaStore(pool, logger), usageapp.WithUpstreamQuotaRefresher(managementService)), TokenQuotas: quotaService, UsageWriter: usageWriter, Billing: billingService, BillingCosts: billingapp.NewUsageCostQuery(billingStore), BodyReadTimeout: cfg.BodyReadTimeout, KnowledgeUploadReadTimeout: cfg.Knowledge.UploadReadTimeout, Version: resolveBackendVersion(zentrola.Version())})
	server := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admission.Lock()
			if stopping {
				admission.Unlock()
				w.WriteHeader(503)
				return
			}
			active.Add(1)
			admission.Unlock()
			defer active.Done()
			router.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		// 不设全局 WriteTimeout，避免截断后续的长 SSE 请求。
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	stopPprof, err := startPprof(cfg.PprofAddr, logger)
	if err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		stopPprof(stopCtx)
	}()
	logger.Info("zentrola listening", "address", listener.Addr().String(), "environment", cfg.Environment)
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve(listener) }()
	if managed != nil {
		managed.setPhase("running")
	}
	// 先结束所有 Handler 的 Usage 提交，再执行前面注册的 Writer.Close。
	defer func() {
		_ = server.Close()
		admission.Lock()
		stopping = true
		admission.Unlock()
		active.Wait()
	}()
	select {
	case err := <-serveResult:
		return serveFailure(logger, err)
	case <-ctx.Done():
		stop()
		logger.Info("shutdown started")
	}
	shutdown, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()
	if err := server.Shutdown(shutdown); err != nil {
		_ = server.Close()
		return errors.New("HTTP shutdown deadline exceeded")
	}
	logger.Info("HTTP shutdown complete; flushing usage")
	return nil
}

func healthcheck(addr string, output io.Writer) error {
	if addr == "" {
		addr = ":9527"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/health/live")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(output, resp.Body); err != nil {
		return fmt.Errorf("cannot read or print the health check response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %d", resp.StatusCode)
	}
	return nil
}

// serveFailure 把 Serve 的返回值转换为启动结果：正常关闭返回 nil；其他错误先记录原始错误便于排查，
// 再向调用方返回固定文本。
func serveFailure(logger *slog.Logger, err error) error {
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	logger.Error("HTTP server failed", "error_code", "HTTP_SERVER_FAILED", "error", err.Error())
	return errors.New("HTTP server failed")
}
