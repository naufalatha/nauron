// Package config reads settings from environment variables.
// Plain env vars (12-factor). Docker/k8s inject them; locally `make run` sources .env.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// String returns the env var, or def when unset/empty.
func String(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Int returns the env var parsed as int, or def when unset. Panics on garbage so misconfig fails at boot.
func Int(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		panic(fmt.Sprintf("config: %s=%q is not an int", key, v))
	}
	return n
}

// Bool returns the env var parsed as bool, or def when unset.
func Bool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		panic(fmt.Sprintf("config: %s=%q is not a bool", key, v))
	}
	return b
}

// Duration returns the env var parsed as time.Duration ("5s", "1m"), or def when unset.
func Duration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		panic(fmt.Sprintf("config: %s=%q is not a duration", key, v))
	}
	return d
}

// Must returns the env var or panics when it is unset. Use for secrets with no sane default.
func Must(key string) string {
	v := os.Getenv(key)
	if v == "" {
		panic("config: " + key + " is required")
	}
	return v
}
