package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// モデルを変えた場合は、質問と資料の両方を同じモデルで計算する。
const embeddingModel = "embeddinggemma"

const embeddingCacheVersion = 1
const embeddingCachePath = ".kame-cache/embeddings.json"

type embeddingCache struct {
	Version int                  `json:"version"`
	Model   string               `json:"model"`
	Vectors map[string][]float64 `json:"vectors"`
}

// embedFnを差し替えることで、Ollamaなしでも再利用と更新を検証できる。
func cachedEmbeddings(
	texts []string,
	path, model string,
	embedFn func([]string) ([][]float64, error),
) ([][]float64, error) {
	cache := embeddingCache{
		Version: embeddingCacheVersion,
		Model:   model,
		Vectors: make(map[string][]float64),
	}

	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		var saved embeddingCache
		if err := json.Unmarshal(data, &saved); err != nil {
			fmt.Println("埋め込みキャッシュ: JSONが壊れているため再計算します")
		} else if saved.Version == cache.Version && saved.Model == model && saved.Vectors != nil {
			cache = saved
		}
	case errors.Is(err, os.ErrNotExist):
		// 初回は空のキャッシュから始める。
	default:
		return nil, fmt.Errorf("埋め込みキャッシュの読み込み: %w", err)
	}

	keys := make([]string, len(texts))
	next := make(map[string][]float64)
	missing := make([]string, 0)
	missingKeys := make([]string, 0)
	pending := make(map[string]bool)

	for i, text := range texts {
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
		keys[i] = key
		if vector, ok := cache.Vectors[key]; ok && validEmbedding(vector) {
			next[key] = vector
		} else if !pending[key] {
			// 同じ本文が複数箇所にあっても、計算は一度だけ。
			pending[key] = true
			missing = append(missing, text)
			missingKeys = append(missingKeys, key)
		}
	}

	if len(missing) > 0 {
		vectors, err := embedFn(missing)
		if err != nil {
			return nil, fmt.Errorf("資料の埋め込み: %w", err)
		}
		if len(vectors) != len(missing) {
			return nil, fmt.Errorf("資料数と埋め込み数が一致しません")
		}
		for i, vector := range vectors {
			if !validEmbedding(vector) {
				return nil, fmt.Errorf("資料%dの埋め込みが不正です", i+1)
			}
			next[missingKeys[i]] = vector
		}
	}

	// 削除された資料のベクトルも取り除く。
	if len(missing) > 0 || len(next) != len(cache.Vectors) {
		cache.Vectors = next
		if err := saveEmbeddingCache(path, cache); err != nil {
			return nil, err
		}
	}

	result := make([][]float64, len(texts))
	for i, key := range keys {
		result[i] = next[key]
	}
	fmt.Printf("埋め込みキャッシュ: 再利用=%d 新規=%d\n", len(texts)-len(missing), len(missing))
	return result, nil
}

func validEmbedding(vector []float64) bool {
	var norm float64
	for _, value := range vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
		norm += value * value
	}
	return norm > 0 && !math.IsInf(norm, 0)
}

func saveEmbeddingCache(path string, cache embeddingCache) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("キャッシュ保存先の作成: %w", err)
	}
	f, err := os.CreateTemp(dir, ".embeddings-*.tmp")
	if err != nil {
		return fmt.Errorf("キャッシュ一時ファイルの作成: %w", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()

	if err := json.NewEncoder(f).Encode(cache); err != nil {
		return fmt.Errorf("キャッシュのJSON保存: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("キャッシュの保存完了: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("キャッシュの置き換え: %w", err)
	}
	return nil
}
