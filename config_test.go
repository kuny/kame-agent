package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigFileAndFlagPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("settings", 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "settings", "agent.json")
	data := `{"model":"file-model","embedding_model":"file-embedding","mcp":true,"notes_dir":"documents","state_dir":"state","mcp_server":"bin/server"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, options, err := parseConfig([]string{
		"-config", path, "-model", "flag-model", "-notes", "cli-notes", "-mcp=false", "-new",
	}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "flag-model" || cfg.EmbeddingModel != "file-embedding" || cfg.MCP || !options.NewConversation {
		t.Fatalf("設定の優先順位が不正です: %+v %+v", cfg, options)
	}
	if cfg.NotesDir != filepath.Join(dir, "cli-notes") || cfg.StateDir != filepath.Join(dir, "settings/state") || cfg.MCPServer != filepath.Join(dir, "settings/bin/server") {
		t.Fatalf("相対パスの解決が不正です: %+v", cfg)
	}
}

func TestConfigMissingDefaultAndInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, _, err := parseConfig(nil, io.Discard); err != nil {
		t.Fatalf("設定なしの初回起動に失敗しました: %v", err)
	}
	if _, _, err := parseConfig([]string{"-config", "missing.json"}, io.Discard); err == nil {
		t.Fatal("明示した設定ファイルがないのに成功しました")
	}
	for _, input := range []string{
		`{"modle":"typo"}`, `{"model":""}`, `{"embedding_model":""}`,
		`{"notes_dir":" "}`, `{"state_dir":""}`, `{"ollama_url":"localhost:11434"}`,
		`{"ollama_url":"http://localhost?x=1"}`, `{"mcp":true,"mcp_server":""}`,
		`null`, `{} {}`, `{broken`,
	} {
		if err := os.WriteFile("invalid.json", []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := parseConfig([]string{"-config", "invalid.json"}, io.Discard); err == nil {
			t.Errorf("不正な設定が受け付けられました: %s", input)
		}
	}
}
