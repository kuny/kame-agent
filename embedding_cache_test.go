package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEmbeddingCacheReusesAndUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", "embeddings.json")
	var batches [][]string
	fakeEmbed := func(texts []string) ([][]float64, error) {
		batches = append(batches, append([]string(nil), texts...))
		vectors := make([][]float64, len(texts))
		for i, text := range texts {
			vectors[i] = []float64{float64(len(text)), 1}
		}
		return vectors, nil
	}
	run := func(texts []string, model string) [][]float64 {
		t.Helper()
		vectors, err := cachedEmbeddings(texts, path, model, fakeEmbed)
		if err != nil {
			t.Fatal(err)
		}
		for i, text := range texts {
			want := []float64{float64(len(text)), 1}
			if !reflect.DeepEqual(vectors[i], want) {
				t.Fatalf("%qのベクトル: got=%v want=%v", text, vectors[i], want)
			}
		}
		return vectors
	}

	run([]string{"alpha", "beta", "alpha"}, "model-a")
	// 関数の呼び直しでもディスクから読み戻せる。順序も対応する。
	run([]string{"beta", "alpha"}, "model-a")
	// 変更された本文だけを計算する。
	run([]string{"beta", "updated alpha"}, "model-a")
	// 削除ではAPIを呼ばない。キャッシュからも取り除く。
	run([]string{"beta"}, "model-a")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved embeddingCache
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Vectors) != 1 {
		t.Fatalf("削除した資料がキャッシュに残っています: %d件", len(saved.Vectors))
	}
	// 同じ本文でも、モデルが変われば再計算する。
	run([]string{"beta"}, "model-b")

	wantBatches := [][]string{{"alpha", "beta"}, {"updated alpha"}, {"beta"}}
	if !reflect.DeepEqual(batches, wantBatches) {
		t.Fatalf("埋め込みAPIへの入力: got=%v want=%v", batches, wantBatches)
	}
}

func TestEmbeddingCacheDoesNotSaveFailedBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "embeddings.json")
	good := func(texts []string) ([][]float64, error) {
		return [][]float64{{1, 0}}, nil
	}
	if _, err := cachedEmbeddings([]string{"old"}, path, "model", good); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("API unavailable")
	_, err = cachedEmbeddings([]string{"old", "new"}, path, "model",
		func([]string) ([][]float64, error) { return nil, failure })
	if !errors.Is(err, failure) {
		t.Fatalf("APIの失敗が返されていません: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("計算に失敗したのに既存キャッシュが更新されました")
	}
}

func TestEmbeddingCacheRebuildsCorruptJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "embeddings.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err := cachedEmbeddings([]string{"note"}, path, "model",
		func([]string) ([][]float64, error) {
			called = true
			return [][]float64{{1, 0}}, nil
		})
	if err != nil || !called {
		t.Fatalf("壊れたキャッシュを再計算できません: called=%v err=%v", called, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !json.Valid(data) {
		t.Fatalf("有効なJSONに置き換わっていません: %v", err)
	}
}

type embeddingRoundTripper func(*http.Request) (*http.Response, error)

func (f embeddingRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// 実際の検索関数を通し、資料の再利用・質問の再計算・更新・削除を確認する。
func TestSearchNotesUsesEmbeddingCache(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("notes", 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join("notes", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("cafe.md", "# 喫茶\n\nプリンは730円です。")
	write("library.md", "# 図書室\n\n本は3冊まで借りられます。")

	var batches [][]string
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = embeddingRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/embed" {
			t.Fatalf("想定外のAPI: %s", r.URL)
		}
		defer r.Body.Close()
		var input struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Fatal(err)
		}
		if input.Model != embeddingModel {
			t.Fatalf("質問と資料でモデルが一致しません: %s", input.Model)
		}
		batches = append(batches, input.Input)
		vectors := make([][]float64, len(input.Input))
		for i, text := range input.Input {
			if strings.Contains(text, "プリン") {
				vectors[i] = []float64{1, 0}
			} else {
				vectors[i] = []float64{0, 1}
			}
		}
		body, err := json.Marshal(map[string]any{"embeddings": vectors})
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})

	search := func(question string) string {
		t.Helper()
		result, err := searchNotesByEmbedding(question)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	search("プリンの値段は？")
	if len(batches) != 2 || len(batches[0]) != 2 || len(batches[1]) != 1 {
		t.Fatalf("初回は資料2件と質問1件を計算するはずです: %v", batches)
	}
	batches = nil
	result := search("本は何冊？")
	if len(batches) != 1 || !reflect.DeepEqual(batches[0], []string{"本は何冊？"}) {
		t.Fatalf("2回目に資料を再計算しています: %v", batches)
	}
	if strings.Index(result, "library.md") > strings.Index(result, "cafe.md") {
		t.Fatal("質問のベクトルを使った並び順になっていません")
	}

	write("cafe.md", "# 喫茶\n\nプリンは800円です。")
	batches = nil
	result = search("プリンの値段は？")
	if len(batches) != 2 || len(batches[0]) != 1 || !strings.Contains(batches[0][0], "800円") {
		t.Fatalf("変更した資料だけを再計算するはずです: %v", batches)
	}
	if strings.Contains(result, "730円") || !strings.Contains(result, "800円") {
		t.Fatal("変更前の本文が検索結果に残っています")
	}
	if err := os.Remove("notes/cafe.md"); err != nil {
		t.Fatal(err)
	}
	batches = nil
	result = search("本は何冊？")
	if len(batches) != 1 || strings.Contains(result, "cafe.md") {
		t.Fatalf("削除後の検索が不正です: batches=%v result=%s", batches, result)
	}
}
