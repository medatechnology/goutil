// Package runinfo implements the data side of the sureApps service run
// conventions (S-STACK §19): the standard `--info` report, secret redaction,
// the exit-code table and a TTY-guarded prompt for `--interactive`.
//
// It is a plain library: it never parses flags, never prints on its own and
// never exits. A service decides when to call it and passes the io.Writer /
// io.Reader to use (S-STACK §11: libraries stay quiet).
package runinfo

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// Exit codes every service uses (S-STACK §19).
const (
	ExitOK             = 0
	ExitError          = 1
	ExitUsage          = 2 // bad flag, bad value, missing required setting
	ExitConflict       = 3 // check-first found a clash (port in use, name taken)
	ExitDependencyDown = 4 // a required dependency is unreachable
)

// Source says where an effective value came from. Precedence is
// flag > env > file > default.
type Source string

const (
	SourceFlag    Source = "flag"
	SourceEnv     Source = "env"
	SourceFile    Source = "file"
	SourceDefault Source = "default"
	SourceUnset   Source = "unset"
)

// Redacted is what a secret value is replaced with in every report.
const Redacted = "***"

// Setting is one effective configuration value.
type Setting struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Source   Source `json:"source"`
	Secret   bool   `json:"secret,omitempty"`
	Required bool   `json:"required,omitempty"`
	Note     string `json:"note,omitempty"`
}

// Dependency is one service this one needs, with the result of a check.
type Dependency struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	Status  string `json:"status"` // ok | down | skipped
	Detail  string `json:"detail,omitempty"`
}

// Info is the standard `--info` / `GET /info` payload.
type Info struct {
	Service      string       `json:"service"`
	Version      string       `json:"version,omitempty"`
	Commit       string       `json:"commit,omitempty"`
	Mode         string       `json:"mode"` // non-interactive | interactive
	Listen       []string     `json:"listen,omitempty"`
	Settings     []Setting    `json:"settings"`
	Dependencies []Dependency `json:"dependencies,omitempty"`
	Problems     []string     `json:"problems,omitempty"`
	GeneratedAt  string       `json:"generated_at"`
}

// Resolve returns the effective setting for key: env (when set and not empty)
// over the default. lookup is os.LookupEnv in production and a fake in tests.
func Resolve(key, def string, lookup func(string) (string, bool)) Setting {
	if v, ok := lookup(key); ok && v != "" {
		return Setting{Key: key, Value: v, Source: SourceEnv}
	}
	if def == "" {
		return Setting{Key: key, Source: SourceUnset}
	}
	return Setting{Key: key, Value: def, Source: SourceDefault}
}

// Secret marks a setting as secret.
func (s Setting) AsSecret() Setting { s.Secret = true; return s }

// AsRequired marks a setting as required; a required setting that is unset
// becomes a problem in Problems().
func (s Setting) AsRequired() Setting { s.Required = true; return s }

// Safe returns a copy with every secret value replaced by Redacted (a set
// secret shows Redacted, an unset one stays empty so "missing" is visible).
func (i Info) Safe() Info {
	out := i
	out.Settings = make([]Setting, len(i.Settings))
	for n, s := range i.Settings {
		if s.Secret && s.Value != "" {
			s.Value = Redacted
		}
		out.Settings[n] = s
	}
	return out
}

// Problems lists required settings that are unset and dependencies that are down.
func (i Info) FindProblems() []string {
	out := append([]string(nil), i.Problems...)
	for _, s := range i.Settings {
		if s.Required && s.Value == "" {
			out = append(out, "missing required setting "+s.Key)
		}
	}
	for _, d := range i.Dependencies {
		if d.Status == "down" {
			out = append(out, fmt.Sprintf("dependency %s is down: %s", d.Name, d.Detail))
		}
	}
	return out
}

// WriteJSON writes the redacted report as indented JSON.
func (i Info) WriteJSON(w io.Writer) error {
	safe := i.Safe()
	safe.Problems = i.FindProblems()
	if safe.GeneratedAt == "" {
		safe.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(safe)
}

// WriteText writes the redacted report for a human.
func (i Info) WriteText(w io.Writer) error {
	safe := i.Safe()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", safe.Service, safe.Version)
	if safe.Commit != "" {
		fmt.Fprintf(&b, " (%s)", safe.Commit)
	}
	fmt.Fprintf(&b, "\nmode: %s\n", safe.Mode)
	for _, l := range safe.Listen {
		fmt.Fprintf(&b, "listen: %s\n", l)
	}
	b.WriteString("\nsettings (effective value, source):\n")
	keys := append([]Setting(nil), safe.Settings...)
	sort.Slice(keys, func(a, c int) bool { return keys[a].Key < keys[c].Key })
	for _, s := range keys {
		val := s.Value
		if val == "" {
			val = "(unset)"
		}
		flag := ""
		if s.Required {
			flag = " [required]"
		}
		fmt.Fprintf(&b, "  %-34s %-28s %s%s\n", s.Key, val, s.Source, flag)
	}
	if len(safe.Dependencies) > 0 {
		b.WriteString("\ndependencies:\n")
		for _, d := range safe.Dependencies {
			fmt.Fprintf(&b, "  %-16s %-30s %s %s\n", d.Name, d.Address, d.Status, d.Detail)
		}
	}
	if p := i.FindProblems(); len(p) > 0 {
		b.WriteString("\nproblems:\n")
		for _, x := range p {
			fmt.Fprintf(&b, "  - %s\n", x)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// ErrNotInteractive is returned when prompting is requested without a terminal.
var ErrNotInteractive = errors.New("runinfo: --interactive needs a terminal on stdin")

// IsTerminal reports whether f is a character device (a TTY).
func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// Prompt asks for one value, showing the effective value as the default. An
// empty answer keeps the default. It refuses when interactive is false so a
// service can never block on input in a script (S-STACK §19).
func Prompt(in io.Reader, out io.Writer, interactive bool, label, def string) (string, error) {
	if !interactive {
		return def, ErrNotInteractive
	}
	if def != "" {
		fmt.Fprintf(out, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(out, "%s: ", label)
	}
	var line string
	buf := make([]byte, 1)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			line += string(buf[0])
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return def, err
		}
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}
