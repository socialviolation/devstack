package agentclient

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolatedDetector(home string, env map[string]string, bins map[string]bool) Detector {
	return Detector{
		Getenv: func(k string) string {
			if env == nil {
				return ""
			}
			return env[k]
		},
		LookPath: func(name string) (string, error) {
			if bins != nil && bins[name] {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		HomeDir: func() (string, error) {
			return home, nil
		},
	}
}

func TestDetectNothingInCleanEnvironment(t *testing.T) {
	d := isolatedDetector(t.TempDir(), nil, nil)
	got := d.Detect(t.TempDir())
	if len(got) != 0 {
		t.Fatalf("Detect() = %v, want empty", got)
	}
}

func TestDetectByActiveSessionEnv(t *testing.T) {
	cases := []struct {
		envKey string
		wantID string
	}{
		{"CLAUDECODE", "claude"},
		{"CURSOR_AGENT", "cursor"},
		{"GEMINI_CLI", "gemini"},
		{"CODEX_THREAD_ID", "codex"},
		{"ANTIGRAVITY_CLI", "antigravity"},
		{"OPENCODE", "opencode"},
	}
	for _, tc := range cases {
		t.Run(tc.wantID, func(t *testing.T) {
			d := isolatedDetector(t.TempDir(), map[string]string{tc.envKey: "1"}, nil)
			got := d.Detect(t.TempDir())
			if len(got) != 1 || got[0].Client.ID() != tc.wantID {
				t.Fatalf("Detect(%s) = %v, want [%s]", tc.envKey, got, tc.wantID)
			}
			if len(got[0].Reasons) != 1 || got[0].Reasons[0] != "active session" {
				t.Errorf("reasons = %v, want [active session]", got[0].Reasons)
			}
		})
	}
}

func TestDetectByProjectMarkers(t *testing.T) {
	cases := []struct {
		marker string
		isDir  bool
		wantID string
	}{
		{".claude", true, "claude"},
		{".cursor", true, "cursor"},
		{".gemini", true, "gemini"},
		{".codex", true, "codex"},
		{".agents", true, "antigravity"},
		{".opencode", true, "opencode"},
	}
	for _, tc := range cases {
		t.Run(tc.wantID, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, tc.marker)
			if tc.isDir {
				if err := os.MkdirAll(p, 0755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(p, []byte(""), 0644); err != nil {
				t.Fatal(err)
			}

			d := isolatedDetector(t.TempDir(), nil, nil)
			got := d.Detect(dir)
			if len(got) != 1 || got[0].Client.ID() != tc.wantID {
				t.Fatalf("Detect(%s) = %v, want [%s]", tc.marker, got, tc.wantID)
			}
			if len(got[0].Reasons) != 1 || got[0].Reasons[0] != "project config" {
				t.Errorf("reasons = %v, want [project config]", got[0].Reasons)
			}
		})
	}
}

// Antigravity stores its state under ~/.gemini/antigravity-cli, so ~/.gemini
// alone must not falsely detect Gemini CLI.
func TestHomeDetectionDistinguishesAntigravityFromGeminiCLI(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0755); err != nil {
		t.Fatal(err)
	}
	d := isolatedDetector(home, nil, nil)
	got := d.Detect(t.TempDir())
	if len(got) != 1 || got[0].Client.ID() != "antigravity" {
		t.Fatalf("Detect() = %v, want [antigravity] only", got)
	}
}

func TestParseClientsAndAliases(t *testing.T) {
	got, err := ParseClients("claude-code, agy, cursor, claude")
	if err != nil {
		t.Fatalf("ParseClients: %v", err)
	}
	ids := make([]string, len(got))
	for i, c := range got {
		ids[i] = c.ID()
	}
	if strings.Join(ids, ",") != "claude,antigravity,cursor" {
		t.Fatalf("ParseClients = %v, want [claude antigravity cursor]", ids)
	}

	all, err := ParseClients("all")
	if err != nil {
		t.Fatalf("ParseClients(all): %v", err)
	}
	if len(all) != len(All()) {
		t.Fatalf("ParseClients(all) returned %d clients, want %d", len(all), len(All()))
	}

	if _, err := ParseClients("bogus"); err == nil {
		t.Fatal("ParseClients(bogus) = nil, want error")
	}
}

func TestEveryClientEnsureHookIsIdempotentAndClearsPending(t *testing.T) {
	for _, c := range All() {
		t.Run(c.ID(), func(t *testing.T) {
			dir := t.TempDir()
			if !c.HookPending(dir) {
				t.Fatalf("%s: HookPending = false in empty dir, want true", c.ID())
			}

			changed, err := c.EnsureHook(dir)
			if err != nil {
				t.Fatalf("%s: first EnsureHook: %v", c.ID(), err)
			}
			if !changed {
				t.Fatalf("%s: first EnsureHook reported changed = false", c.ID())
			}
			if c.HookPending(dir) {
				t.Fatalf("%s: HookPending = true after EnsureHook", c.ID())
			}

			path := filepath.Join(dir, c.ConfigRel())
			first, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%s: read %s: %v", c.ID(), path, err)
			}

			changed, err = c.EnsureHook(dir)
			if err != nil {
				t.Fatalf("%s: second EnsureHook: %v", c.ID(), err)
			}
			if changed {
				t.Fatalf("%s: second EnsureHook reported changed = true", c.ID())
			}
			second, _ := os.ReadFile(path)
			if string(first) != string(second) {
				t.Fatalf("%s: not byte-identical on second run", c.ID())
			}
		})
	}
}

func TestJSONClientsPreserveUserKeysAndRefuseBrokenJSON(t *testing.T) {
	jsonClients := []struct {
		id       string
		existing string
	}{
		{"claude", `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"./done"}]}]}}`},
		{"cursor", `{"version":1,"hooks":{"beforeShellExecution":[{"command":"./guard.sh"}]}}`},
		{"gemini", `{"theme":"dark","hooks":{"AfterAgent":[{"hooks":[{"type":"command","command":"./after.sh"}]}]}}`},
		{"codex", `{"description":"custom","hooks":{"Stop":[{"hooks":[{"type":"command","command":"./stop.sh"}]}]}}`},
		{"antigravity", `{"lint-checker":{"PostToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./lint.sh"}]}]}}`},
	}

	for _, tc := range jsonClients {
		t.Run(tc.id+"/merge", func(t *testing.T) {
			c, ok := ByID(tc.id)
			if !ok {
				t.Fatalf("unknown client %s", tc.id)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, c.ConfigRel())
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.existing), 0644); err != nil {
				t.Fatal(err)
			}

			changed, err := c.EnsureHook(dir)
			if err != nil {
				t.Fatalf("EnsureHook: %v", err)
			}
			if !changed {
				t.Fatal("EnsureHook reported no change")
			}

			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var parsed map[string]any
			if err := json.Unmarshal(raw, &parsed); err != nil {
				t.Fatalf("written file is not valid JSON: %v\n%s", err, raw)
			}
			if !strings.Contains(string(raw), "devstack prime") {
				t.Errorf("written file missing devstack prime:\n%s", raw)
			}
			// Spot-check that existing user content survived.
			var orig map[string]any
			_ = json.Unmarshal([]byte(tc.existing), &orig)
			for k := range orig {
				if _, exists := parsed[k]; !exists {
					t.Errorf("existing key %q was lost:\n%s", k, raw)
				}
			}
		})

		t.Run(tc.id+"/broken-json", func(t *testing.T) {
			c, _ := ByID(tc.id)
			dir := t.TempDir()
			path := filepath.Join(dir, c.ConfigRel())
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			broken := "{ not json\n"
			if err := os.WriteFile(path, []byte(broken), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := c.EnsureHook(dir); err == nil {
				t.Fatal("EnsureHook = nil for broken JSON, want error")
			}
			got, _ := os.ReadFile(path)
			if string(got) != broken {
				t.Fatalf("broken file was overwritten:\n%s", got)
			}
		})
	}
}

func TestFormatPrimeEncodesEachClientEnvelope(t *testing.T) {
	body := "hello workspace"

	t.Run("plain", func(t *testing.T) {
		out, err := FormatPrime("plain", body)
		if err != nil || string(out) != "hello workspace\n" {
			t.Fatalf("plain = %q, %v", out, err)
		}
	})

	t.Run("claude-and-gemini", func(t *testing.T) {
		for _, f := range []string{"claude", "gemini"} {
			out, err := FormatPrime(f, body)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			var parsed struct {
				HookSpecificOutput struct {
					HookEventName     string `json:"hookEventName"`
					AdditionalContext string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out, &parsed); err != nil {
				t.Fatalf("%s unmarshal: %v", f, err)
			}
			if parsed.HookSpecificOutput.HookEventName != "SessionStart" || parsed.HookSpecificOutput.AdditionalContext != body {
				t.Fatalf("%s parsed = %+v", f, parsed)
			}
		}
	})

	t.Run("cursor", func(t *testing.T) {
		out, err := FormatPrime("cursor", body)
		if err != nil {
			t.Fatalf("cursor: %v", err)
		}
		var parsed struct {
			AdditionalContext string `json:"additional_context"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("cursor unmarshal: %v", err)
		}
		if parsed.AdditionalContext != body {
			t.Fatalf("cursor parsed = %+v", parsed)
		}
	})

	t.Run("antigravity", func(t *testing.T) {
		out, err := FormatPrime("antigravity", body)
		if err != nil {
			t.Fatalf("antigravity: %v", err)
		}
		var parsed struct {
			InjectSteps []struct {
				SystemMessage struct {
					SystemMessage string `json:"systemMessage"`
				} `json:"systemMessage"`
			} `json:"injectSteps"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("antigravity unmarshal: %v", err)
		}
		if len(parsed.InjectSteps) != 1 || parsed.InjectSteps[0].SystemMessage.SystemMessage != body {
			t.Fatalf("antigravity parsed = %+v", parsed)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		if _, err := FormatPrime("nope", body); err == nil {
			t.Fatal("FormatPrime(nope) = nil, want error")
		}
	})
}
