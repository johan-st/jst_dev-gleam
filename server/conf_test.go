package main

import (
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

func TestNATSConfig(t *testing.T) {
	key, err := nkeys.CreateUser()
	if err != nil {
		t.Fatal(err)
	}
	defer key.Wipe()
	seed, err := key.Seed()
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"NATS_JWT": "existing-jwt", "NATS_NKEY": "existing-seed",
		"NATS_USER_SEED": string(seed),
	}
	getenv := func(name string) string { return env[name] }
	cfg, err := loadNATSConfig(getenv, false)
	if err != nil {
		t.Fatal(err)
	}
	var opts nats.Options
	if err := cfg.Auth(&opts); err != nil {
		t.Fatal(err)
	}
	if cfg.URL != "tls://connect.ngs.global" || cfg.Replicas != 1 || opts.UserJWT == nil || opts.Nkey != "" {
		t.Fatal("staging a Fly seed must leave the Synadia connection unchanged")
	}
	jwt, err := opts.UserJWT()
	if err != nil || jwt != env["NATS_JWT"] {
		t.Fatal("unexpected Synadia credentials")
	}

	env["NATS_URL"] = "nats://one.internal:4222,nats://two.internal:4222"
	cfg, err = loadNATSConfig(getenv, false)
	if err != nil {
		t.Fatal(err)
	}
	opts = nats.Options{}
	if err := cfg.Auth(&opts); err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.URL != env["NATS_URL"] || cfg.Replicas != 3 || opts.Nkey != pub || opts.UserJWT != nil {
		t.Fatal("expected standalone NKey authentication and three replicas")
	}
	nonce := []byte("test challenge")
	sig, err := opts.SignatureCB(nonce)
	if err != nil || key.Verify(nonce, sig) != nil {
		t.Fatal("invalid NKey signature")
	}

	env["NATS_REPLICAS"] = "1"
	if cfg, err := loadNATSConfig(getenv, false); err != nil || cfg.Replicas != 1 {
		t.Fatal("explicit single replica ignored")
	}
	env["NATS_REPLICAS"] = "3"
	if cfg, err := loadNATSConfig(getenv, true); err != nil || cfg.Replicas != 1 || cfg.Auth != nil || cfg.URL != "" {
		t.Fatal("embedded mode must ignore remote settings")
	}
}

func TestInvalidNATSConfig(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"missing credentials": {},
		"missing seed":        {"NATS_JWT": "jwt"},
		"bad key":             {"NATS_URL": "nats://one.internal", "NATS_USER_SEED": "invalid"},
		"bad replica count":   {"NATS_JWT": "jwt", "NATS_NKEY": "seed", "NATS_REPLICAS": "2"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadNATSConfig(func(key string) string { return env[key] }, false); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}
