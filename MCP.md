# かめさんエージェントのMCP接続

今回は、Go製の学習用MCPサーバーを別プロセスとして起動します。
サーバーが公開する `lookup_menu` を取得し、Ollamaへは
`mcp_lookup_menu` という名前で渡します。

## 起動

```sh
go test -count=1 ./...
go build -o bin/kame-mcp-server ./cmd/kame-mcp-server
./run -mcp
```

サーバーはエージェントが起動します。別ターミナルでサーバーを起動する必要はありません。
`/bye` または入力の終了時に接続を閉じ、子プロセスも終了します。
サーバー実行ファイルの場所を変える場合は
`./run -mcp -mcp-server /path/to/server` と指定します。

質問例:

```text
MCPサーバーを使って、かめ吉プリンの値段を調べてください。
```

起動時に `[mcp] 公開ツール: mcp_lookup_menu`、
質問後に `[agent] ツール ...: mcp_lookup_menu` が出れば、MCP経由で呼び出しています。
メニューは学習用の固定データで、かめ吉プリンは730円です。
このデータはサーバーの `internal/cafemcp/server.go` にあり、RAG用のノートとは独立しています。

## 処理の流れ

1. Goがサーバーを起動し、公式SDKで標準入出力のMCP接続を確立する。
2. `tools/list` でツール名・説明・入力スキーマを取得する。
3. 名前に `mcp_` を付け、既存ツールとともにOllamaへ渡す。
4. モデルが選んだツール要求を、GoがMCPの `tools/call` へ変換する。
5. 結果を既存の `ToolResult` に入れ、次の判断へ返す。

LLMが直接MCPを話すのではなく、Goのブリッジが変換します。
エージェント全体がMCPのホストで、その中のSDKクライアントがサーバーと通信します。

## 役割

| ファイル | 役割 |
|---|---|
| `mcp_client.go` | 接続、一覧取得、名前の対応付け、ツール実行、結果変換 |
| `internal/cafemcp/server.go` | 学習用メニューツールと入出力の型 |
| `cmd/kame-mcp-server/main.go` | 標準入出力でサーバーを起動 |
| `main.go` | MCPツールをOllamaへ渡し、実行要求をブリッジへ振り分ける |
| `agent.go` | これまでと同じ判断・実行ループと回数制限 |

## 失敗と制約

- サーバーの入力スキーマ検証とハンドラーが、不正な引数や未登録メニューを拒否します。
- MCPの `isError: true` はGoのerrorへ変換し、既存ループが `ok: false` としてモデルへ返します。
- AIによるツール実行要求は、MCPツールを含めて合計8回まで、判断は5回までです。
- 最後の判断ではMCPツールもOllamaへ渡しません。
- `tools/list` で取得していない名前は実行しません。
- 接続・ツール実行の待ち時間はそれぞれ最大15秒です。
- 標準出力はMCP通信専用です。サーバーの通常のログは標準エラー出力に出します。

今回は1サーバー・標準入出力・テキスト/JSONの結果を扱い、ツール一覧は起動時に取得します。
HTTP接続、画像や音声の結果、ツール一覧の動的更新などは別の拡張です。

## テスト

`TestMCPBridgeStdio` は本物の子プロセスと標準入出力で通信し、
一覧取得、実行、入力検証、`isError`、終了処理を確認します。
`TestAgentUsesMCPTool` はOllamaのHTTP応答だけを置き換え、
実際のMCPサーバーを経由したエージェントの履歴と最終回答を確認します。
同テストで、ツール無効時にMCPツールも公開されないことを確認します。
テスト補助用の `TestMCPServerProcess` は通常のテスト一覧ではSKIPになります。

SDKは `github.com/modelcontextprotocol/go-sdk v1.7.0` に固定しています。

一次資料:
- https://github.com/modelcontextprotocol/go-sdk/tree/v1.7.0
- https://github.com/modelcontextprotocol/go-sdk/blob/v1.7.0/docs/protocol.md
- https://github.com/modelcontextprotocol/go-sdk/blob/v1.7.0/docs/server.md
