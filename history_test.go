package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHistoryRoundTripWithTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "history.json")
	var call ToolCall
	call.Function.Name = "get_current_time"
	call.Function.Arguments = json.RawMessage(`{"timezone":"UTC"}`)
	messages := []Message{
		{Role: "system", Content: "以前のsystem指示"},
		{Role: "user", Content: "僕の呼び名はかめ吉です。"},
		{Role: "assistant", Content: "かめ吉さんですね。"},
		{Role: "user", Content: "UTCの時刻は？"},
		{Role: "assistant", ToolCalls: []ToolCall{call}},
		{Role: "tool", ToolName: "get_current_time", Content: `{"ok":true,"data":"2026-11-27T12:00:00Z"}`},
		{Role: "assistant", Content: "取得した時刻です。"},
	}
	if err := saveHistory(path, messages); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded[0], newConversation()[0]) || !reflect.DeepEqual(loaded[1:], messages[1:]) {
		t.Fatalf("履歴の復元が不正です: %+v", loaded)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("保存ファイルの権限が不正です: %v %v", info, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveHistory(path, messages[:len(messages)-1]); err == nil {
		t.Fatal("回答が完了していない履歴を保存できました")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("失敗した保存で既存履歴が変更されました")
	}
}

func TestHistoryRejectsCorruptOrIncompleteData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	for _, data := range []string{
		`{broken`,
		`{"version":2,"messages":[]}`,
		`{"version":1,"messages":[{"role":"system","content":"保存された指示"}]}`,
		`{"version":1,"messages":[{"role":"user","content":"未完了"}]}`,
		`{"version":1,"messages":[{"role":"tool","tool_name":"orphan"}]}`,
		`{"version":1,"messages":[]} {}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadHistory(path); err == nil {
			t.Errorf("不正な履歴を復元できました: %s", data)
		}
		stored, err := os.ReadFile(path)
		if err != nil || string(stored) != data {
			t.Fatal("読み込み失敗時に元の履歴が変更されました")
		}
	}
}

func TestAtomicWritePreservesExistingFileOnEncodeError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := writeJSONAtomic(path, map[string]string{"data": "original"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(path, func() {}); err == nil {
		t.Fatal("JSON変換できない値の保存が成功しました")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("保存失敗で既存ファイルが壊れました")
	}
}
