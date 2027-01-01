---
name: goichi-app
description: Write a Go web API with goichi (github.com/goichi-dev/goichi) - create the app, add routes, typed handlers and groups, bind and validate requests, answer errors, serve files and uploads, set cookies and sessions, generate API docs, test and shut down. Use whenever Go code imports goichi or the user asks for a goichi app, route or handler. goichi looks like Fiber, Gin and Echo but differs in names and in what a group protects.
---

# goichi apps

goichi is on `v0.x` and needs Go 1.27.5 or later. Never guess a name from another framework. Look it up:

```bash
go doc -all github.com/goichi-dev/goichi
go doc -all github.com/goichi-dev/goichi/core Context
```

When this skill and the version in `go.mod` disagree, the code is right.

## An app

```go
package main

import (
	"log"

	"github.com/goichi-dev/goichi"
)

type Hello struct {
	Name string `param:"name" validate:"required,max=50"`
}

type Greeting struct {
	Message string `json:"message"`
}

func main() {
	app := goichi.New()

	goichi.Get(app, "/hello/:name", func(c goichi.Context, in Hello) (Greeting, error) {
		return Greeting{Message: "Hello, " + in.Name}, nil
	})

	if err := app.Listen(":3000"); err != nil {
		log.Fatal(err)
	}
}
```

- `goichi.Get`, `Post`, `Put`, `Patch`, `Delete` add **typed** routes: prefer them for anything that takes and gives JSON.
- `app.GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `ANY` add plain handlers, `func(c goichi.Context) error`, for streams, files, redirects and WebSocket.
- `Recover` and `SecurityHeaders` are installed by `goichi.New`. Do not add them again. `DisableSecurityHeaders` in `goichi.ServerConfig` leaves the second one out: only when a proxy adds those headers or no browser reads the answers.
- A Cloudflare Worker has no `goichi.New` and no `app.Listen`: `workers.NewRouter()`, the same routes, `workers.Serve(r)`. Use the skill `goichi-workers`: nothing kept in memory is sure to last there.

## Not Fiber, Gin or Echo

These compile and look right. The first two leave a route open.

| Written from habit | In goichi |
|---|---|
| `c.Get("Authorization")` for a request header | `c.Get` reads what `c.Set` stored and returns `any`, so comparing it with `""` is never true. Use `c.Header` |
| a group's middleware covers every route under its prefix | it covers only the routes added **through that group**. `app.GET("/admin/x", h)` beside `app.Group("/admin", guard)` is open |
| `c.Set("X-Foo", v)` for a response header | `c.SetHeader("X-Foo", v)`. `c.Set` stores a value for the request |
| `app.Use` covers only the routes after it | it covers **all** routes, also those before it. Put guarded routes in a group |
| `app.GET(path, guard, handler)` | `app.GET(path, handler, guard)`: the handler first, then its middleware |
| `c.Next()` | `return next(c)` inside a `func(goichi.Handler) goichi.Handler` |
| `/:id?`, `/:id<int>`, `/:from-:to` | panic at registration: register two routes, or check and split the value in the handler |

## Routing

- `:name` takes a whole segment, a trailing `*rest` the rest of the path. Static segments win over parameters, whatever the order.
- `c.Param("id")` is a string, `c.ParamInt("id", 0)` an int with a default. `c.Param("*")` reads an unnamed catch-all.
- A trailing slash and the case of literal segments are ignored, unless `goichi.RoutingConfig{StrictSlash: true, CaseSensitive: true}`.
- `OPTIONS`, `HEAD` and `405` with `Allow` are answered automatically.
- `app.SetNotFound`, `app.SetMethodNotAllowed` and `app.SetErrorHandler` replace those answers. `app.EnableHealthCheck("/healthz")` adds a liveness endpoint without a token.
- `group.NotFound(nil)` (goichi v0.32 or later) puts unknown paths below a group behind its middleware. Without it a client with no token gets `401` for paths that exist and `404` for the others. Give it to every group with a guard.
- `ServerConfig.RequestError` (v0.32 or later) gives the body for requests that could not be read (`400`, `408`, `413`, `431`), which no handler or `SetErrorHandler` sees.
- An app with cookies sets `JSON: goichi.JSONCodec{RequireContentType: true}` (v0.32 or later): `Bind` then refuses a JSON body sent as `text/plain`, which another site can send without a preflight.

## Typed handlers and binding

```go
type CreateOrder struct {
	Customer string  `json:"customer" validate:"required,min=2,max=100"`
	Items    []Item  `json:"items" validate:"required,min=1"`
	Coupon   *string `json:"coupon" validate:"omitempty,alphanum,len=8"`
	DryRun   bool    `query:"dry_run"`
}

type Item struct {
	SKU      string `json:"sku" validate:"required"`
	Quantity int    `json:"quantity" validate:"gt=0,lte=99"`
}

func routes(app *goichi.App, orders *Orders, auth goichi.Middleware) {
	api := app.Group("/api", auth)

	goichi.Post(api, "/orders", func(c goichi.Context, in CreateOrder) (Order, error) {
		return orders.Create(c.Context(), in)
	}).Summary("Create an order")
}
```

- One struct holds everything: tags `json`, `form`, `query`, `param`, `header`. Without input use `struct{}`.
- `validate` rules: `required omitempty email numeric alpha alphanum url uuid min max len gt gte lt lte oneof`. An unknown or misspelled rule is not found at startup: every request to the route is answered `500`, so send one in a test. Do not take others from go-playground/validator unless `goichi.Config{Validator: validate.Struct}` is set.
- A body that does not parse is answered `400`, a failed check `422`, before the handler runs.
- `Out` is the answer: a struct, map or slice is JSON (`201` for `Post`, else `200`), `string` is text, `struct{}` is `204`. `goichi.Reply[T]{Status: 202, Body: v}` sets another status.
- A plain handler calls `if err := c.Bind(&req); err != nil { return err }` once.
- Pass `c.Context()` to databases and clients: it ends with the request.

## Errors

Return them. Do not write an error answer and return `nil` from the middle of the logic.

```go
func getOrder(c goichi.Context, in struct {
	ID string `param:"id" validate:"uuid"`
}) (Order, error) {
	order, err := orders.Find(c.Context(), in.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, &goichi.HTTPError{Status: 404, Message: "order not found"}
	}
	return order, err
}
```

- `*goichi.HTTPError` sends its `Message` to the client. Any other error is answered `500` `{"error":"internal server error"}` and its text is only logged, so never put `err.Error()` in a `Message`.
- Plain handlers also have `c.BadRequest`, `c.Unauthorized`, `c.Forbidden`, `c.NotFound`, `c.UnprocessableEntity` and `c.TooManyRequests`.

## Answers in plain handlers

`c.JSON(v)`, `c.Status(202).JSON(v)`, `c.Ok(v)`, `c.Created(v)`, `c.NoContent()`, `c.Text(s)`, `c.HTML(s)`, `c.Bytes(contentType, b)`, `c.SSE(fn)`. `goichi.Map` is `map[string]any`.

Use the call made for untrusted input instead of building it:

| Task | Call |
|---|---|
| a file named by the request | `c.SendFile("./public", name)`: it cannot leave the directory |
| a file a user uploaded | `c.Download("./uploads", stored, original)`, never inline |
| store an upload | `c.SaveUpload(file, dir, goichi.UploadRules{MaxSize: ..., Types: ...})`; it returns the name it chose |
| redirect to a path of the request | `c.Redirect(next, goichi.StatusSeeOther)` refuses other sites and returns an error |
| redirect to another site | `c.RedirectExternal(url, allowedHosts)` |
| fetch a URL a user gave | `httpclient.New(httpclient.Config{})`: it refuses private addresses. Not `http.Get` |
| a cookie | `c.SetCookie(goichi.Cookie{Name: "a", Value: v, MaxAge: 3600})`: `HttpOnly`, `SameSite=Lax` and `Secure` over HTTPS are set. Check its error |
| state per visitor | package `session`: `session.Get(c)`, and `Regenerate()` on every login |

`c` and the bytes of `c.Body()` are reused once the handler returns: read or copy what a goroutine or an SSE function needs before that. Strings from `c.Param`, `c.Query`, `c.Header` and `Bind` are copies already and may be kept.

## net/http handlers

`app.ANY("/legacy/*", goichi.WrapHTTP(handler))` serves an `http.Handler` behind the route's middleware.

## Configuration

```go
app := goichi.New(goichi.Config{
	Server: goichi.ServerConfig{
		MaxRequestBodySize: 4 << 20,                // 30 MB by default
		TrustedProxies:     []string{"10.0.0.0/8"}, // or ClientIP is the proxy's
	},
	JWT:  middleware.JWTConfig{Secret: goichi.MustEnv("JWT_SECRET")},
	Docs: goichi.DocsConfig{Enable: true, Auto: true, Title: "Orders"}, // OpenAPI 3.1 from the typed routes
})
```

Read secrets with `goichi.MustEnv`, not `os.Getenv`: with an empty `JWT.Secret` auth is off. Docs are public unless `DocsConfig.Middleware` guards them.

The page is at `DocsConfig.Path` (`/docs`) and shows the document with Scalar. With goichi v0.35 or later `SwaggerPath: "/swagger"` adds a page with Swagger UI, and `DisableScalar: true` leaves only that one. Since then the app does not start when a docs page or `<Path>/openapi.json` has the path of another route.

A `doc:"..."` tag describes a field on that page, `example:"..."` shows a value. With goichi v0.33 or later the `//` comments beside the fields can do it: run `go run github.com/goichi-dev/goichi/cmd/fieldcomments -o apidocs/fields.go` and list `apidocs.FieldComments` in `DocsConfig.DescribeFields`, before `orm.ColumnComments()` of goichi-orm. `app.MissingDocs()` lists what is still without a description. The comments become public with the page: write nothing in them that a client must not read.

What the types cannot say goes on the route, with goichi v0.34 or later: `ResponseAt(404, NotFound{})` for each other answer (several types when the body is one of them), `ResponseContentType("image/jpeg")` when a typed handler returns a file as `[]byte`, and `NoAuthDoc()` for an open route of an app that checks tokens with middleware of its own and sets `DocsConfig.Security`. `NoAuthDoc` opens nothing. With `Config.JWT` the route is opened, and shown open, by `NoAuth()`.

## Stopping

`app.Listen` stops by itself on SIGINT and SIGTERM and lets running requests finish: write no `signal.Notify` and do not start it in a goroutine. Close what the app owns in `app.OnShutdown(func() { ... })`. `app.Shutdown(ctx)` stops it from code.

It returns nil then, so `log.Fatal(app.Listen(addr))` would end a clean stop with status 1 and skip what `main` deferred. Look at the error first, as above, and do not drop it: a port that is taken would end the program without a word.

## Tests

`app.Test` runs a request through middleware and router without a port:

```go
func TestOrderNeedsToken(t *testing.T) {
	app := newApp()
	resp, err := app.Test(httptest.NewRequest("GET", "/api/orders/1", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 401 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}
```

For every guarded route, test that it refuses a request without credentials, not only that it answers one with them.
