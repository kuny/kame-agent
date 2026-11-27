package main

import (
	"encoding/json"
    "fmt"
)

type ToolResult struct {
    OK    bool   `json:"ok"`
    Data  string `json:"data,omitempty"`
    Error string `json:"error,omitempty"`
}

// messagesには、今回のuserメッセージまで追加して渡す。
// func runAgent(messages []Message) ([]Message, error) {
	// const maxSteps = 5

// 通常の実行では、本物のchatを使う。
func runAgent(messages []Message) ([]Message, error) {
    return runAgentWithChat(messages, chat)
}

// 判断に使う関数を、引数で受け取る。
func runAgentWithChat(
    messages []Message,
    chatFn func([]Message, bool) (Message, error),
) ([]Message, error) {
    const maxSteps = 5

	const maxToolCalls = 8

	toolCalls := 0

	for step := 1; step <= maxSteps; step++ {
		// 最後の判断ではツールを外し、回答を求める。
		allowTools := step < maxSteps

		fmt.Printf("[agent] 判断 %d/%d\n", step, maxSteps)

		reply, err := chat(messages, allowTools)
		if err != nil {
			return messages, fmt.Errorf("判断%d: %w", step, err)
		}

		// ツール要求がなければ、最終回答として終了する。
		if len(reply.ToolCalls) == 0 {
			messages = append(messages, reply)
			return messages, nil
		}

		// 上限を超える要求は、履歴追加・実行の前に止める。
		if !allowTools {
			return messages, fmt.Errorf(
				"判断回数の上限に達しました",
			)
		}
		if len(reply.ToolCalls) > maxToolCalls-toolCalls {
			return messages, fmt.Errorf(
				"ツール実行回数の上限%d回を超える要求です",
				maxToolCalls,
			)
		}

		// モデルが返したツール要求を、そのまま履歴に残す。
		messages = append(messages, reply)

		for _, call := range reply.ToolCalls {
			toolCalls++

			fmt.Printf(
				"[agent] ツール %d/%d: %s 引数=%s\n",
				toolCalls,
				maxToolCalls,
				call.Function.Name,
				call.Function.Arguments,
			)

			result, toolErr := executeTool(call)

			outcome := ToolResult{
    			OK: toolErr == nil,
			}

			if toolErr != nil {
    			outcome.Error = toolErr.Error()
			} else {
    			outcome.Data = result
			}

			payload, err := json.Marshal(outcome)
			if err != nil {
    			return messages, fmt.Errorf("ツール結果のJSON変換: %w", err)
			}

			fmt.Println("[agent] 結果:", string(payload))

			messages = append(messages, Message{
    			Role:     "tool",
    			ToolName: call.Function.Name,
    			Content:  string(payload),
			})

/*
			result, err := executeTool(call)
			if err != nil {
				// 失敗もモデルに返し、次の判断材料にする。
				result = fmt.Sprintf("ツール実行エラー: %s", err)
				fmt.Println(result)
			}

			messages = append(messages, Message{
				Role:     "tool",
				ToolName: call.Function.Name,
				Content:  result,
			})
			*/
		}
	}

	return messages, fmt.Errorf("判断回数の上限に達しました")
}
