// Package cafemcp は、学習用の固定メニューデータを公開するMCPサーバー。
package cafemcp

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MenuInput struct {
	Item string `json:"item" jsonschema:"価格を調べるメニュー名。かめ吉プリンを指定します"`
}

type MenuOutput struct {
	Name     string `json:"name"`
	PriceYen int    `json:"price_yen"`
}

func NewServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name: "kame-cafe-mcp", Version: "0.1.0",
	}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name: "lookup_menu",
		Description: "かめさん喫茶のメニュー価格を取得します。" +
			"メニュー名には「かめ吉プリン」を指定してください。学習用の固定データです。",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, input MenuInput) (*mcp.CallToolResult, MenuOutput, error) {
		if input.Item != "かめ吉プリン" {
			return nil, MenuOutput{}, fmt.Errorf("メニューにありません: %s", input.Item)
		}
		return nil, MenuOutput{Name: "かめ吉プリン", PriceYen: 730}, nil
	})
	return server
}
