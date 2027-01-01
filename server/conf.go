package main

import (
	"flag"
	"log"
	"time"

	"jst_dev/server/talk"
)

type GlobalConfig struct {
	NatsJWT      string
	NatsNKEY     string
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

	envNatsJwt := getenv("NATS_JWT")
	if !natsEmbedded && envNatsJwt == "" {
		log.Fatalf("missing env-var: NATS_JWT")
	}

	envNatsNkey := getenv("NATS_NKEY")
	if !natsEmbedded && envNatsNkey == "" {
		log.Fatalf("missing env-var: NKEY")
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
		NatsJWT:      envNatsJwt,
		NatsNKEY:     envNatsNkey,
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
