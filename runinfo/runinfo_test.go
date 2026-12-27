package runinfo

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func fakeEnv(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestResolvePrecedence(t *testing.T) {
	env := fakeEnv(map[string]string{"PORT": "9000", "EMPTY": ""})
	if s := Resolve("PORT", "8080", env); s.Value != "9000" || s.Source != SourceEnv {
		t.Fatalf("env must win: %+v", s)
	}
	if s := Resolve("EMPTY", "8080", env); s.Value != "8080" || s.Source != SourceDefault {
		t.Fatalf("empty env falls back to default: %+v", s)
	}
	if s := Resolve("NOPE", "", env); s.Value != "" || s.Source != SourceUnset {
		t.Fatalf("unset: %+v", s)
	}
}

func sample() Info {
	return Info{
		Service: "sureauth", Version: "1.2.3", Mode: "non-interactive", Listen: []string{"0.0.0.0:9090"},
		Settings: []Setting{
			Resolve("SURESQL_SERVER_URL", "", fakeEnv(nil)).AsRequired(),
			Resolve("SURESQL_PASSWORD", "", fakeEnv(map[string]string{"SURESQL_PASSWORD": "hunter2"})).AsSecret().AsRequired(),
			Resolve("HTTP_HOST", "0.0.0.0", fakeEnv(nil)),
		},
		Dependencies: []Dependency{{Name: "suresql", Address: "http://x", Status: "down", Detail: "connection refused"}},
	}
}

func TestSecretsNeverAppearInAnyOutput(t *testing.T) {
	i := sample()
	var j, tx bytes.Buffer
	if err := i.WriteJSON(&j); err != nil {
		t.Fatal(err)
	}
	if err := i.WriteText(&tx); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"json": j.String(), "text": tx.String()} {
		if strings.Contains(out, "hunter2") {
			t.Fatalf("%s output leaked a secret:\n%s", name, out)
		}
		if !strings.Contains(out, Redacted) {
			t.Fatalf("%s output must show the redaction marker", name)
		}
	}
	// The original is not mutated by Safe().
	if i.Settings[1].Value != "hunter2" {
		t.Fatal("Safe must copy, not mutate")
	}
}

func TestProblemsMissingRequiredAndDown(t *testing.T) {
	p := sample().FindProblems()
	if len(p) != 2 || !strings.Contains(p[0], "SURESQL_SERVER_URL") || !strings.Contains(p[1], "suresql") {
		t.Fatalf("problems = %v", p)
	}
	var j bytes.Buffer
	_ = sample().WriteJSON(&j)
	var back Info
	if err := json.Unmarshal(j.Bytes(), &back); err != nil || len(back.Problems) != 2 || back.GeneratedAt == "" {
		t.Fatalf("json round trip: %v %+v", err, back)
	}
}

func TestPrompt(t *testing.T) {
	var out bytes.Buffer
	if _, err := Prompt(strings.NewReader("x\n"), &out, false, "Port", "8080"); !errors.Is(err, ErrNotInteractive) {
		t.Fatalf("non-interactive must refuse, got %v", err)
	}
	if out.Len() != 0 {
		t.Fatal("must not print when refusing")
	}
	if v, _ := Prompt(strings.NewReader("\n"), &out, true, "Port", "8080"); v != "8080" {
		t.Fatalf("empty answer keeps default, got %q", v)
	}
	if v, _ := Prompt(strings.NewReader("9001\n"), &out, true, "Port", "8080"); v != "9001" {
		t.Fatalf("answer wins, got %q", v)
	}
	if v, _ := Prompt(strings.NewReader("9002"), &out, true, "Port", "8080"); v != "9002" {
		t.Fatalf("EOF without newline still returns the answer, got %q", v)
	}
	if !strings.Contains(out.String(), "Port [8080]: ") {
		t.Fatalf("prompt must show the default: %q", out.String())
	}
}
