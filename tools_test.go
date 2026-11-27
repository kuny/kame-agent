package main

import (
    "encoding/json"
    "testing"
)

func TestExecuteToolUnsupportedTimezone(t *testing.T) {
    var call ToolCall
    call.Function.Name = "get_current_time"
    call.Function.Arguments = json.RawMessage(
        `{"timezone":"Europe/Paris"}`,
    )

    _, err := executeTool(call)
    if err == nil {
        t.Fatal("未対応のタイムゾーンが受け付けられました")
    }

    t.Logf("期待どおり拒否しました: %v", err)
}

