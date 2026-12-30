---
name: goichi-workers
description: Run a goichi app (github.com/goichi-dev/goichi) as a Cloudflare Worker, with or without a D1 database through goichi-orm. Covers whether the app suits a Worker, the files and the build to WebAssembly, secrets, D1 migrations, work after the answer, cron triggers, queues, files in R2, WebSockets through a Durable Object, Web Push, rate limits, static files, calls to other servers, trying it with wrangler dev, deploying, and staying within the 3 MB and 10 ms of the free plan. Use when someone wants a goichi app on Cloudflare Workers, or when such a Worker is too large, slow or loses what it kept in memory.
---

# goichi as a Cloudflare Worker

A Worker runs the routes of a goichi app without a server, compiled to WebAssembly. It needs goichi v0.30 or later, Go 1.27.5 or later and Node 22 or later.

## First: does the app suit a Worker?

Say so before writing code when it does not.

| | Free plan | Paid plan |
|---|---|---|
| Program, gzipped | 3 MB | 10 MB |
| CPU for a request | 10 ms | 30 s unless set otherwise |

- A request that a finished program answers takes 1 to 10 ms of CPU. One that has to start a program takes 12 to 89 ms: the first in a data center, and most of those that arrive together. In tests Cloudflare let these pass on the account used, but the free plan does not promise it.
- **Good fit:** a small API or tool, few people at the same moment, a request that is lost now and then does no harm.
- **Poor fit on the free plan:** many users at once, payments or anything that must not fail, large libraries. Propose the paid plan or a server.
- **A new Worker on the free plan, and Rust is an option:** name [goichi-rs](https://github.com/goichi-dev/goichi-rs/blob/master/docs/workers.md), the same ideas in Rust. A small JSON API with two D1 queries took 2 ms of CPU for the median request and 7 ms at most, in 24 requests on Cloudflare. It is experimental (`0.0.x`). Do not move an app that is in Go already without being asked.
- **Not possible:** a WebSocket that listens to the browser (`workers.NewHub` only sends), gRPC, MQTT, `TCPProxy`, a listening port, files on disk, a connection to Postgres or MySQL through their usual drivers. SSE works.
- Rate limits, sessions, `Cache` and `Idempotency` keep their data in memory by default, and nothing in memory is sure to be there for the next request. A rate limit in memory protects nothing in a Worker: use `workers.RateLimiter`, or a store outside.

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
- Finish all work before the handler returns, or hand it to `workers.WaitUntil`. What a goroutine or a timer still wants to do after it is lost.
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

## What Cloudflare does for the app

```go
//go:build js && wasm

package main

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/goichi-dev/goichi"
	"github.com/goichi-dev/goichi/workers"
)

var api = workers.NewClient(workers.ClientConfig{
	AllowHosts: []string{"api.example.com"},
	Timeout:    5 * time.Second,
})

func notify(ctx context.Context, id string) error {
	res, err := api.Do(ctx, &workers.Request{
		Method: "POST",
		URL:    "https://api.example.com/notify",
		JSON:   goichi.Map{"id": id},
	})
	if err != nil {
		return err
	}
	if !res.OK() {
		return errors.New("notify: refused")
	}
	return nil
}

func main() {
	r := workers.NewRouter()
	r.Use(workers.RateLimiter(workers.RateLimiterConfig{Binding: "RL_API"}))
	r.POST("/api/orders/:id/cancel", func(c goichi.Context) error {
		id := strings.Clone(c.Param("id"))
		workers.WaitUntil(c, func() {
			if err := notify(context.Background(), id); err != nil {
				log.Print(err)
			}
		})
		return c.NoContent()
	})
	r.NotFound = func(c goichi.Context) error {
		if strings.HasPrefix(c.Path(), "/api/") {
			return &goichi.HTTPError{Status: 404, Message: "not found"}
		}
		return workers.Assets(c, "ASSETS")
	}
	workers.Serve(r, workers.Config{
		Scheduled: func(cron string, at time.Time) error {
			return notify(context.Background(), "daily")
		},
	})
}
```

```toml
[triggers]
crons = ["0 1 * * *"]

[[ratelimits]]
name = "RL_API"
namespace_id = "1001"
simple = { limit = 240, period = 60 }

[assets]
directory = "dist"
binding = "ASSETS"
not_found_handling = "single-page-application"
run_worker_first = true
```

- `WaitUntil` runs work after the answer. Copy what it needs out of `c` before: `c` is empty by then and its `Context` has ended. Cloudflare may end the work after 30 seconds, so what must not be lost belongs in a database or a queue.
- Cron times are in UTC. An error marks the run as failed.
- `RateLimiter` counts per address and per location of Cloudflare: it stops floods, and is no exact budget. Count logins in a database.
- `httpclient` does not work in a Worker, `workers.Client` does. Name the hosts in `AllowHosts` when a client has a say in the URL.
- Hash passwords with `workers.PBKDF2` and at most 100,000 iterations: bcrypt and argon2 in Go go over the 10 ms.

## Files, queues, live pages and push

```go
//go:build js && wasm

package main

import (
	"context"
	"errors"
	"log"
	"slices"

	"github.com/goichi-dev/goichi"
	"github.com/goichi-dev/goichi/webpush"
	"github.com/goichi-dev/goichi/workers"
)

type Order struct {
	ID int64 `json:"id"`
}

var (
	photos = workers.NewBucket("PHOTOS")
	jobs   = workers.NewQueue[Order]("JOBS")
	board  = workers.NewHub("HUB", "shop")
)

func subscriptions() ([]webpush.Subscription, error) { return nil, nil }
func forget(endpoint string) error                    { return nil }

func main() {
	key := workers.Env("VAPID_PRIVATE_KEY")
	if !key.Truthy() {
		panic("VAPID_PRIVATE_KEY is not set")
	}
	push, err := webpush.New(webpush.Config{PrivateKey: key.String(), Subject: "mailto:admin@example.com"})
	if err != nil {
		panic(err)
	}
	r := workers.NewRouter()
	r.PUT("/photos/:name", func(c goichi.Context) error {
		kind := c.Header("Content-Type")
		if !slices.Contains([]string{"image/jpeg", "image/png"}, kind) {
			return c.BadRequest("send a JPEG or a PNG")
		}
		if err := photos.Put("photos/"+c.Param("name"), c.Body(), kind); err != nil {
			return err
		}
		return c.NoContent()
	})
	r.GET("/photos/:name", func(c goichi.Context) error {
		return photos.Send(c, "photos/"+c.Param("name"))
	})
	r.GET("/live", func(c goichi.Context) error {
		return board.Connect(c, workers.Connection{Tags: []string{"staff"}})
	})
	r.POST("/orders", func(c goichi.Context) error {
		order := Order{ID: 1}
		if _, err := board.Send([]string{"staff"}, order); err != nil {
			return err
		}
		if err := jobs.Send(order); err != nil {
			return err
		}
		return c.Created(order)
	})
	workers.Serve(r, workers.Config{
		Queue: func(m *workers.Message) error {
			var order Order
			if err := m.Bind(&order); err != nil {
				return err
			}
			all, err := subscriptions()
			if err != nil {
				return err
			}
			for _, to := range all {
				err := push.Send(context.Background(), to, webpush.Message{Body: []byte("A new order"), Urgency: webpush.High})
				if errors.Is(err, webpush.ErrGone) {
					err = forget(to.Endpoint)
				}
				if err != nil {
					log.Print(err) // the others still get theirs
				}
			}
			return nil
		},
	})
}
```

```toml
[[r2_buckets]]
binding = "PHOTOS"
bucket_name = "my-photos"

[[queues.producers]]
binding = "JOBS"
queue = "my-jobs"

[[queues.consumers]]
queue = "my-jobs"
max_retries = 3

[[durable_objects.bindings]]
name = "HUB"
class_name = "GoichiHub"

[[migrations]]
tag = "v1"
new_sqlite_classes = ["GoichiHub"]
```

- Put a login in front of the upload, the live page and the orders of a real app, and take the tags of a connection from the user it found.
- `Bucket.Send` answers 404 and 304 itself. Everything but a PDF runs in a sandbox, so a page somebody uploaded cannot act as the site.
- A message of a queue can arrive twice. An error has it delivered again, all of its work included.
- `Hub` sends to browsers only: what they send is dropped, but for `ping`. They load the state again after each connect, and use requests for the other way.
- `webpush.NewKey` makes the private key, once for a site: a new key ends every subscription. Store a subscription for a signed-in user only.

## A database: D1

goichi-orm reads and writes D1; the names below are those of v0.13 or later. The driver needs two more files, and `main = "entry.mjs"` in `wrangler.toml`:

```js
// d1.mjs
import { env } from "cloudflare:workers";
globalThis.context = { env };
```

```js
// entry.mjs: the order matters
import "./d1.mjs";
export { default, GoichiHub } from "./build/worker.mjs";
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
			_, err := b.RequireChange().From[Item]().Eq("code", c.Param("code")).Gte("left", 1).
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

Libraries take the room, not routes or data. With goichi-orm and D1 a small app has 2.8 MB. A table with five routes adds about 16 KB. Calling another API with `net/http` adds 1 MB and goes over the limit: use `workers.Client`. `html/template` adds 0.23 MB. Measure after each new library.

## Try, then deploy

1. `echo 'API_KEY=dev-key' > .dev.vars`, then `npx wrangler dev`. It needs no account and has a D1 of its own.
2. Try each route, a wrong key and a few requests at once.
3. Deploy only when the user asks for it: it puts the app on the public internet under their account. `npx wrangler d1 create my-db` prints the id for `wrangler.toml`; apply the migrations with `--remote`; `npx wrangler deploy`; `npx wrangler secret put API_KEY`. Never write a secret into `wrangler.toml`.
4. For a trial use a Worker and a D1 of their own, never a database that is in use, and delete both when the work ends: `npx wrangler delete --name my-trial`, `npx wrangler d1 delete my-trial`.
5. Read `cpuTime` with `npx wrangler tail --format json`; `wrangler dev` does not show it.

More is in `docs/workers.md` of the goichi module.
