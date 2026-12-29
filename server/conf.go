package main

import (
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"

	"jst_dev/server/talk"
)

const synadiaURL = "tls://connect.ngs.global"

type natsConfig struct {
	URL      string
	Auth     nats.Option
	Replicas int
}

// Keep Synadia credentials independent of the standalone server's user seed.
// Staging the new seed alone must never switch the running app.
func loadNATSConfig(getenv func(string) string, embedded bool) (natsConfig, error) {
	cfg := natsConfig{Replicas: 1}
	if embedded {
		return cfg, nil
	}
	cfg.URL = strings.TrimSpace(getenv("NATS_URL"))
	if cfg.URL == "" {
		cfg.URL = synadiaURL
	}
	if seed := getenv("NATS_USER_SEED"); cfg.URL != synadiaURL && seed != "" {
		key, err := nkeys.FromSeed([]byte(seed))
		if err != nil {
			return natsConfig{}, fmt.Errorf("invalid NATS_USER_SEED")
		}
		pub, err := key.PublicKey()
		if err != nil || !nkeys.IsValidPublicUserKey(pub) {
			return natsConfig{}, fmt.Errorf("NATS_USER_SEED must be a user key")
		}
		cfg.Auth = nats.Nkey(pub, key.Sign)
		cfg.Replicas = 3
	} else {
		jwt, seed := getenv("NATS_JWT"), getenv("NATS_NKEY")
		if jwt == "" || seed == "" {
			return natsConfig{}, fmt.Errorf("NATS_JWT and NATS_NKEY are required for JWT authentication")
		}
		cfg.Auth = nats.UserJWTAndSeed(jwt, seed)
	}
	switch getenv("NATS_REPLICAS") {
	case "":
	case "1":
		cfg.Replicas = 1
	case "3":
		cfg.Replicas = 3
	default:
		return natsConfig{}, fmt.Errorf("NATS_REPLICAS must be 1 or 3")
	}
	return cfg, nil
}

type GlobalConfig struct {
	NATS         natsConfig
	WebJwtSecret string
	Pepper       string
	WebPort      string
	NtfyToken    string

	AppName       string
	Region        string
	PrimaryRegion string

	Talk  talk.Conf
	Flags Flags
}

type Flags struct {
	NatsEmbedded  bool
	DebugMode     bool
	ProxyFrontend bool
	LogLevel      string
	SlowSocket    time.Duration
}

// loadConf returns a GlobalConfig instance with default settings for the talk component.
func loadConf(getenv func(string) string) (*GlobalConfig, error) {
	var (
		natsEmbedded  bool
		proxyFrontend bool
		debugMode     bool
		logLevel      string
		slowSocket    time.Duration
	)
	flag.BoolVar(&natsEmbedded, "local", false, "run an embedded nats server")
	flag.BoolVar(&proxyFrontend, "proxy", false, "proxy frontend to dev server")
	flag.StringVar(&logLevel, "log", "info", "set log level (debug, info, warn, error, fatal)")
	flag.DurationVar(&slowSocket, "slow", 0, "add sleep delay to socket sends (e.g., 100ms, 1s)")
	flag.BoolVar(&debugMode, "debug", false, "enable debug mode")
	flag.Parse()

	natsCfg, err := loadNATSConfig(getenv, natsEmbedded)
	if err != nil {
		return nil, err
	}

	envJwtSecret := getenv("JWT_SECRET")
	if envJwtSecret == "" {
		log.Fatalf("missing env-var: JWT_SECRET")
	}

	envPepper := getenv("PASSWORD_PEPPER_V1")
	if envPepper == "" {
		log.Fatalf("missing env-var: PASSWORD_PEPPER_V1")
	}

	envPort := getenv("PORT")
	if envPort == "" {
		log.Fatalf("missing env-var: PORT")
	}

	appName := getenv("FLY_APP_NAME")
	if appName == "" {
		log.Fatalf("missing env-var: FLY_APP_NAME")
	}

	region := getenv("FLY_REGION")
	if region == "" {
		log.Fatalf("missing env-var: FLY_REGION")
	}

	primaryRegion := getenv("PRIMARY_REGION")
	if primaryRegion == "" {
		log.Fatalf("missing env-var: PRIMARY_REGION")
	}

	// NTFY_TOKEN is optional
	// envNtfyToken := getenv("NTFY_TOKEN")

	conf := &GlobalConfig{
		NATS:         natsCfg,
		WebJwtSecret: envJwtSecret,
		Pepper:       envPepper,
		WebPort:      envPort,
		NtfyToken:    getenv("NTFY_TOKEN"),

		AppName:       appName,
		Region:        region,
		PrimaryRegion: primaryRegion,
		Talk: talk.Conf{
			ServerName:        "jst",
			EnableLogging:     false,
			ListenOnLocalhost: false,
		},
		Flags: Flags{
			NatsEmbedded:  natsEmbedded,
			ProxyFrontend: proxyFrontend,
			LogLevel:      logLevel,
			SlowSocket:    slowSocket,
			DebugMode:     debugMode,
		},
	}

	return conf, nil
}
