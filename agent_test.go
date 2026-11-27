package main

import (
	"encoding/json"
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
