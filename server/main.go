package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/joho/godotenv"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"jst_dev/server/access"
	"jst_dev/server/articles"
	"jst_dev/server/core"
	"jst_dev/server/games/hnefatafl"
	"jst_dev/server/internal/roomspace"
	"jst_dev/server/jst_log"
	"jst_dev/server/ntfy"
	"jst_dev/server/phos"
	tracing "jst_dev/server/phos/api"
	"jst_dev/server/talk"
	"jst_dev/server/urlShort"
	web "jst_dev/server/web"
	"jst_dev/server/who"
)

// main is the entry point of the server application, initializing the context and running the server.
// Startup errors are reported at the failing stage, before exiting.
func main() {
	log.SetPrefix("deploy_version=" + jst_log.Version() + " ")
	ctx := context.Background()
	_ = godotenv.Load()
	if err := run(
		ctx,
		// os.Args,
		// os.Stdin,
		// os.Stdout,
		// os.Stderr,
		os.Getenv,
		// os.Getwd,
	); err != nil {
		os.Exit(1)
	}
}

// Configuration and connection failures can include credentials or URLs.
func startupFailure(stage string, err error) error {
	jst_log.Events.Error("startup_failed", "stage", stage, "error", jst_log.ErrorCode(err))
	return fmt.Errorf("%s: %w", stage, err)
}

// run initializes and starts all core services, manages their lifecycle, and handles graceful shutdown on interrupt signals.
//
// It loads configuration, sets up logging, starts embedded messaging, blog, HTTP, and user management services, and waits for OS interrupts to trigger a coordinated shutdown. Returns an error if any service fails to initialize or start.
func run(
	ctx context.Context,
	// args []string, // The arguments passed in when executing your program. It's also used for parsing flags.
	// stdin io.Reader, // For reading input
	// stdout io.Writer, // For writing output
	// stderr io.Writer, // For writing error logs
	getenv func(string) string, //	For reading environment variables
	// getwd func() (string, error), //	Get the working directory
) error {
	var (
		cleanShutdown                = &sync.WaitGroup{}
		ns            *server.Server = nil
		nc            *nats.Conn     = nil
	)

	// Create signal context for graceful shutdown
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	// - conf
	conf, err := loadConf(getenv)
	if err != nil {
		return startupFailure("configuration", err)
	}

	// - logger (create)
	lRoot := jst_log.NewLogger(conf.AppName, jst_log.DefaultSubjects())
	l := lRoot.WithBreadcrumb("main")

	// - talk
	l.Debug("starting talk")
	if conf.Flags.NatsEmbedded {
		nc, ns, err = talk.EmbeddedServer(
			context.Background(),
			conf.Talk,
			lRoot.WithBreadcrumb("talk"),
		)
		if err != nil {
			return startupFailure("embedded_nats", err)
		}
	} else {
		l.Info("connecting to nats..")
		// nc, err = nats.Connect(
		// 	"tls://connect.ngs.global",
		// 	// nats.UserCredentials(".creds"),
		// 	nats.Name(os.Getenv("FLY_APP_NAME")+"-"+os.Getenv("PRIMARY_REGION")),
		// )
		// if err != nil {
		nc, err = nats.Connect("tls://connect.ngs.global",
			nats.UserJWTAndSeed(
				conf.NatsJWT,
				conf.NatsNKEY,
			),
			nats.Name(conf.AppName+"-"+conf.Region),
			// Add connection event handlers
			nats.DisconnectHandler(func(nc *nats.Conn) {
				jst_log.Events.Error("nats_disconnected", "subscriptions", nc.NumSubscriptions())
			}),
			nats.ReconnectHandler(func(nc *nats.Conn) {
				jst_log.Events.Info("nats_reconnected", "subscriptions", nc.NumSubscriptions(), "reconnects", nc.Stats().Reconnects)
			}),
			nats.ClosedHandler(func(nc *nats.Conn) {
				jst_log.Events.Info("nats_closed", "error", jst_log.ErrorCode(nc.LastError()))
			}),
			nats.ErrorHandler(func(nc *nats.Conn, sub *nats.Subscription, err error) {
				jst_log.Events.Error("nats_error", "subscriptions", nc.NumSubscriptions(), "error", jst_log.ErrorCode(err))
			}),
			nats.MaxReconnects(60),
			nats.ReconnectWait(1*time.Second),
			nats.ReconnectJitter(100*time.Millisecond, 1*time.Second),
			nats.Timeout(2*time.Second),
			nats.PingInterval(2*time.Second),
			nats.MaxPingsOutstanding(2),
		)

		// }
	}
	if err != nil {
		return startupFailure("connect_nats", err)
	}

	// Verify connection is established
	if nc.Status() != nats.CONNECTED {
		return startupFailure("nats_not_connected", fmt.Errorf("NATS state: %s", nc.Status()))
	}

	l.Info("Successfully connected to NATS cluster")

	// - logger (connect)
	lRoot.Connect(nc)

	// Parse log level from configuration
	logLevel, err := jst_log.LogLevelFromString(conf.Flags.LogLevel)
	if err != nil {
		return startupFailure("log_level", err)
	}

	jst_log.StdOut(nc, "log."+conf.AppName, jst_log.DefaultSubjects(), logLevel)
	time.Sleep(1 * time.Millisecond)

	var dashboard *url.URL
	if getenv("PHOS_ENABLED") != "false" {
		tracer, stopTracing, err := startTracing(ctx, nc, lRoot.WithBreadcrumb("phos"), conf.AppName)
		if err != nil {
			l.Warn("Phos unavailable, continuing without tracing: %v", err)
		} else {
			defer stopTracing()
			ctx = tracing.WithExporter(ctx, tracer)
			if target, closeDashboard, err := tracer.OpenDashboard(ctx, getenv("PHOS_DASHBOARD")); err != nil {
				l.Warn("Phos dashboard unavailable: %v", err)
			} else {
				dashboard = target
				defer closeDashboard()
			}
		}
	}

	// - blog
	// l.Debug("starting blog")
	// blogSvc, err := blog.New(nc, lRoot.WithBreadcrumb("blog"))
	// if err != nil {
	// 	return fmt.Errorf("new blog: %w", err)
	// }

	// A bootstrapped local instance must not deliver real contact or game alerts.
	if !conf.Flags.NatsEmbedded || getenv("NTFY_DISABLED") != "true" {
		l.Debug("starting ntfy")
		ntfySvc, err := ntfy.NewWithConfig(ctx, nc, lRoot.WithBreadcrumb("ntfy"), ntfy.DefaultNtfyServer, conf.NtfyToken)
		if err != nil {
			return startupFailure("ntfy", err)
		}
		core.Run(ctx, cleanShutdown, &ntfySvc)
	}

	// - who
	l.Debug("starting who")
	whoConf := &who.Conf{
		Logger:    lRoot.WithBreadcrumb("who"),
		NatsConn:  nc,
		JwtSecret: []byte(conf.WebJwtSecret),
		Pepper:    conf.Pepper,
	}
	whoSvc, err := who.New(ctx, whoConf)
	if err != nil {
		return startupFailure("who", err)
	}
	core.Run(ctx, cleanShutdown, whoSvc)

	// - short url
	l.Debug("starting short url service")
	shortUrlConf := &urlShort.Conf{
		Store:    "kv",
		Logger:   lRoot.WithBreadcrumb("urlshort"),
		NatsConn: nc,
	}
	shortUrlSvc, err := urlShort.New(ctx, shortUrlConf)
	if err != nil {
		return startupFailure("short_url", err)
	}
	core.Run(ctx, cleanShutdown, shortUrlSvc)

	// - articles
	l.Debug("starting articles")
	articleRepo, err := articles.OpenStore(ctx, nc)
	if err != nil {
		return startupFailure("articles", err)
	}
	defer articleRepo.Close()

	storage, closeStorage, err := roomspace.Open(ctx, nc)
	if err != nil {
		return startupFailure("room_storage", err)
	}
	defer closeStorage()
	games, err := hnefatafl.NewWithStorage(ctx, nc, storage)
	if err != nil {
		return startupFailure("hnefatafl", err)
	}
	core.Run(ctx, cleanShutdown, games)

	// Open a previously provisioned authority. Never bootstrap from a login.
	management := web.Management{Users: whoSvc, RoomStorage: storage}
	if encoded := os.Getenv("SCION_KEY"); encoded != "" {
		key, err := access.Key(encoded)
		if err != nil {
			return startupFailure("scion_key_invalid", err)
		}
		js, err := jetstream.New(nc)
		if err != nil {
			return startupFailure("jetstream", err)
		}
		management.Grants, err = access.Open(ctx, js, key)
		if err != nil {
			return startupFailure("scion", err)
		}
	} else if os.Getenv("FLY_APP_NAME") != "" && os.Getenv("FLY_REGION") != "local" {
		return startupFailure("scion_key_missing", fmt.Errorf("SCION_KEY required on Fly"))
	} else {
		l.Warn("SCION_KEY unset, privileged routes disabled")
	}

	// - web
	l.Debug("http server, start")
	httpServer, err := web.New(ctx, nc, conf.WebJwtSecret, lRoot.WithBreadcrumb("http"), articleRepo, shortUrlSvc, conf.Flags.ProxyFrontend, conf.Flags.SlowSocket, conf.WebPort, dashboard, management)
	if err != nil {
		return startupFailure("web", err)
	}
	core.Run(ctx, cleanShutdown, httpServer)

	// - time ticker publisher (NATS core)
	l.Debug("running in region: " + conf.Region)
	if conf.Region != "local" {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case t := <-ticker.C:
					// Get Fly.io environment variables
					flyAppName := os.Getenv("FLY_APP_NAME")
					flyRegion := os.Getenv("FLY_REGION")
					flyPrimaryRegion := os.Getenv("PRIMARY_REGION")

					// Create payload with Fly.io identifiers
					payload := fmt.Sprintf(`{"unixMilli": %d, "fly_app_name": "%s", "fly_region": "%s", "fly_primary_region": "%s"}`,
						t.UnixMilli(), flyAppName, flyRegion, flyPrimaryRegion)
					_ = nc.Publish("time.seconds", []byte(payload))
				}
			}
		}()
	}

	// - example
	if conf.Flags.DebugMode {
		l.Info("starting example services")
		svcExample1, _ := core.New(1)
		core.Run(ctx, cleanShutdown, svcExample1)
		svcExample2, _ := core.New(2)
		core.Run(ctx, cleanShutdown, svcExample2)
		svcExample3, _ := core.New(3)
		core.Run(ctx, cleanShutdown, svcExample3)
		svcExample4, _ := core.New(4)
		core.Run(ctx, cleanShutdown, svcExample4)
		svcExample5, _ := core.New(5)
		core.Run(ctx, cleanShutdown, svcExample5)
		l.Info("Example service started")
	}

	// ------------------------------------------------------------
	// SHUTDOWN
	// ------------------------------------------------------------
	<-ctx.Done()
	jst_log.Events.Info("shutdown_started")

	// closeSub()

	// Wait for all services to cleanly shutdown with timeout
	shutdownDone := make(chan struct{})
	go func() {
		cleanShutdown.Wait()
		close(shutdownDone)
	}()

	select {
	case <-shutdownDone:
		l.Info("all services shutdown gracefully")
	case <-time.After(10 * time.Second):
		l.Warn("shutdown timeout reached, forcing shutdown")
	}

	// Close NATS connection with flush timeout
	if err := nc.FlushTimeout(5 * time.Second); err != nil {
		l.Error("failed to flush NATS connection: %v", err)
	}
	nc.Close()

	// Shutdown embedded NATS server if running (after connection is closed)
	if ns != nil {
		ns.Shutdown()
		ns.WaitForShutdown()
	}

	jst_log.Events.Info("shutdown_complete")
	return nil
}

// Use a separate connection for telemetry so per-connection subscription
// limits and reconnect buffers cannot interfere with application requests.
func startTracing(ctx context.Context, nc *nats.Conn, log *jst_log.Logger, app string) (*phos.Service, func(), error) {
	opts := nc.Opts
	opts.Name += "-phos"
	opts.ReconnectBufSize = -1
	conn, err := opts.Connect()
	if err != nil {
		return nil, nil, err
	}
	svc, err := phos.New(conn, log, app)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	stop, err := svc.Start(ctx)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return svc, func() {
		stop()
		conn.Close()
	}, nil
}
