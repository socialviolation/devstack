package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/socialviolation/devstack/internal/agentclient"
)

func setTestDetector(t *testing.T, d agentclient.Detector) {
	t.Helper()
	prev := agentDetector
	agentDetector = d
	t.Cleanup(func() { agentDetector = prev })
}

func TestRunInitAllWithHooksWiresDetectedClients(t *testing.T) {
	baseRoot, _, baseServiceDir := setupBaseAndSiblingStack(t)
	t.Chdir(baseRoot)

	// Mark cursor in the workspace root and antigravity as installed.
	if err := os.MkdirAll(filepath.Join(baseRoot, ".cursor"), 0755); err != nil {
		t.Fatal(err)
	}
	setTestDetector(t, agentclient.Detector{
		Getenv: func(string) string { return "" },
		LookPath: func(name string) (string, error) {
			if name == "agy" {
				return "/usr/bin/agy", nil
			}
			return "", errors.New("not found")
		},
		HomeDir: func() (string, error) { return t.TempDir(), nil },
	})

	if err := runInitAllWithHooks(hookOptions{hooks: true}); err != nil {
		t.Fatalf("runInitAllWithHooks: %v", err)
	}

	for _, dir := range []string{baseRoot, baseServiceDir} {
		for _, rel := range []string{".cursor/hooks.json", ".agents/hooks.json"} {
			if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
				t.Errorf("expected %s to be written: %v", filepath.Join(dir, rel), err)
			}
		}
		// Claude was not detected, so it must not be written.
		if _, err := os.Stat(filepath.Join(dir, ".claude/settings.json")); !os.IsNotExist(err) {
			t.Errorf("unexpected .claude/settings.json in %s when claude was not detected", dir)
		}
	}
}

func TestRunInitAllWithClientsAllWiresEveryClient(t *testing.T) {
	baseRoot, _, baseServiceDir := setupBaseAndSiblingStack(t)
	t.Chdir(baseRoot)

	setTestDetector(t, agentclient.Detector{
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		HomeDir:  func() (string, error) { return t.TempDir(), nil },
	})

	if err := runInitAllWithHooks(hookOptions{clientsFlag: "all"}); err != nil {
		t.Fatalf("runInitAllWithHooks(--clients=all): %v", err)
	}

	for _, dir := range []string{baseRoot, baseServiceDir} {
		for _, c := range agentclient.All() {
			if c.HookPending(dir) {
				t.Errorf("%s hook still pending in %s after --clients=all", c.ID(), dir)
			}
		}
	}
}

func TestDoctorRecognizesAnyWiredAgentClient(t *testing.T) {
	dir := t.TempDir()
	if !hookPending(dir) {
		t.Fatal("hookPending = false in empty dir, want true")
	}
	cursor, _ := agentclient.ByID("cursor")
	if _, err := cursor.EnsureHook(dir); err != nil {
		t.Fatalf("cursor.EnsureHook: %v", err)
	}
	if hookPending(dir) {
		t.Fatal("hookPending = true after wiring cursor hook, want false")
	}
}
