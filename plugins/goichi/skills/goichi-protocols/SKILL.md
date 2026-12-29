---
name: goichi-protocols
description: Serve WebSocket, server-sent events, pub/sub, GraphQL, gRPC, ConnectRPC, MQTT and MCP tools for AI agents from a goichi app (github.com/goichi-dev/goichi), on one port or several, with one authentication. Use when a goichi app needs real-time updates, a second protocol, an MCP server, or port multiplexing.
---

# Protocols in goichi

Real-time features on ordinary routes (WebSocket, SSE) need no server of their own. Protocol servers (GraphQL, gRPC, Connect, MQTT, MCP) are registered on the app with `app.RegisterProtocol` and start and stop with `app.Listen`.

## WebSocket on a route

```go
import "github.com/goichi-dev/goichi/protocol/websocket"

app.GET("/ws/:room", websocket.Handle(func(c *websocket.Conn) error {
	user, _ := c.JWT()["sub"].(string)
	log.Printf("%q joined %q", user, c.Param("room"))
	for {
		kind, msg, err := c.Read()
		if err != nil {
			return err // the client left
		}
		if err := c.Write(kind, msg); err != nil {
			return err
		}
	}
}, websocket.Config{
	AllowedOrigins: []string{"https://app.example.com"},
}), middleware.JWT(jwtConfig))
```

- Prefer `websocket.Handle` to `NewWebSocketServer`: it has parameters, the route's middleware and safe writes from several goroutines.
- Without `AllowedOrigins` only pages of the same host connect. `CORS` does not change that.
- The token is checked once, at the upgrade. End a long connection yourself when the user may no longer listen.
- A handler that only sends calls `c.DiscardReads()` and stops when `c.Context()` is done.
- Browsers cannot send an `Authorization` header with a WebSocket: use a cookie, or `TokenLookup: "query:token"` with short-lived tokens.

## Server-sent events and pub/sub

SSE is enough when only the server talks. `pubsub.Hub` carries messages between requests, and between instances with a broker:

```go
import (
	"github.com/goichi-dev/goichi/pubsub"
)

func events(hub *pubsub.Hub) goichi.Handler {
	return func(c goichi.Context) error {
		sub, err := hub.Subscribe("room:" + c.Param("room"))
		if err != nil {
			return err
		}
		return c.SSE(func(s *goichi.SSEStream) error {
			defer sub.Close()
			for {
				select {
				case m, ok := <-sub.C():
					if !ok {
						return sub.Err() // fell behind, or the hub closed
					}
					if err := s.Send(goichi.SSEEvent{Data: string(m.Data)}); err != nil {
						return err
					}
				case <-s.Done():
					return nil
				}
			}
		})
	}
}
```

- The function given to `SSE` runs **after** the handler has returned: read `c` before it, never inside it.
- Check that the user may read the topic before `Subscribe`: it often comes from the URL.
- `pubsub.New(pubsub.Config{})` works within one process. For several, `Broker: redisbroker.New(rdb)` from the module `github.com/goichi-dev/goichi/pubsub/redisbroker`.
- With Redis Sentinel, copy the client from [Redis Sentinel](https://github.com/goichi-dev/goichi#redis-sentinel) in the README, its four timeouts included, for the broker and for every Redis `Store`. Without them the app can stay without Redis after a failover.
- Delivery is at most once. Keep what must not be lost in a database.

## MCP for AI agents

```go
package main

import (
	"context"
	"errors"
	"log"

	"github.com/goichi-dev/goichi"
	"github.com/goichi-dev/goichi/middleware"
	"github.com/goichi-dev/goichi/protocol/mcp"
)

func main() {
	app := goichi.New(goichi.Config{
		Server: goichi.ServerConfig{EnablePortMultiplexing: true},
		JWT:    middleware.JWTConfig{Secret: goichi.MustEnv("JWT_SECRET")},
	})

	tools := mcp.NewMCPServer(mcp.MCPConfig{})
	err := tools.RegisterTool(&mcp.Tool{
		Name:        "order_status",
		Description: "Look up the status of an order",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"id": map[string]any{"type": "string"}},
			"required":   []string{"id"},
		},
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			id, ok := args["id"].(string)
			if !ok {
				return nil, errors.New("id must be text")
			}
			user, _ := mcp.GetClaims(ctx)["sub"].(string)
			return map[string]any{"id": id, "user": user, "status": "shipped"}, nil
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	app.RegisterProtocol(mcp.NewHTTPServer(tools, mcp.HTTPConfig{Enabled: true, Path: "/mcp"}))

	if err := app.Listen(":8080"); err != nil {
		log.Fatal(err)
	}
}
```

- The text of an error a tool returns goes to the model: never return a raw database error.
- Check every argument: the schema is a description for the model.
- Without auth only clients on the same machine are answered. Behind a proxy on that machine every client looks local, so turn auth on.
- `mcp.HTTPServer` is what clients connect to by URL. `mcp.MCPServer` registered by itself is raw TCP.

## GraphQL, gRPC, Connect, MQTT

Each server has a config with `Enabled`, `Address` and `Port` and is registered the same way:

| Package | Server | Notes |
|---|---|---|
| `protocol/graphql` | `NewGraphQLServer`, then set `Schema` to a gqlgen schema | playground and introspection are off by default; no subscriptions |
| `protocol/grpc` | `NewGRPCServer`, `NewConnectServer` | the token is always in `authorization`, whatever `TokenLookup` says; claims with `grpc.GetClaims(ctx)` |
| `protocol/mqtt` | `NewMQTTBroker` | with a secret, the password of CONNECT is the JWT |
| `proxy` | `NewTCPProxy` | bytes only: no authentication of its own |

A runnable example of each is in [goichi-examples](https://github.com/goichi-dev/goichi-examples). Copy the setup from there rather than from memory.

## One port or several

`ServerConfig{EnablePortMultiplexing: true}` serves HTTP, WebSocket, GraphQL, gRPC, Connect, MQTT and MCP over HTTP on the port of `Listen`. Raw MCP and the TCP proxy keep a port of their own. Without it every server listens on its own `Address` and `Port`.

## Authentication

`Config.JWT` covers every protocol but the TCP proxy. `UseAll` covers only WebSocket, GraphQL and MCP over HTTP, and Connect on the shared port: `KeyAuth` in `UseAll` leaves gRPC and MQTT open. Read the warnings the app logs at start, and test each protocol without a token.
