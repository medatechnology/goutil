package utils

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestStrictEnvironment(t *testing.T) {
	const key = "MEDA_STRICT_ENV_TEST"
	t.Setenv(key, "initial")
	os.Unsetenv(key)
	if _, err := RequireEnvString(key); err == nil {
		t.Fatal("missing required value accepted")
	}
	if v, err := GetEnvIntStrict(key, 7); err != nil || v != 7 {
		t.Fatal("unset fallback failed")
	}
	if v, err := GetEnvBoolStrict(key, true); err != nil || !v {
		t.Fatal("unset bool fallback failed")
	}
	if v, err := GetEnvDurationStrict(key, time.Second); err != nil || v != time.Second {
		t.Fatal("unset duration fallback failed")
	}
	for _, bad := range []string{"", "secret-value-invalid"} {
		t.Setenv(key, bad)
		for _, err := range []error{strictInt(key), strictBool(key), strictDuration(key)} {
			if err == nil {
				t.Fatal("malformed explicit value silently defaulted")
			}
			if bad != "" && strings.Contains(err.Error(), bad) {
				t.Fatal("error leaked configured value")
			}
		}
	}
	t.Setenv(key, "  ")
	if _, err := RequireEnvString(key); err == nil {
		t.Fatal("blank required value accepted")
	}
	t.Setenv(key, "  credential  ")
	if v, err := RequireEnvString(key); err != nil || v != "  credential  " {
		t.Fatal("required value altered")
	}
	t.Setenv(key, "42")
	if v, err := GetEnvIntStrict(key, 0); err != nil || v != 42 {
		t.Fatal("integer parse")
	}
	t.Setenv(key, "false")
	if v, err := GetEnvBoolStrict(key, true); err != nil || v {
		t.Fatal("boolean parse")
	}
	t.Setenv(key, "2s")
	if v, err := GetEnvDurationStrict(key, 0); err != nil || v != 2*time.Second {
		t.Fatal("duration parse")
	}
	if GetEnvInt(key, 9) != 9 {
		t.Fatal("legacy fallback changed")
	}
}
func strictInt(k string) error      { _, e := GetEnvIntStrict(k, 7); return e }
func strictBool(k string) error     { _, e := GetEnvBoolStrict(k, true); return e }
func strictDuration(k string) error { _, e := GetEnvDurationStrict(k, time.Second); return e }
