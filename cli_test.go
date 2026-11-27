package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, cfg Config) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent.json")
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCLIRestoresHistoryAndDiscardsFailedTurn(t *testing.T) {
	requests := make(chan ChatRequest, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		if r.URL.Path != "/ollama/api/chat" {
			t.Errorf("設定した接続先ではありません: %s", r.URL)
		}
		var request ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		requests <- request
		if request.Messages[len(request.Messages)-1].Content == "失敗させる" {
			http.Error(w, "test failure", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(ChatResponse{Message: Message{Role: "assistant", Content: "かめ吉ですね。"}})
	}))
	defer server.Close()
	cfg := defaultConfig()
	cfg.Model, cfg.OllamaURL = "file-model", server.URL+"/ollama"
	cfg.StateDir = filepath.Join(t.TempDir(), "state")
	path := writeTestConfig(t, cfg)
	run := func(input string, flags ...string) (string, string) {
		t.Helper()
		var output, errorOutput bytes.Buffer
		args := append([]string{"-config", path}, flags...)
		if err := runCLI(args, strings.NewReader(input), &output, &errorOutput); err != nil {
			t.Fatal(err)
		}
		return output.String(), errorOutput.String()
	}
	run("僕の呼び名はかめ吉です。\n/bye\n", "-model", "flag-model")
	first := <-requests
	if first.Model != "flag-model" || len(first.Messages) != 2 {
		t.Fatalf("初回のモデルまたは履歴が不正です: %+v", first)
	}
	output, errors := run("僕の呼び名は？\n/bye\n")
	second := <-requests
	if second.Model != "file-model" || len(second.Messages) != 4 || second.Messages[1].Content != first.Messages[1].Content {
		t.Fatalf("再起動後に履歴が引き継がれていません: %+v", second)
	}
	if errors != "" || !strings.Contains(output, "復元しました") {
		t.Fatalf("復元時の表示が不正です: %s %s", output, errors)
	}
	before, err := os.ReadFile(cfg.historyPath())
	if err != nil {
		t.Fatal(err)
	}
	_, errors = run("失敗させる\n/bye\n")
	<-requests
	after, err := os.ReadFile(cfg.historyPath())
	if err != nil || !bytes.Equal(before, after) || !strings.Contains(errors, "HTTP 500") {
		t.Fatalf("失敗したターンの扱いが不正です: %s %v", errors, err)
	}
	run("/new\n僕の呼び名は？\n/bye\n")
	fresh := <-requests
	if len(fresh.Messages) != 2 {
		t.Fatalf("/new後に古い会話が残っています: %+v", fresh.Messages)
	}
	output, errors = run("/bye\n", "-new")
	if errors != "" || strings.Contains(output, "復元しました") {
		t.Fatalf("-newで古い会話を復元しました: %s %s", output, errors)
	}
}

func TestCLIPersistsRAGAndUsesConfiguredEmbeddingModel(t *testing.T) {
	type embeddingRequest struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}
	batches := make(chan embeddingRequest, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		switch r.URL.Path {
		case "/api/embed":
			var request embeddingRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			batches <- request
			vectors := make([][]float64, len(request.Input))
			for i := range vectors {
				vectors[i] = []float64{1, 0}
			}
			json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
		case "/api/chat":
			json.NewEncoder(w).Encode(ChatResponse{Message: Message{Role: "assistant", Content: "プリンは730円です。"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := defaultConfig()
	cfg.EmbeddingModel, cfg.OllamaURL = "test-embedding", server.URL
	cfg.NotesDir, cfg.StateDir = filepath.Join(t.TempDir(), "notes"), filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(cfg.NotesDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.NotesDir, "cafe.md"), []byte("# 喫茶\n\nプリンは730円です。"), 0600); err != nil {
		t.Fatal(err)
	}
	path := writeTestConfig(t, cfg)
	for i := 0; i < 2; i++ {
		var output, errorOutput bytes.Buffer
		if err := runCLI([]string{"-config", path}, strings.NewReader("/rag プリンの値段は？\n/bye\n"), &output, &errorOutput); err != nil {
			t.Fatal(err)
		}
		if errorOutput.Len() != 0 {
			t.Fatal(errorOutput.String())
		}
	}
	close(batches)
	count := 0
	for request := range batches {
		count++
		if request.Model != "test-embedding" {
			t.Errorf("設定した埋め込みモデルを使っていません: %s", request.Model)
		}
	}
	if count != 3 {
		t.Fatalf("資料1回・質問2回の埋め込みが必要です: got=%d want=3", count)
	}
	history, err := loadHistory(cfg.historyPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 5 || history[1].Content != "プリンの値段は？" || history[2].Content != "プリンは730円です。" {
		t.Fatalf("RAGの質問・回答が履歴に保存されていません: %+v", history)
	}
}
