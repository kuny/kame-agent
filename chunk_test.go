package main

import "testing"

func TestChunkMarkdown(t *testing.T) {
	text := `# かめさんエージェント

ローカルで動くAIです。

## 使用モデル

回答にはQwen3:8bを使います。

### 埋め込み

EmbeddingGemmaを使います。

## 実行環境

MacBook Air M2、メモリ24GBです。
`

	want := []string{
		"# かめさんエージェント\n\nローカルで動くAIです。",
		"# かめさんエージェント\n\n## 使用モデル\n\n回答にはQwen3:8bを使います。",
		"# かめさんエージェント\n\n## 使用モデル\n\n### 埋め込み\n\nEmbeddingGemmaを使います。",
		"# かめさんエージェント\n\n## 実行環境\n\nMacBook Air M2、メモリ24GBです。",
	}

	got := chunkMarkdown(text)
	if len(got) != len(want) {
		t.Fatalf("チャンク数: got=%d want=%d", len(got), len(want))
	}

	for i, chunk := range got {
		t.Logf("チャンク %d:\n%s", i+1, chunk)
		if chunk != want[i] {
			t.Errorf("チャンク %d の内容が違います", i+1)
		}
	}
}
