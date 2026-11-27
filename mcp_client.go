package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 今回は起動時に1サーバーへ接続し、取得した一覧を終了まで使う。
// mainだけが設定し、CLIはこれまでどおり順次実行する。
var activeMCP *mcpBridge

type mcpBridge struct {
	session *mcp.ClientSession
	tools   []map[string]any
	names   map[string]string // Ollamaに見せる名前 → MCP上の名前
}

func startMCPServer(path string) (*mcpBridge, error) {
	command := exec.Command(path)
	// stdoutはMCP通信専用。サーバーのログはstderrへ流す。
	command.Stderr = os.Stderr
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return connectMCP(ctx, &mcp.CommandTransport{
		Command:           command,
		TerminateDuration: time.Second,
	})
}

func connectMCP(ctx context.Context, transport mcp.Transport) (*mcpBridge, error) {
	client := mcp.NewClient(&mcp.Implementation{
		Name: "kame-agent", Version: "0.1.0",
	}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("MCP接続: %w", err)
	}
	bridge := &mcpBridge{session: session, names: make(map[string]string)}
	// SDKのiteratorでtools/listのページをすべて取得する。
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			session.Close()
			return nil, fmt.Errorf("MCPツール一覧の取得: %w", err)
		}
		name := "mcp_" + tool.Name
		if tool.Name == "" || bridge.names[name] != "" {
			session.Close()
			return nil, fmt.Errorf("MCPツール名が空または重複しています: %q", tool.Name)
		}
		bridge.names[name] = tool.Name
		bridge.tools = append(bridge.tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        name,
				"description": "MCPサーバーのツール: " + tool.Description,
				"parameters":  tool.InputSchema,
			},
		})
	}
	return bridge, nil
}

func (b *mcpBridge) Close() error { return b.session.Close() }

func (b *mcpBridge) call(call ToolCall) (string, error) {
	name, ok := b.names[call.Function.Name]
	if !ok {
		return "", fmt.Errorf("未登録のMCPツール: %s", call.Function.Name)
	}
	// tools/listで得たツールだけを呼ぶ。入力スキーマはサーバー側でも検証する。
	var args map[string]json.RawMessage
	if err := json.Unmarshal(call.Function.Arguments, &args); err != nil || args == nil {
		return "", fmt.Errorf("MCPツールの引数はJSONオブジェクトで指定してください")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result, err := b.session.CallTool(ctx, &mcp.CallToolParams{
		Name: name, Arguments: call.Function.Arguments,
	})
	if err != nil {
		return "", fmt.Errorf("MCP tools/call %s: %w", name, err)
	}
	return mcpResultText(result)
}

// 今回のブリッジは、構造化JSONまたはテキストの結果を扱う。
func mcpResultText(result *mcp.CallToolResult) (string, error) {
	if result == nil {
		return "", fmt.Errorf("MCPツールの結果がありません")
	}
	var texts []string
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			texts = append(texts, text.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if result.IsError {
		if text == "" {
			text = "サーバーがツール実行の失敗を返しました"
		}
		return "", fmt.Errorf("MCPツール実行エラー: %s", text)
	}
	if result.NeedsInput() {
		return "", fmt.Errorf("このMCPツールは追加入力が必要です。今回は未対応です")
	}
	if result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return "", fmt.Errorf("MCP結果のJSON変換: %w", err)
		}
		return string(data), nil
	}
	if text == "" {
		return "", fmt.Errorf("MCPツールからテキストまたは構造化結果が返りませんでした")
	}
	return text, nil
}
