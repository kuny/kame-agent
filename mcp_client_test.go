package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"example.com/kame-agent/internal/cafemcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// テスト実行ファイルを子プロセスとして起動し、本物のstdio通信を行う。
func TestMCPServerProcess(t *testing.T) {
	if os.Getenv("KAME_MCP_TEST_SERVER") != "1" {
		t.Skip("MCPサーバー子プロセス専用")
	}
	err := cafemcp.NewServer().Run(context.Background(), &mcp.StdioTransport{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// testingのPASS表示をstdoutへ出すとMCP通信が壊れるので、直接終了する。
	os.Exit(0)
}

func testMCPBridge(t *testing.T) *mcpBridge {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestMCPServerProcess$")
	command.Env = append(os.Environ(), "KAME_MCP_TEST_SERVER=1")
	command.Stderr = os.Stderr
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	bridge, err := connectMCP(ctx, &mcp.CommandTransport{
		Command: command, TerminateDuration: time.Second,
	})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := bridge.Close(); err != nil {
			t.Errorf("MCP終了: %v", err)
		}
	})
	return bridge
}

func menuCall(arguments string) ToolCall {
	var call ToolCall
	call.Function.Name = "mcp_lookup_menu"
	call.Function.Arguments = json.RawMessage(arguments)
	return call
}

func TestMCPBridgeStdio(t *testing.T) {
	bridge := testMCPBridge(t)
	if len(bridge.tools) != 1 || bridge.names["mcp_lookup_menu"] != "lookup_menu" {
		t.Fatalf("MCPツール一覧の変換が不正です: %+v", bridge)
	}
	text, err := bridge.call(menuCall(`{"item":"かめ吉プリン"}`))
	if err != nil {
		t.Fatal(err)
	}
	var output cafemcp.MenuOutput
	if err := json.Unmarshal([]byte(text), &output); err != nil {
		t.Fatal(err)
	}
	if output.Name != "かめ吉プリン" || output.PriceYen != 730 {
		t.Fatalf("MCPの結果が不正です: %+v", output)
	}

	// isErrorと入力スキーマ違反の両方をGoのerrorとして返す。
	for _, arguments := range []string{
		`{"item":"未登録メニュー"}`,
		`{"item":123}`,
		`{}`,
		`{"item":"かめ吉プリン","extra":true}`,
		`null`,
		`{broken`,
	} {
		if _, err := bridge.call(menuCall(arguments)); err == nil {
			t.Errorf("不正な引数が成功扱いです: %s", arguments)
		}
	}
	_, err = bridge.call(menuCall(`{"item":"未登録メニュー"}`))
	if err == nil || !strings.Contains(err.Error(), "MCPツール実行エラー") {
		t.Fatalf("isErrorが失敗として扱われていません: %v", err)
	}
	unknown := menuCall(`{}`)
	unknown.Function.Name = "mcp_not_listed"
	if _, err := bridge.call(unknown); err == nil {
		t.Fatal("tools/listで取得していないツールが呼べました")
	}
}

type mcpRoundTripper func(*http.Request) (*http.Response, error)

func (f mcpRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAgentUsesMCPTool(t *testing.T) {
	bridge := testMCPBridge(t)
	previousMCP := activeMCP
	activeMCP = bridge
	t.Cleanup(func() { activeMCP = previousMCP })
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	calls := 0
	denyTools := false

	// OllamaのHTTP応答だけを置き換える。MCP通信は本物の子プロセスへ送る。
	http.DefaultTransport = mcpRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/chat" {
			t.Fatalf("想定外のHTTPリクエスト: %s", r.URL)
		}
		defer r.Body.Close()
		var request ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		var reply Message
		if denyTools {
			if len(request.Tools) != 0 {
				t.Fatal("ツールを外す判断でもMCPツールが公開されています")
			}
			reply = Message{Role: "assistant", Content: "終了"}
		} else {
			calls++
			found := false
			for _, tool := range request.Tools {
				function := tool["function"].(map[string]any)
				if function["name"] == "mcp_lookup_menu" {
					found = true
					if function["parameters"] == nil {
						t.Fatal("MCPツールの入力スキーマが渡されていません")
					}
				}
			}
			if !found {
				t.Fatal("OllamaへMCPツールが渡されていません")
			}
			switch calls {
			case 1:
				reply = Message{
					Role: "assistant", ToolCalls: []ToolCall{menuCall(`{"item":"かめ吉プリン"}`)},
				}
			case 2:
				if len(request.Messages) != 3 || request.Messages[2].Role != "tool" {
					t.Fatalf("ツール結果が次の判断に渡っていません: %+v", request.Messages)
				}
				var result ToolResult
				if err := json.Unmarshal([]byte(request.Messages[2].Content), &result); err != nil {
					t.Fatal(err)
				}
				if !result.OK || !strings.Contains(result.Data, "730") {
					t.Fatalf("MCP結果が成功JSONとして渡りません: %+v", result)
				}
				reply = Message{Role: "assistant", Content: "かめ吉プリンは730円です。"}
			default:
				t.Fatal("不要なモデル呼び出しです")
			}
		}
		body, err := json.Marshal(ChatResponse{Message: reply})
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{
			StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(bytes.NewReader(body)),
		}, nil
	})

	history, err := runAgent([]Message{{Role: "user", Content: "MCPでプリンの値段を調べて"}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(history) != 4 || history[3].Content != "かめ吉プリンは730円です。" {
		t.Fatalf("エージェントの終了が不正です: calls=%d history=%+v", calls, history)
	}
	denyTools = true
	if _, err := chat([]Message{{Role: "user", Content: "回答してください"}}, false); err != nil {
		t.Fatal(err)
	}
}
