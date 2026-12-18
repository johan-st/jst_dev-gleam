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
	"jst_dev/server/convo"
	convoApi "jst_dev/server/convo/api"
	"jst_dev/server/core"
	"jst_dev/server/games/hnefatafl"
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
// If an error occurs during startup or execution, it prints the error to standard error and exits with status code 1.
func main() {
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
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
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
		return fmt.Errorf("load conf: %w", err)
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
			return fmt.Errorf("embedded NATS server: %w", err)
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
				l.Error("NATS connection disconnected")
			}),
			nats.ReconnectHandler(func(nc *nats.Conn) {
				l.Info("NATS connection reconnected")
			}),
			nats.ClosedHandler(func(nc *nats.Conn) {
				l.Error("NATS connection closed")
			}),
			nats.ErrorHandler(func(nc *nats.Conn, sub *nats.Subscription, err error) {
				l.Error("NATS error on %s (%d subscriptions): %v", nc.Opts.Name, nc.NumSubscriptions(), err)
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
		// Panic on initial connection failure - server cannot function without NATS
		l.Fatal("failed to connect to NATS cluster: %v", err)
		return fmt.Errorf("failed to connect to NATS cluster: %v", err)
	}

	// Verify connection is established
	if nc.Status() != nats.CONNECTED {
		l.Fatal("NATS connection not in CONNECTED state: %s", nc.Status())
		return fmt.Errorf("NATS connection not in CONNECTED state: %s", nc.Status())
	}

	l.Info("Successfully connected to NATS cluster")

	// Game commands and JetStream reads need subscription capacity even when
	// the site's per-browser KV watchers fill the main connection.
	gameOpts := nc.Opts
	gameOpts.Name += "-hnefatafl"
	gameNC, err := gameOpts.Connect()
	if err != nil {
		return fmt.Errorf("connect game service to NATS: %w", err)
	}
	defer gameNC.Close()

	// - logger (connect)
	lRoot.Connect(nc)

	// Parse log level from configuration
	logLevel, err := jst_log.LogLevelFromString(conf.Flags.LogLevel)
	if err != nil {
		log.Fatalf("Failed to parse log level: %v\n", err)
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

	// - ntfy
	l.Debug("starting ntfy")
	ntfySvc, err := ntfy.NewWithConfig(ctx, nc, lRoot.WithBreadcrumb("ntfy"), ntfy.DefaultNtfyServer, conf.NtfyToken)
	if err != nil {
		return fmt.Errorf("new ntfy: %w", err)
	}
	core.Run(ctx, cleanShutdown, &ntfySvc)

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
		return fmt.Errorf("new who: %w", err)
	}
	core.Run(ctx, cleanShutdown, whoSvc)

	// - short url
	l.Debug("starting short url service")
	shortUrlConf := &urlShort.Conf{
		Logger:   lRoot.WithBreadcrumb("urlshort"),
		NatsConn: nc,
	}
	shortUrlSvc, err := urlShort.New(ctx, shortUrlConf)
	if err != nil {
		return fmt.Errorf("new short url: %w", err)
	}
	core.Run(ctx, cleanShutdown, shortUrlSvc)

	// - articles
	l.Debug("starting articles")
	articleRepo, err := articles.NewRepo(ctx, nc, lRoot.WithBreadcrumb("articles"))
	if err != nil {
		return fmt.Errorf("new articles: %w", err)
	}

	// - convo
	l.Debug("starting convo")
	convoSvc, err := convo.New(&convo.Conf{
		Logger:   lRoot.WithBreadcrumb("convo"),
		NatsConn: nc,
	})
	if err != nil {
		return fmt.Errorf("new convo: %w", err)
	}
	core.Run(ctx, cleanShutdown, convoSvc)

	games, err := hnefatafl.New(ctx, gameNC)
	if err != nil {
		return fmt.Errorf("start hnefatafl: %w", err)
	}
	core.Run(ctx, cleanShutdown, games)

	// Open a previously provisioned authority. Never bootstrap from a login.
	management := web.Management{Users: whoSvc}
	if encoded := os.Getenv("SCION_KEY"); encoded != "" {
		key, err := access.Key(encoded)
		if err != nil {
			return fmt.Errorf("SCION_KEY: %w", err)
		}
		js, err := jetstream.New(nc)
		if err != nil {
			return err
		}
		management.Grants, err = access.Open(ctx, js, key)
		if err != nil {
			return fmt.Errorf("open Scion: %w", err)
		}
	} else if os.Getenv("FLY_APP_NAME") != "" && os.Getenv("FLY_REGION") != "local" {
		return fmt.Errorf("SCION_KEY required on Fly")
	} else {
		l.Warn("SCION_KEY unset, privileged routes disabled")
	}

	// - web
	l.Debug("http server, start")
	httpServer, err := web.New(ctx, nc, gameNC, conf.WebJwtSecret, lRoot.WithBreadcrumb("http"), articleRepo, conf.Flags.ProxyFrontend, conf.Flags.SlowSocket, conf.WebPort, dashboard, management)
	if err != nil {
		return fmt.Errorf("start web: %w", err)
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

	// Synthetic chat messages must never reach the shared cloud account.
	if conf.Region == "local" && conf.Flags.NatsEmbedded {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					type Msg struct {
						time    time.Time
						region  string
						appName string
					}
					msg := Msg{
						time:    time.Now(),
						region:  conf.Region,
						appName: conf.AppName,
					}
					// convo_message.0442bf5b-10c8-482f-9d0b-769c3f2e3f3a
					if err := convoApi.MessagePub(nc, convoApi.Message{
						User:        "test",
						Content:     "now: " + msg.time.Format("2006-01-02 15:04:05") + "\nin " + msg.region + "\nby " + msg.appName,
						Room:        "0442bf5b-10c8-482f-9d0b-769c3f2e3f3a",
						TimestampMs: (int)(time.Now().UnixMilli()),
					}); err != nil {
						l.Error("failed to publish test message: %v", err)
					}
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
	fmt.Println("starting graceful shutdown...")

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

	fmt.Println("shutdown complete")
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
