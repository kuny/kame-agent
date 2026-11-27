package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentContinuesAfterToolError(t *testing.T) {
	calls := 0
	finalAnswer := "Europe/Parisは未対応のため取得できません。"

	fakeChat := func(
		messages []Message,
		allowTools bool,
	) (Message, error) {
		calls++

		if !allowTools {
			t.Fatal("今回の判断ではツールが許可されるはずです")
		}

		// 最初の判断では、不正な引数を要求する。
		if calls == 1 {
			var call ToolCall
			call.Function.Name = "get_current_time"
			call.Function.Arguments = json.RawMessage(
				`{"timezone":"Europe/Paris"}`,
			)

			return Message{
				Role:      "assistant",
				ToolCalls: []ToolCall{call},
			}, nil
		}

		if calls != 2 {
			t.Fatalf("想定外の判断回数: %d", calls)
		}

		// 次の判断に、ツールの失敗結果が届くことを確認する。
		if len(messages) != 3 {
			t.Fatalf("履歴数: got=%d want=3", len(messages))
		}

		toolMessage := messages[2]
		if toolMessage.Role != "tool" ||
			toolMessage.ToolName != "get_current_time" {
			t.Fatalf("ツール結果の履歴が不正です: %+v", toolMessage)
		}

		var result ToolResult
		if err := json.Unmarshal(
			[]byte(toolMessage.Content), &result,
		); err != nil {
			t.Fatalf("結果がJSONではありません: %v", err)
		}

		if result.OK || result.Error == "" {
			t.Fatalf("失敗結果が渡されていません: %+v", result)
		}

		t.Logf("次の判断に届いたエラー: %s", result.Error)

		return Message{
			Role:    "assistant",
			Content: finalAnswer,
		}, nil
	}

	history, err := runAgentWithChat([]Message{
		{
			Role:    "user",
			Content: "Europe/Parisの現在時刻を教えてください。",
		},
	}, fakeChat)
	if err != nil {
		t.Fatalf("エージェントが途中終了しました: %v", err)
	}

	if calls != 2 {
		t.Fatalf("判断回数: got=%d want=2", calls)
	}
	if len(history) != 4 {
		t.Fatalf("最終履歴数: got=%d want=4", len(history))
	}

	last := history[3]
	if last.Role != "assistant" || last.Content != finalAnswer {
		t.Fatalf("最終回答が履歴にありません: %+v", last)
	}
}

func TestAgentStopsAtStepLimit(t *testing.T) {
	calls := 0

	var call ToolCall
	call.Function.Name = "get_current_time"
	call.Function.Arguments = json.RawMessage(
		`{"timezone":"Europe/Paris"}`,
	)

	fakeChat := func(
		_ []Message,
		allowTools bool,
	) (Message, error) {
		calls++

		if calls > 5 {
			t.Fatal("判断回数の上限を超えて呼ばれました")
		}

		if calls == 5 && allowTools {
			t.Fatal("最後の判断でツールが許可されています")
		}

		// ツールが外されても、要求を出し続けるモデルを再現する。
		return Message{
			Role:      "assistant",
			ToolCalls: []ToolCall{call},
		}, nil
	}

	history, err := runAgentWithChat([]Message{
		{
			Role:    "user",
			Content: "Europe/Parisの現在時刻を教えてください。",
		},
	}, fakeChat)

	if err == nil {
		t.Fatal("要求を繰り返しているのに、正常終了しました")
	}
	if !strings.Contains(err.Error(), "判断回数の上限") {
		t.Fatalf("想定外のエラーです: %v", err)
	}
	if calls != 5 {
		t.Fatalf("判断回数: got=%d want=5", calls)
	}

	// user 1件 + 実行した4回分の要求・結果。
	// 5回目の拒否した要求は履歴に追加しない。
	if len(history) != 9 {
		t.Fatalf("履歴数: got=%d want=9", len(history))
	}
	if history[len(history)-1].Role != "tool" {
		t.Fatal("拒否した要求が履歴に残っている可能性があります")
	}

	t.Logf("期待どおり停止しました: %v", err)
}

func TestAgentStopsAtToolCallLimit(t *testing.T) {
	calls := 0

	var call ToolCall
	call.Function.Name = "get_current_time"
	call.Function.Arguments = json.RawMessage(
		`{"timezone":"Europe/Paris"}`,
	)

	fakeChat := func(
		_ []Message,
		_ bool,
	) (Message, error) {
		calls++

		if calls > 2 {
			t.Fatal("上限超過後もモデルが呼ばれました")
		}

		count := 1
		if calls == 1 {
			count = 8
		}

		requests := make([]ToolCall, count)
		for i := range requests {
			requests[i] = call
		}

		return Message{
			Role:      "assistant",
			ToolCalls: requests,
		}, nil
	}

	history, err := runAgentWithChat([]Message{
		{
			Role:    "user",
			Content: "時刻取得を繰り返してください。",
		},
	}, fakeChat)

	if err == nil {
		t.Fatal("9件目の要求が拒否されませんでした")
	}
	if !strings.Contains(err.Error(), "ツール実行回数の上限8回") {
		t.Fatalf("想定外のエラーです: %v", err)
	}
	if calls != 2 {
		t.Fatalf("判断回数: got=%d want=2", calls)
	}

	// user 1件 + assistantの要求1件 + toolの結果8件。
	// 9件目を含む要求は、履歴に追加しない。
	if len(history) != 10 {
		t.Fatalf("履歴数: got=%d want=10", len(history))
	}

	for i, message := range history[2:] {
		if message.Role != "tool" {
			t.Fatalf("結果%dがtoolではありません", i+1)
		}

		var result ToolResult
		if err := json.Unmarshal(
			[]byte(message.Content), &result,
		); err != nil {
			t.Fatalf("結果%dがJSONではありません: %v", i+1, err)
		}
		if result.OK || result.Error == "" {
			t.Fatalf("結果%dに失敗内容がありません: %+v", i+1, result)
		}
	}

	t.Logf("期待どおり9件目を拒否しました: %v", err)
}
