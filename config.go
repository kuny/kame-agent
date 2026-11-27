package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Model          string `json:"model"`
	EmbeddingModel string `json:"embedding_model"`
	OllamaURL      string `json:"ollama_url"`
	NotesDir       string `json:"notes_dir"`
	StateDir       string `json:"state_dir"`
	MCP            bool   `json:"mcp"`
	MCPServer      string `json:"mcp_server"`
}

func defaultConfig() Config {
	return Config{
		Model: "qwen3:8b", EmbeddingModel: embeddingModel,
		OllamaURL: "http://localhost:11434", NotesDir: "notes",
		StateDir: ".kame-cache", MCPServer: "./bin/kame-mcp-server",
	}
}

var appConfig = defaultConfig()

func (c Config) historyPath() string   { return filepath.Join(c.StateDir, "history.json") }
func (c Config) embeddingPath() string { return filepath.Join(c.StateDir, "embeddings.json") }

type startupOptions struct{ NewConversation bool }

func parseConfig(args []string, output io.Writer) (Config, startupOptions, error) {
	fs := flag.NewFlagSet("kame-agent", flag.ContinueOnError)
	fs.SetOutput(output)
	path := fs.String("config", "kame-agent.json", "設定ファイル")
	model := fs.String("model", "", "回答モデルを上書きする")
	notes := fs.String("notes", "", "資料ディレクトリを上書きする")
	useMCP := fs.Bool("mcp", false, "MCP接続を有効にする。-mcp=falseで無効化")
	server := fs.String("mcp-server", "", "MCPサーバー実行ファイルを上書きする")
	fresh := fs.Bool("new", false, "保存履歴を引き継がず、新しい会話を始める")
	if err := fs.Parse(args); err != nil {
		return Config{}, startupOptions{}, err
	}
	if fs.NArg() != 0 {
		return Config{}, startupOptions{}, fmt.Errorf("未対応の起動引数: %s", strings.Join(fs.Args(), " "))
	}
	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
	cfg := defaultConfig()
	data, err := os.ReadFile(*path)
	if err == nil {
		if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			return Config{}, startupOptions{}, fmt.Errorf("設定はJSONオブジェクトで指定してください")
		}
		if err := decodeJSON(data, &cfg); err != nil {
			return Config{}, startupOptions{}, fmt.Errorf("設定のJSON解析: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) || visited["config"] {
		return Config{}, startupOptions{}, fmt.Errorf("設定の読み込み: %w", err)
	}
	base, err := filepath.Abs(filepath.Dir(*path))
	if err != nil {
		return Config{}, startupOptions{}, err
	}
	resolve := func(p string) string {
		if strings.TrimSpace(p) == "" {
			return ""
		}
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(base, p)
	}
	cfg.NotesDir, cfg.StateDir, cfg.MCPServer = resolve(cfg.NotesDir), resolve(cfg.StateDir), resolve(cfg.MCPServer)
	if visited["model"] {
		cfg.Model = *model
	}
	if visited["notes"] {
		cfg.NotesDir, err = filepath.Abs(*notes)
		if err != nil || strings.TrimSpace(*notes) == "" {
			return Config{}, startupOptions{}, fmt.Errorf("-notesには資料ディレクトリを指定してください")
		}
	}
	if visited["mcp"] {
		cfg.MCP = *useMCP
	}
	if visited["mcp-server"] {
		if strings.TrimSpace(*server) == "" {
			return Config{}, startupOptions{}, fmt.Errorf("-mcp-serverには実行ファイルを指定してください")
		}
		cfg.MCPServer, err = filepath.Abs(*server)
		if err != nil {
			return Config{}, startupOptions{}, err
		}
	}
	cfg.Model, cfg.EmbeddingModel = strings.TrimSpace(cfg.Model), strings.TrimSpace(cfg.EmbeddingModel)
	cfg.OllamaURL = strings.TrimRight(strings.TrimSpace(cfg.OllamaURL), "/")
	if cfg.Model == "" || cfg.EmbeddingModel == "" || strings.TrimSpace(cfg.NotesDir) == "" || strings.TrimSpace(cfg.StateDir) == "" {
		return Config{}, startupOptions{}, fmt.Errorf("モデル名・資料ディレクトリ・保存先は空にできません")
	}
	u, err := url.Parse(cfg.OllamaURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return Config{}, startupOptions{}, fmt.Errorf("ollama_urlにはhttp(s)の接続先URLを指定してください")
	}
	if cfg.MCP && strings.TrimSpace(cfg.MCPServer) == "" {
		return Config{}, startupOptions{}, fmt.Errorf("MCP接続にはmcp_serverの指定が必要です")
	}
	return cfg, startupOptions{NewConversation: *fresh}, nil
}

func decodeJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("JSONの末尾に余分なデータがあります")
	}
	return nil
}
