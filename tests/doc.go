// Package tests checks the skills against the goichi release in go.mod: every Go
// example has to compile, and what the skills say goichi does, it has to do.
package tests

import (
	_ "github.com/goichi-dev/goichi/httpclient"
	_ "github.com/goichi-dev/goichi/protocol/grpc"
	_ "github.com/goichi-dev/goichi/protocol/mcp"
	_ "github.com/goichi-dev/goichi/protocol/websocket"
	_ "github.com/goichi-dev/goichi/pubsub"
	_ "github.com/goichi-dev/goichi/session"
)
