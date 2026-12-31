---
name: goichi-middleware
description: Add, order and write middleware for goichi (github.com/goichi-dev/goichi), and protect routes - JWT, API keys, Basic auth, CSRF, CORS, rate limits, Cache, Idempotency, Webhook signatures, Timeout, Logger, a request log in MongoDB, metrics, client IP behind a proxy. Use when a goichi app needs authentication, a guard, limits, caching, logging or custom middleware, or when a route turns out open, answers 401 or 403 by mistake, or shares an answer between users.
---

# goichi middleware

Built-in middleware is in one package, `github.com/goichi-dev/goichi/middleware`. A middleware is a `func(next goichi.Handler) goichi.Handler`:

```go
func requireRole(role string) goichi.Middleware {
	return func(next goichi.Handler) goichi.Handler {
		return func(c goichi.Context) error {
			if got, _ := c.JWT()["role"].(string); got != role {
				return c.Forbidden("not allowed")
			}
			return next(c)
		}
	}
}
```

- Not calling `next` ends the request there. Always `return next(c)`, or keep and return its error.
- `c.Set(key, value)` hands a value on, `c.Get(key)` reads it as `any`. Request headers are `c.Header(name)`.
- After `next(c)` returns an error the status is still `200`: call `c.AnswerError(err)` before reading the status, then return `err`.

## What it covers

| Registered with | Runs for |
|---|---|
| `app.Use(m)` | every route of the app, also those added before it |
| `app.Group("/x", m)` | only routes added through that group and its sub-groups |
| `app.GET(path, handler, m)` | that route |
| `app.UseAll(m)` | routes, and the WebSocket, GraphQL and MCP HTTP servers |

Order: `Use`, then groups from the outside in, then the route's own, each from left to right.

`UseAll` does **not** run for gRPC, MQTT, raw MCP, the TCP proxy, or a Connect server on a port of its own. The app logs a warning naming them. Protect those with `Config.JWT` or `SetJWTAuth`; the TCP proxy has neither.

## Authentication

With one secret for the whole app, every route and protocol needs a token unless it opts out. Prefer this when most routes need one:

```go
app := goichi.New(goichi.Config{
	JWT: middleware.JWTConfig{Secret: goichi.MustEnv("JWT_SECRET")},
})
app.POST("/login", login).NoAuth()
app.GET("/me", me)
```

- Tokens must carry `exp`. Read claims with `c.JWT()`, a `map[string]any` that is `nil` without a token.
- Tokens of an identity provider: `JWKSURL` or `PublicKey`, and always `Audience` and `Issuer`. An empty one is not checked.
- Unified auth runs **after** `Use` middleware. In `Use`, `c.JWT()` is still `nil`; put middleware that reads claims on a group or route.
- API keys: `middleware.KeyAuth(middleware.KeyAuthConfig{Keys: keys})` reads `X-API-Key`, or the header in `Header`. Machines and tools: `middleware.BasicAuth`. Without keys or users they refuse everybody.
- A check of your own must call `c.SetPrivate()` once it has let the client in, or `Cache` may give the answer to others.

```go
func partnerAuth(partners map[string]string) goichi.Middleware {
	return func(next goichi.Handler) goichi.Handler {
		return func(c goichi.Context) error {
			name, ok := partners[c.Header("X-Partner-Token")]
			if !ok {
				return c.Unauthorized("unknown partner")
			}
			c.SetPrivate()
			c.Set("partner", name)
			return next(c)
		}
	}
}
```

## Answers kept for later

`Cache` and `Idempotency` give one request the answer to another. Both must know whose it is. Use them instead of a map and a mutex of your own:

```go
// the same for everybody
app.GET("/prices", prices,
	middleware.Cache(middleware.CacheConfig{TTL: time.Minute}),
)
```

- `Cache` skips requests with `Authorization`, `X-API-Key` or a `Cookie`, and those marked private. Put it on routes whose answer is the same for everybody, and inside `Compress` and `CORS`.
- `Idempotency` goes **behind** everything that refuses a client: authentication, `CSRF`, `Webhook`. In front of them it gives a kept answer to somebody they would have refused.
- `Idempotency` tells clients apart by the subject of the token, else by `Authorization` and `X-API-Key`, else by address. With sessions, or a key in another header, set `Scope`, and take it from what was **checked**, never from a header the client is free to choose:

```go
api := app.Group("/partner", partnerAuth(partners), middleware.Idempotency(middleware.IdempotencyConfig{
	Scope: func(c goichi.Context) string {
		name, _ := c.Get("partner").(string)
		return name
	},
}))
api.POST("/payments", pay)
```

## Limits

```go
app.Use(middleware.RateLimit(300, time.Minute)) // per address, also for those guessing tokens

api := app.Group("/api", middleware.JWT(jwtConfig), middleware.RateLimiter(middleware.RateLimitConfig{
	Limit:  100,
	Window: time.Minute,
	Name:   "api",
	Key: func(c goichi.Context) string {
		user, _ := c.JWT()["sub"].(string)
		return user
	},
}))
api.GET("/report", report, middleware.Timeout(5*time.Second))
```

- `Burst: 10` in a `RateLimitConfig` lets 10 requests in at once and then one more every `Window/Limit`. Without it the whole `Limit` comes back when the window ends.
- `Timeout` answers `503` and cancels `c.Context()`: hand that context to the query. It cannot wrap a WebSocket. A file or an SSE stream may take longer to send: only the time until the handler returns counts.
- `middleware.BodyLimit` limits one route, `ServerConfig.MaxRequestBodySize` the app.
- Limits, cache and idempotency keys live in one process. For several instances give `Store` the Redis one, each a Go module of its own: `middleware/redislimit`, `middleware/rediscache`, `middleware/redisidempotency`.

## Browsers

- `middleware.CORS(middleware.CORSConfig{AllowOrigins: []string{"https://app.example.com"}, AllowMethods: ..., AllowHeaders: ...})` allows nothing until it is told. In a config of your own, empty `AllowMethods` and `AllowHeaders` allow none beyond the simple ones. `AllowCredentials` is only for cookies and panics with `"*"`. Register it before authentication, so a preflight is answered. An `AllowOriginFunc` compares the whole origin, never a suffix.
- `middleware.CSRF()` is needed as soon as a cookie signs the user in. It takes no tokens. `GET` must not change anything.
- CORS does not open WebSocket and MCP: each has `AllowedOrigins` in its own config.

## Client address

`c.ClientIP()` is the connection's address until `ServerConfig.TrustedProxies` lists the proxy in front; `ProxyHeader` names its header when that is not `X-Forwarded-For`. Never read `X-Forwarded-For` yourself: a client can send it.

## Logging and metrics

```go
app.Use(
	middleware.RequestID(),
	middleware.Logger(middleware.LoggerConfig{
		Logger:    slog.New(slog.NewJSONHandler(os.Stdout, nil)),
		SkipPaths: []string{"/healthz"},
	}),
)
```

`Logger` writes neither headers nor the query, where tokens may be. Keep it that way in your own. `c.Route` is the pattern of the route, for labels without one series per user. `middleware.NewPrometheus` gives metrics, the module `github.com/goichi-dev/goichi/otel` traces.

## A record of every request

`middleware.NewRequestLog` (goichi v0.31 or later) hands records of all requests to a writer, in batches behind the answers. For MongoDB 4.4 or later the writer is `mongolog.New(collection)` of the module `github.com/goichi-dev/goichi/middleware/mongolog`:

```go
func keepRequests(app *goichi.App, w middleware.RequestLogWriter) {
	requests := middleware.NewRequestLog(middleware.RequestLogConfig{
		Writer:    w,
		Secrets:   []string{"national_id"},
		SkipPaths: []string{"/healthz"},
	})
	app.Use(requests.Middleware())
	app.OnShutdown(requests.Close)
}
```

- Register it before middleware that answers by itself, such as `JWT`. Close it before the database client.
- `Bodies: true` keeps what was sent and answered. That is personal data: ask before turning it on, name the fields to mask in `Secrets`, and have old records deleted with `KeepFor`. Passwords, tokens and keys are masked by name; a secret inside a text, as in a GraphQL query, is not.
- Requests never wait for the writer. What does not fit in `MaxBytes` while it is away is dropped and counted in `requests.Stats()`.

## Webhooks

`middleware.Webhook(middleware.WebhookConfig{Secrets: []string{goichi.MustEnv("HOOK_SECRET")}, Scheme: middleware.WebhookGitHub})` checks the signature over the body as it came. Schemes: `WebhookStandard` (default), `WebhookGitHub`, `WebhookStripe`, `WebhookSlack`, `WebhookLINE`. GitHub and LINE sign no time: drop repeats by the delivery ID.

## Before saying it is done

- Every guarded route answers `401` or `403` without credentials, and one user's token does not read another's data: write both tests with `app.Test`.
- No route was added on `app` that belongs in a guarded group.
