package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func embed(texts []string) ([][]float64, error) {
	input := struct {
		Model    string   `json:"model"`
		Input    []string `json:"input"`
		Truncate bool     `json:"truncate"`
	}{
		Model:    appConfig.EmbeddingModel,
		Input:    texts,
		Truncate: false,
	}

	body, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Post(
		appConfig.OllamaURL+"/api/embed",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("埋め込みAPIへの接続: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if err != nil {
			return nil, fmt.Errorf("エラー本文の読み取り: %w", err)
		}
		return nil, fmt.Errorf("HTTP %s: %s", resp.Status, detail)
	}

	var result struct {
		Embeddings [][]float64 `json:"embeddings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("埋め込みJSONの解析: %w", err)
	}

	if len(result.Embeddings) != len(texts) {
		return nil, fmt.Errorf("入力数とベクトル数が一致しません")
	}

	return result.Embeddings, nil
}

func cosineSimilarity(a, b []float64) (float64, error) {
	if len(a) == 0 || len(a) != len(b) {
		return 0, fmt.Errorf("ベクトルの次元数が不正です")
	}

	var dot, normA, normB float64

	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	if normA == 0 || normB == 0 {
		return 0, fmt.Errorf("ゼロベクトルは比較できません")
	}

	return dot / (math.Sqrt(normA) * math.Sqrt(normB)), nil
}

func compareExample() error {
	texts := []string{
		"task: search result | query: スイーツの値段はいくらですか？",
		"title: かめさん喫茶 | text: かめ吉プリンの価格は730円です。",
		"title: かめさん図書室 | text: 本は1人3冊まで借りられます。",
	}

	vectors, err := embed(texts)
	if err != nil {
		return err
	}

	fmt.Println("ベクトルの次元数:", len(vectors[0]))

	labels := []string{"プリンの資料", "図書室の資料"}

	for i, label := range labels {
		score, err := cosineSimilarity(vectors[0], vectors[i+1])
		if err != nil {
			return err
		}
		fmt.Printf("%sとの類似度: %.4f\n", label, score)
	}

	return nil
}

func searchNotesByEmbedding(question string) (string, error) {
	type candidate struct {
		name   string
		number int
		text   string
		score  float64
	}

	paths, err := filepath.Glob(filepath.Join(appConfig.NotesDir, "*.md"))
	if err != nil {
		return "", err
	}

	var candidates []candidate

	// 資料だけをキャッシュする。質問は毎回別に埋め込む。
	var texts []string

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}

		for i, chunk := range chunkMarkdown(string(data)) {
			if strings.TrimSpace(chunk) == "" {
				continue
			}

			candidates = append(candidates, candidate{
				name:   filepath.Base(path),
				number: i + 1,
				text:   chunk,
			})
			texts = append(texts, chunk)
		}
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("検索できるチャンクがありません")
	}

	vectors, err := cachedEmbeddings(texts, appConfig.embeddingPath(), appConfig.EmbeddingModel, embed)
	if err != nil {
		return "", err
	}
	if len(vectors) != len(texts) {
		return "", fmt.Errorf(
			"埋め込み数が一致しません: got=%d want=%d",
			len(vectors), len(texts),
		)
	}
	queryVectors, err := embed([]string{question})
	if err != nil {
		return "", fmt.Errorf("質問の埋め込み: %w", err)
	}

	for i := range candidates {
		score, err := cosineSimilarity(queryVectors[0], vectors[i])
		if err != nil {
			return "", fmt.Errorf(
				"%s チャンク%d: %w",
				candidates[i].name, candidates[i].number, err,
			)
		}
		candidates[i].score = score
	}

	// 類似度の高い順。同点なら元の順序を保つ。
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	count := 3
	if len(candidates) < count {
		count = len(candidates)
	}

	var documents strings.Builder

	for _, c := range candidates[:count] {
		// 検索結果を確認するためのログ。
		fmt.Printf(
			"検索: %s チャンク%d 類似度=%.4f\n",
			c.name, c.number, c.score,
		)

		fmt.Fprintf(
			&documents,
			"<document name=%q chunk=\"%d\">\n%s\n</document>\n\n",
			c.name, c.number, c.text,
		)
	}

	return documents.String(), nil
}
