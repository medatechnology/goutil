package utils

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// RequireEnvString rejects missing/blank values without including secrets in errors.
func RequireEnvString(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return value, nil
}

func strictEnv[T any](key string, fallback T, parse func(string) (T, error), kind string) (T, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := parse(value)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("%s must be a valid %s", key, kind)
	}
	return parsed, nil
}

// GetEnvIntStrict defaults only when unset; malformed explicit values are errors.
func GetEnvIntStrict(key string, fallback int) (int, error) {
	return strictEnv(key, fallback, strconv.Atoi, "integer")
}
func GetEnvBoolStrict(key string, fallback bool) (bool, error) {
	return strictEnv(key, fallback, strconv.ParseBool, "boolean")
}
func GetEnvDurationStrict(key string, fallback time.Duration) (time.Duration, error) {
	return strictEnv(key, fallback, time.ParseDuration, "duration")
}
