package bootstrap

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/pkg/updatemaint"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	_ "github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	_ "github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	_ "net/http/pprof"
)

// Run owns the lifetime of one gateway process.
func Run(buildFS embed.FS, indexPage []byte) {
	startTime := time.Now()

	err := initResources()
	if err != nil {
		common.FatalLog("failed to initialize resources: " + err.Error())
		return
	}

	common.SysLog("New API " + common.Version + " started")
	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	if common.DebugEnabled {
		common.SysLog("running in debug mode")
	}

	defer func() {
		if service.RelayAssets != nil {
			_ = service.RelayAssets.Close()
		}
		if common.RDB != nil {
			if err := common.RDB.Close(); err != nil {
				common.SysError(err.Error())
			}
		}
		err := model.CloseDB()
		if err != nil {
			common.FatalLog("failed to close database: " + err.Error())
		}
	}()

	if common.RedisEnabled {
		// for compatibility with old versions
		common.MemoryCacheEnabled = true
	}
	if common.MemoryCacheEnabled {
		common.SysLog("memory cache enabled")
		common.SysLog(fmt.Sprintf("sync frequency: %d seconds", common.SyncFrequency))

		if err := model.ReloadChannelCache(context.Background(), 0); err != nil {
			common.FatalLog("initial channel snapshot: " + err.Error())
			return
		}
	}
	jobs := common.NewScheduler(context.Background())
	startGatewayJobs(jobs)

	if addr := pprofListenAddr(); addr != "" {
		gopool.Go(func() {
			listener, err := net.Listen("tcp", addr)
			if err != nil {
				common.SysError(fmt.Sprintf("pprof listen failed: %v", err))
				return
			}
			common.SysLog("pprof listening on " + listener.Addr().String())
			if err := http.Serve(listener, nil); err != nil {
				common.SysError(fmt.Sprintf("pprof server stopped: %v", err))
			}
		})
		go common.Monitor()
	}

	err = common.StartPyroScope()
	if err != nil {
		common.SysError(fmt.Sprintf("start pyroscope error : %v", err))
	}

	server := newServer(buildFS, indexPage)
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}

	// Log startup success message
	common.LogStartupSuccess(startTime, port)

	serveCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = updatemaint.Serve(serveCtx, ":"+port, server.Handler())
	stop()

	// systemd restarts the service with SIGTERM. Release our slots before
	// exiting, including WebSocket rounds that outlive the HTTP listener.
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if cleanupErr := model.ShutdownRelayRequests(cleanupCtx); cleanupErr != nil {
		common.SysError("failed to release relay requests on shutdown: " + cleanupErr.Error())
	}
	waitCtx, stopWaiting := context.WithTimeout(context.Background(), 5*time.Second)
	if stopErr := jobs.Stop(waitCtx); stopErr != nil {
		common.SysError("background jobs: " + stopErr.Error())
	}
	stopWaiting()
	flushCtx, stopFlush := context.WithTimeout(context.Background(), 10*time.Second)
	if flushErr := model.FlushMaintenance(flushCtx); flushErr != nil {
		common.SysError("shutdown flush: " + flushErr.Error())
	}
	stopFlush()
	if err != nil {
		common.FatalLog("HTTP server failed: " + err.Error())
	}
}

func pprofListenAddr() string {
	if os.Getenv("ENABLE_PPROF") != "true" {
		return ""
	}
	if addr := strings.TrimSpace(os.Getenv("PPROF_ADDR")); addr != "" {
		return addr
	}
	return "127.0.0.1:8005"
}

func injectUmamiAnalytics(indexPage []byte) []byte {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("UMAMI_WEBSITE_ID") != "" {
		umamiSiteID := os.Getenv("UMAMI_WEBSITE_ID")
		umamiScriptURL := os.Getenv("UMAMI_SCRIPT_URL")
		if umamiScriptURL == "" {
			umamiScriptURL = "https://analytics.umami.is/script.js"
		}
		analyticsInjectBuilder.WriteString("<script defer src=\"")
		analyticsInjectBuilder.WriteString(umamiScriptURL)
		analyticsInjectBuilder.WriteString("\" data-website-id=\"")
		analyticsInjectBuilder.WriteString(umamiSiteID)
		analyticsInjectBuilder.WriteString("\"></script>")
	}
	analyticsInjectBuilder.WriteString("<!--Umami QuantumNous-->\n")
	analyticsInject := analyticsInjectBuilder.String()
	return bytes.ReplaceAll(indexPage, []byte("<!--umami-->\n"), []byte(analyticsInject))
}

func injectGoogleAnalytics(indexPage []byte) []byte {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("GOOGLE_ANALYTICS_ID") != "" {
		gaID := os.Getenv("GOOGLE_ANALYTICS_ID")
		// Google Analytics 4 (gtag.js)
		analyticsInjectBuilder.WriteString("<script async src=\"https://www.googletagmanager.com/gtag/js?id=")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("\"></script>")
		analyticsInjectBuilder.WriteString("<script>")
		analyticsInjectBuilder.WriteString("window.dataLayer = window.dataLayer || [];")
		analyticsInjectBuilder.WriteString("function gtag(){dataLayer.push(arguments);}")
		analyticsInjectBuilder.WriteString("gtag('js', new Date());")
		analyticsInjectBuilder.WriteString("gtag('config', '")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("');")
		analyticsInjectBuilder.WriteString("</script>")
	}
	analyticsInjectBuilder.WriteString("<!--Google Analytics QuantumNous-->\n")
	analyticsInject := analyticsInjectBuilder.String()
	return bytes.ReplaceAll(indexPage, []byte("<!--Google Analytics-->\n"), []byte(analyticsInject))
}

func initResources() error {
	// Initialize resources here if needed
	// This is a placeholder function for future resource initialization
	err := godotenv.Load(".env")
	if err != nil {
		common.SysLog("No .env file found, using default environment variables. If needed, please create a .env file and set the relevant variables.")
	}

	// 加载环境变量
	common.InitEnv()

	logger.SetupLogger()

	// Initialize model settings
	ratio_setting.InitRatioSettings()

	service.InitHttpClient()

	service.InitTokenEncoders()

	// Initialize SQL Database
	err = model.InitDB()
	if err != nil {
		common.FatalLog("failed to initialize database: " + err.Error())
		return err
	}

	// Load stable signing keys before initializing caches or accepting sessions.
	if err = model.InitSessionSecret(); err != nil {
		return fmt.Errorf("failed to initialize session secret: %w", err)
	}

	model.CheckSetup()

	// Initialize options, should after model.InitDB()
	model.InitOptionMap()
	if err := service.InitRelayImageCache(); err != nil {
		return fmt.Errorf("initialize relay asset cache: %w", err)
	}

	// 清理旧的磁盘缓存文件
	common.CleanupOldCacheFiles()

	// 初始化模型
	model.GetPricing()

	// Initialize SQL Database
	err = model.InitLogDB()
	if err != nil {
		return err
	}

	// Initialize Redis
	err = common.InitRedisClient()
	if err != nil {
		return err
	}

	// 启动系统监控
	common.StartSystemMonitor()

	// Initialize i18n
	err = i18n.Init()
	if err != nil {
		common.SysError("failed to initialize i18n: " + err.Error())
		// Don't return error, i18n is not critical
	} else {
		common.SysLog("i18n initialized with languages: " + strings.Join(i18n.SupportedLanguages(), ", "))
	}
	// Register user language loader for lazy loading
	i18n.SetUserLangLoader(model.GetUserLanguage)

	// Load custom OAuth providers from database
	err = oauth.LoadCustomProviders()
	if err != nil {
		common.SysError("failed to load custom OAuth providers: " + err.Error())
		// Don't return error, custom OAuth is not critical
	}

	return nil
}

func startGatewayJobs(jobs *common.Scheduler) {
	common.BatchUpdateEnabled = os.Getenv("BATCH_UPDATE_ENABLED") == "true"
	model.StartMaintenance(jobs)
	jobs.Go(func() { service.PrepareCodexHelper(jobs.Context) })
	if common.IsMasterNode {
		jobs.Every(time.Hour, false, func() {
			if err := model.CleanupHelperGrants(jobs.Context); err != nil {
				common.SysError("ChatGPT helper cleanup: " + err.Error())
			}
		})
		jobs.Every(time.Minute, true, func() { service.RecoverTaskLedger(jobs.Context, time.Now()) })
	}
	if os.Getenv("CHANNEL_UPDATE_FREQUENCY") != "" {
		frequency, err := strconv.Atoi(os.Getenv("CHANNEL_UPDATE_FREQUENCY"))
		if err != nil {
			common.FatalLog("failed to parse CHANNEL_UPDATE_FREQUENCY: " + err.Error())
		}
		jobs.Go(func() { controller.AutomaticallyUpdateChannels(jobs, frequency) })
	}

	jobs.Go(func() { controller.AutomaticallyTestChannels(jobs) })
	controller.StartChannelJuiceTestTask(jobs)
	controller.StartChannelCheckTasks(jobs)
	service.StartUpstreamUsageTask(jobs)
	controller.StartChannelBalanceQueryTask(jobs)
	controller.StartChannelGroupQueryTask(jobs)

	// Codex credential auto-refresh check every 10 minutes, refresh when expires within 1 day
	service.StartCodexCredentialAutoRefreshTask(jobs)
	service.StartOpenAIQuotaTask(jobs)

	// Subscription quota reset task (daily/weekly/monthly/custom)
	service.StartSubscriptionQuotaResetTask(jobs)

	// Wire task polling adaptor factory (breaks service -> relay import cycle)
	poller := service.NewTaskPoller(func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		a := relay.GetTaskAdaptor(platform)
		if a == nil {
			return nil
		}
		return a
	})

	// Channel upstream model update check task
	controller.StartChannelUpstreamModelUpdateTask(jobs)

	if common.IsMasterNode && constant.UpdateTask {
		jobs.Go(func() {
			controller.UpdateMidjourneyTaskBulk(jobs)
		})
		jobs.Go(func() {
			poller.Run(jobs)
		})
	}

	if common.IsMasterNode {
		jobs.Every(30*time.Second, true, model.RunTemporaryQuotaMaintenance)
		service.StartImageTaskWorker(jobs, controller.ProcessImageTask)
	}
}

func newServer(buildFS embed.FS, indexPage []byte) *gin.Engine {
	// Initialize HTTP server
	server := gin.New()
	server.Use(gin.CustomRecovery(func(c *gin.Context, err any) {
		common.SysLog(fmt.Sprintf("panic detected: %v", err))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": fmt.Sprintf("Panic detected, error: %v. Please submit a issue here: https://github.com/Calcium-Ion/new-api", err),
				"type":    "new_api_panic",
			},
		})
	}))
	// This will cause SSE not to work!!!
	//server.Use(gzip.Gzip(gzip.DefaultCompression))
	server.Use(middleware.RequestId())
	server.Use(middleware.PoweredBy())
	server.Use(middleware.I18n())
	middleware.SetUpLogger(server)
	// Initialize session store
	store := cookie.NewStore([]byte(common.SessionSecret))
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   2592000, // 30 days
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
	})
	server.Use(sessions.Sessions("session", store))

	indexPage = injectUmamiAnalytics(indexPage)
	indexPage = injectGoogleAnalytics(indexPage)

	// 设置路由
	router.SetRouter(server, buildFS, indexPage)
	return server
}
