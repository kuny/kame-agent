package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

func runCLI(args []string, input io.Reader, output, errorOutput io.Writer) error {
	cfg, options, err := parseConfig(args, errorOutput)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	previousConfig, previousMCP := appConfig, activeMCP
	appConfig, activeMCP = cfg, nil
	defer func() { appConfig, activeMCP = previousConfig, previousMCP }()
	messages := newConversation()
	if !options.NewConversation {
		messages, err = loadHistory(cfg.historyPath())
		if err != nil {
			return fmt.Errorf("%w。新しく始める場合は-newを指定してください", err)
		}
	}
	if cfg.MCP {
		bridge, err := startMCPServer(cfg.MCPServer)
		if err != nil {
			return err
		}
		activeMCP = bridge
		defer bridge.Close()
		fmt.Fprintln(output, "[mcp] 接続しました")
		for _, tool := range bridge.tools {
			function := tool["function"].(map[string]any)
			fmt.Fprintln(output, "[mcp] 公開ツール:", function["name"])
		}
	}
	fmt.Fprintln(output, "かめさんチャット（/help で使い方、/bye で終了）")
	fmt.Fprintln(output, "モデル:", cfg.Model)
	if len(messages) > 1 {
		fmt.Fprintf(output, "[履歴] %dメッセージを復元しました\n", len(messages)-1)
	}
	scanner := bufio.NewScanner(input)
	for {
		fmt.Fprint(output, "🐢 > ")
		if !scanner.Scan() {
			break
		}
		question := strings.TrimSpace(scanner.Text())
		switch question {
		case "":
			continue
		case "/bye":
			return nil
		case "/help":
			fmt.Fprintln(output, "/new: 新しい会話 /rag 質問: 資料検索 /ask 検索語 | 質問: 文字列検索 /compare: 埋め込み比較 /bye: 終了")
			continue
		case "/new":
			fresh := newConversation()
			if err := saveHistory(cfg.historyPath(), fresh); err != nil {
				fmt.Fprintln(errorOutput, err)
				continue
			}
			messages = fresh
			fmt.Fprintln(output, "新しい会話を始めました。")
			continue
		case "/compare":
			if err := compareExample(); err != nil {
				fmt.Fprintln(errorOutput, err)
			}
			continue
		}
		updated, err := conversationTurn(messages, question)
		if err != nil {
			// 失敗したターンは、メモリ上にも保存ファイルにも採用しない。
			fmt.Fprintln(errorOutput, err)
			continue
		}
		messages = updated
		fmt.Fprintln(output, messages[len(messages)-1].Content)
		if err := saveHistory(cfg.historyPath(), messages); err != nil {
			fmt.Fprintln(errorOutput, "[履歴] 保存できませんでした:", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("入力の読み取り: %w", err)
	}
	return nil
}

func conversationTurn(messages []Message, question string) ([]Message, error) {
	var answer string
	var err error
	switch {
	case question == "/rag" || strings.HasPrefix(question, "/rag "):
		question = strings.TrimSpace(strings.TrimPrefix(question, "/rag"))
		if question == "" {
			return nil, fmt.Errorf("使い方: /rag 質問")
		}
		var documents string
		documents, err = searchNotesByEmbedding(question)
		if err == nil {
			answer, err = answerFromDocuments(documents, question)
		}
	case question == "/ask" || strings.HasPrefix(question, "/ask "):
		input := strings.TrimSpace(strings.TrimPrefix(question, "/ask"))
		keyword, q, ok := strings.Cut(input, "|")
		keyword, question = strings.TrimSpace(keyword), strings.TrimSpace(q)
		if !ok || keyword == "" || question == "" {
			return nil, fmt.Errorf("使い方: /ask 検索語 | 質問")
		}
		answer, err = answerFromNote(keyword, question)
	case strings.HasPrefix(question, "/"):
		return nil, fmt.Errorf("未対応のコマンドです。/helpで確認してください")
	default:
		return runAgent(append(messages, Message{Role: "user", Content: question}))
	}
	if err != nil {
		return nil, err
	}
	return append(messages, Message{Role: "user", Content: question}, Message{Role: "assistant", Content: answer}), nil
}
