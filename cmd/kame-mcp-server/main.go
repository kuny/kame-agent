package main

import (
	"context"
	"log"

	"example.com/kame-agent/internal/cafemcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	// stdoutはMCPのJSON-RPC専用。通常のログはstderrへ出す。
	if err := cafemcp.NewServer().Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
