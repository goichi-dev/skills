---
name: goichi-workers
description: Run a goichi app (github.com/goichi-dev/goichi) as a Cloudflare Worker, with or without a D1 database through goichi-orm. Covers whether the app suits a Worker, the files and the build to WebAssembly, secrets, D1 migrations, trying it with wrangler dev, deploying, and staying within the 3 MB and 10 ms of the free plan. Use when someone wants a goichi app on Cloudflare Workers, or when such a Worker is too large, slow or loses what it kept in memory.
---

# goichi as a Cloudflare Worker

A Worker runs the routes of a goichi app without a server, compiled to WebAssembly. It needs goichi v0.28 or later, Go 1.27.5 or later and Node 22 or later.

## First: does the app suit a Worker?

Say so before writing code when it does not.

| | Free plan | Paid plan |
|---|---|---|
| Program, gzipped | 3 MB | 10 MB |
| CPU for a request | 10 ms | 30 s unless set otherwise |

- A request that a finished program answers takes 1 to 10 ms of CPU. One that has to start a program takes 12 to 89 ms: the first in a data center, and most of those that arrive together. In tests Cloudflare let these pass on the account used, but the free plan does not promise it.
- **Good fit:** a small API or tool, few people at the same moment, a request that is lost now and then does no harm.
- **Poor fit on the free plan:** many users at once, payments or anything that must not fail, large libraries. Propose the paid plan or a server.
- **Not possible:** WebSocket, gRPC, MQTT, `TCPProxy`, a listening port, files on disk, a connection to Postgres or MySQL through their usual drivers. SSE works.
- Rate limits, sessions, `Cache` and `Idempotency` keep their data in memory by default, and nothing in memory is sure to be there for the next request. A rate limit in memory protects nothing in a Worker: use the rate limiting rules of Cloudflare, or a store outside.

## The program

Keep the routes in a file without build tag, so that `app.Test` covers them, and only `main` for the Worker:

```go
//go:build js && wasm

package main

import (
	"github.com/goichi-dev/goichi"
	"github.com/goichi-dev/goichi/middleware"
	"github.com/goichi-dev/goichi/workers"
)

func main() {
	key := workers.Env("API_KEY")
	if !key.Truthy() {
		panic("API_KEY is not set")
	}
	r := workers.NewRouter()
	r.GET("/hello/:name", func(c goichi.Context) error {
		return c.JSON(goichi.Map{"hi": c.Param("name")})
	}, middleware.KeyAuth(middleware.KeyAuthConfig{Keys: []string{key.String()}}))
	workers.Serve(r)
}
```

- `workers.NewRouter` has `Recover` and `SecurityHeaders`, like `goichi.New`, which has no use here. `workers.Serve` does not return.
- **Check a secret with `Truthy` before `String`.** The `String` of one that is not set is the text `<undefined>`, which would become a key anybody can guess.
- `main` runs once for every program and once while the Worker starts, for no request: read settings, open the database, add routes, nothing else.
- Finish all work before the handler returns. What a goroutine or a timer still wants to do after it is lost.
- Keep nothing of a request in a package variable: the same program answers another client next.

## Files and build

`wrangler.toml`:

```toml
name = "my-worker"
main = "build/worker.mjs"
compatibility_date = "2026-09-01"
```

```sh
mkdir -p build
GOEXPERIMENT=nojsonv2 GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o build/app.wasm .
cp -f "$(go list -m -f '{{.Dir}}' github.com/goichi-dev/goichi)/workers/worker.mjs" build/
cp -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" build/
gzip -9c build/app.wasm | wc -c    # under 3000000 for the free plan
```

- Copy both JavaScript files again after every update of goichi or Go: they belong to that version.
- `GOEXPERIMENT=nojsonv2` leaves out a second JSON package and saves 240 KB. Drop it when a later Go refuses it.
- Put `build/`, `.wrangler/` and `.dev.vars` in `.gitignore`.
- `[build] command = "..."` in `wrangler.toml` lets wrangler run the build. The `worker` example of goichi-examples has it as a Go program, which works on Windows too.

## A database: D1

goichi-orm v0.7 or later reads and writes D1. The driver needs two more files, and `main = "entry.mjs"` in `wrangler.toml`:

```js
// d1.mjs
import { env } from "cloudflare:workers";
globalThis.context = { env };
```

```js
// entry.mjs: the order matters
import "./d1.mjs";
export { default } from "./build/worker.mjs";
```

```toml
[[d1_databases]]
binding = "DB"
database_name = "my-db"
database_id = "00000000-0000-0000-0000-000000000000"
```

```go
//go:build js && wasm

package main

import (
	"context"

	"github.com/goichi-dev/goichi"
	orm "github.com/goichi-dev/goichi-orm"
	"github.com/goichi-dev/goichi-orm/d1js"
	"github.com/goichi-dev/goichi/workers"
	_ "github.com/syumai/workers-go/cloudflare/d1"
)

type Item struct {
	Code string `json:"code" orm:"pk"`
	Left int64  `json:"left"`
}

func (Item) TableName() string { return "items" }

func main() {
	db, err := orm.Open(context.Background(), "d1", "DB", orm.D1, orm.D1Batch(d1js.Batch(workers.Env("DB"))))
	if err != nil {
		panic(err)
	}
	r := workers.NewRouter()
	r.POST("/items/:code/take", func(c goichi.Context) error {
		err := db.Batch(c.Context(), func(b *orm.DB) error {
			_, err := b.MustChange().From[Item]().Eq("code", c.Param("code")).Gte("left", 1).
				Update(c.Context(), map[string]any{"left": orm.Expr("`left` - 1")})
			return err
		})
		if err != nil {
			return err // orm.ErrUnchanged: none were left
		}
		return c.NoContent()
	})
	workers.Serve(r)
}
```

- D1 has no transactions. `Tx` and `AutoMigrate` are errors: write several rows with `Batch`, which cannot read, and give rows a UUID key.
- Tables come from files in `migrations/`: `npx wrangler d1 migrations apply DB --local`, and `--remote` for the real one. `orm.Draft` writes the SQL from the structs.
- A query takes at most 100 values, and the free plan 50 queries a request.
- The `worker-d1` example of goichi-examples is a whole app, tested on SQLite without wrangler.

## Room in the 3 MB

Libraries take the room, not routes or data. With goichi-orm and D1 a small app has 2.8 MB. A table with five routes adds about 16 KB. Calling another API with `net/http` adds 1 MB and goes over the limit: use `cloudflare/fetch` of `github.com/syumai/workers-go`, 15 KB. `html/template` adds 0.23 MB. Measure after each new library.

## Try, then deploy

1. `echo 'API_KEY=dev-key' > .dev.vars`, then `npx wrangler dev`. It needs no account and has a D1 of its own.
2. Try each route, a wrong key and a few requests at once.
3. Deploy only when the user asks for it: it puts the app on the public internet under their account. `npx wrangler d1 create my-db` prints the id for `wrangler.toml`; apply the migrations with `--remote`; `npx wrangler deploy`; `npx wrangler secret put API_KEY`. Never write a secret into `wrangler.toml`.
4. For a trial use a Worker and a D1 of their own, never a database that is in use, and delete both when the work ends: `npx wrangler delete --name my-trial`, `npx wrangler d1 delete my-trial`.
5. Read `cpuTime` with `npx wrangler tail --format json`; `wrangler dev` does not show it.

More is in `docs/workers.md` of the goichi module.
