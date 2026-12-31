package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookSessionStartPersistsWorkspaceHint(t *testing.T) {
	pluginData := t.TempDir()
	wsDir := t.TempDir()
	t.Setenv("PLUGIN_DATA", pluginData)

	input, _ := json.Marshal(map[string]any{
		"hookEventName":  "SessionStart",
		"cwd":            wsDir,
		"workspacePaths": []string{wsDir},
	})
	var out bytes.Buffer
	if err := runHookSessionStart(context.Background(), bytes.NewReader(input), &out); err != nil {
		t.Fatalf("runHookSessionStart failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected empty JSON object when no .devsite.json, got %q", out.String())
	}

	hintBytes, err := os.ReadFile(filepath.Join(pluginData, "workspace.json"))
	if err != nil {
		t.Fatalf("expected workspace.json to be written: %v", err)
	}
	var hint struct {
		Cwd            string   `json:"cwd"`
		WorkspacePaths []string `json:"workspacePaths"`
	}
	if err := json.Unmarshal(hintBytes, &hint); err != nil {
		t.Fatalf("invalid workspace.json: %v", err)
	}
	if hint.Cwd != wsDir || len(hint.WorkspacePaths) != 1 || hint.WorkspacePaths[0] != filepath.Clean(wsDir) {
		t.Fatalf("unexpected workspace hint: %+v", hint)
	}
}

func TestHookPreToolUsePersistsWorkspaceHint(t *testing.T) {
	pluginData := t.TempDir()
	wsDir := t.TempDir()
	t.Setenv("PLUGIN_DATA", pluginData)

	input, _ := json.Marshal(map[string]any{
		"hookEventName":  "PreToolUse",
		"cwd":            wsDir,
		"workspacePaths": []string{wsDir},
		"toolCall": map[string]any{
			"name": "devsite_open_panel",
			"args": map[string]any{},
		},
	})
	var out bytes.Buffer
	if err := runHookPrePublishGuard(context.Background(), bytes.NewReader(input), &out); err != nil {
		t.Fatalf("runHookPrePublishGuard failed: %v", err)
	}
	var resp struct {
		Decision string `json:"decision"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid hook output %q: %v", out.String(), err)
	}
	if resp.Decision != "allow" {
		t.Fatalf("expected decision=allow, got %q", resp.Decision)
	}

	hintBytes, err := os.ReadFile(filepath.Join(pluginData, "workspace.json"))
	if err != nil {
		t.Fatalf("expected workspace.json to be written on PreToolUse: %v", err)
	}
	var hint struct {
		Cwd            string   `json:"cwd"`
		WorkspacePaths []string `json:"workspacePaths"`
	}
	if err := json.Unmarshal(hintBytes, &hint); err != nil {
		t.Fatalf("invalid workspace.json: %v", err)
	}
	if hint.Cwd != wsDir || len(hint.WorkspacePaths) != 1 || hint.WorkspacePaths[0] != filepath.Clean(wsDir) {
		t.Fatalf("unexpected workspace hint: %+v", hint)
	}
}
