package tests

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/goichi-dev/goichi"
	"github.com/goichi-dev/goichi/middleware"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestMain(m *testing.M) {
	log.SetOutput(io.Discard)
	os.Exit(m.Run())
}

func send(t *testing.T, app *goichi.App, method, target, body string, headers ...string) (int, string, http.Header) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for _, h := range headers {
		k, v, _ := strings.Cut(h, ": ")
		req.Header.Set(k, v)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func ok(c *goichi.Context) error { return c.Text("ok") }

func refuse(goichi.Handler) goichi.Handler {
	return func(c *goichi.Context) error { return c.Unauthorized("no") }
}

func bearer(t *testing.T, claims map[string]any) string {
	t.Helper()
	token, err := middleware.EncodeJWT(claims, secret)
	if err != nil {
		t.Fatal(err)
	}
	return "Authorization: Bearer " + token
}

func want(t *testing.T, what string, got, want any) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestGroupCoversOnlyItsOwnRoutes(t *testing.T) {
	app := goichi.New()
	g := app.Group("/admin", refuse)
	g.GET("/a", ok)
	g.Group("/sub").GET("/a", ok)
	app.GET("/admin/b", ok)
	for path, status := range map[string]int{"/admin/a": 401, "/admin/sub/a": 401, "/admin/b": 200} {
		code, _, _ := send(t, app, "GET", path, "")
		want(t, path, code, status)
	}
}

func TestUseCoversEarlierRoutes(t *testing.T) {
	app := goichi.New()
	app.GET("/", ok)
	app.Use(refuse)
	code, _, _ := send(t, app, "GET", "/", "")
	want(t, "a route before Use", code, 401)
}

func TestGetIsNoHeader(t *testing.T) {
	app := goichi.New()
	app.GET("/", func(c *goichi.Context) error {
		if c.Get("Authorization") == "" {
			return c.Text("empty")
		}
		c.Set("X-Foo", "1")
		c.SetHeader("X-Bar", "2")
		return c.Text("not empty, header " + c.Header("X-In"))
	})
	_, body, h := send(t, app, "GET", "/", "", "X-In: 3")
	want(t, "body", body, "not empty, header 3")
	want(t, "X-Foo", h.Get("X-Foo"), "")
	want(t, "X-Bar", h.Get("X-Bar"), "2")
	want(t, "security headers are on", h.Get("X-Content-Type-Options"), "nosniff")
}

func TestMiddlewareOrder(t *testing.T) {
	var got string
	mark := func(s string) goichi.Middleware {
		return func(next goichi.Handler) goichi.Handler {
			return func(c *goichi.Context) error { got += s; return next(c) }
		}
	}
	app := goichi.New()
	app.Group("/x", mark("2")).Group("/y", mark("3")).GET("/z", ok, mark("4"), mark("5"))
	app.Use(mark("1"))
	send(t, app, "GET", "/x/y/z", "")
	want(t, "order", got, "12345")
}

func TestRouting(t *testing.T) {
	for _, p := range []string{"/:id?", "/:id<int>", "/:from-:to"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s does not panic", p)
				}
			}()
			goichi.New().GET(p, ok)
		}()
	}
	app := goichi.New()
	app.GET("/users/:id", func(c *goichi.Context) error { return c.Text("id") })
	app.GET("/users/me", func(c *goichi.Context) error { return c.Text("me") })
	app.GET("/files/*", func(c *goichi.Context) error { return c.Text(c.Param("*")) })
	app.EnableHealthCheck("/healthz")
	for path, text := range map[string]string{"/users/me": "me", "/USERS/7/": "id", "/files/a/b": "a/b"} {
		_, body, _ := send(t, app, "GET", path, "")
		want(t, path, body, text)
	}
	code, _, h := send(t, app, "POST", "/users/me", "")
	want(t, "wrong method", code, 405)
	want(t, "Allow is sent", h.Get("Allow") != "", true)
	code, _, _ = send(t, app, "GET", "/healthz", "")
	want(t, "health", code, 200)
}

func TestTypedHandlers(t *testing.T) {
	type in struct {
		Name string `json:"name" validate:"required"`
	}
	app := goichi.New()
	goichi.Post(app, "/json", func(_ *goichi.Context, v in) (in, error) { return v, nil })
	goichi.Get(app, "/none", func(*goichi.Context, struct{}) (struct{}, error) { return struct{}{}, nil })
	goichi.Get(app, "/reply", func(*goichi.Context, struct{}) (goichi.Reply[string], error) {
		return goichi.Reply[string]{Status: 202, Body: "x"}, nil
	})
	goichi.Get(app, "/missing", func(*goichi.Context, struct{}) (string, error) {
		return "", &goichi.HTTPError{Status: 404, Message: "order not found"}
	})
	goichi.Get(app, "/broken", func(*goichi.Context, struct{}) (string, error) { return "", errors.New("secret detail") })
	for _, c := range []struct {
		method, path, body string
		code               int
		text               string
	}{
		{"POST", "/json", `{"name":"a"}`, 201, `{"name":"a"}`},
		{"POST", "/json", `{}`, 422, "name"},
		{"POST", "/json", `{`, 400, ""},
		{"GET", "/none", "", 204, ""},
		{"GET", "/reply", "", 202, "x"},
		{"GET", "/missing", "", 404, `{"error":"order not found"}`},
		{"GET", "/broken", "", 500, `{"error":"internal server error"}`},
	} {
		code, body, _ := send(t, app, c.method, c.path, c.body, "Content-Type: application/json")
		if code != c.code || !strings.Contains(body, c.text) || strings.Contains(body, "secret") {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, code, body)
		}
	}
}

func TestUnknownRule(t *testing.T) {
	type in struct {
		A string `json:"a" validate:"requried"`
	}
	app := goichi.New()
	app.POST("/", func(c *goichi.Context) error { var v in; return c.Bind(&v) })
	goichi.Post(app, "/typed", func(*goichi.Context, in) (string, error) { return "", nil })
	code, _, _ := send(t, app, "POST", "/", `{"a":"x"}`)
	want(t, "Bind", code, 500)
	code, _, _ = send(t, app, "POST", "/typed", `{"a":"x"}`, "Content-Type: application/json")
	want(t, "a typed handler", code, 500)
}

func TestUnifiedAuth(t *testing.T) {
	app := goichi.New(goichi.Config{JWT: middleware.JWTConfig{Secret: secret}})
	var inUse, inRoute any
	app.Use(func(next goichi.Handler) goichi.Handler {
		return func(c *goichi.Context) error { inUse = c.JWT()["sub"]; return next(c) }
	})
	app.POST("/login", ok).NoAuth()
	app.GET("/me", func(c *goichi.Context) error { inRoute = c.JWT()["sub"]; return c.Text("ok") })
	code, _, _ := send(t, app, "POST", "/login", "")
	want(t, "NoAuth", code, 200)
	code, _, _ = send(t, app, "GET", "/me", "")
	want(t, "no token", code, 401)
	code, _, _ = send(t, app, "GET", "/me", "", bearer(t, map[string]any{"sub": "u1"}))
	want(t, "a token", code, 200)
	want(t, "claims in Use", inUse, nil)
	want(t, "claims in the route", inRoute, "u1")

	expired, _ := middleware.EncodeJWT(map[string]any{"sub": "u1", "exp": time.Now().Add(-time.Hour).Unix()}, secret)
	code, _, _ = send(t, app, "GET", "/me", "", "Authorization: Bearer "+expired)
	want(t, "an expired token", code, 401)
}

func TestStatusAfterAnError(t *testing.T) {
	app := goichi.New()
	var before, after int
	app.Use(func(next goichi.Handler) goichi.Handler {
		return func(c *goichi.Context) error {
			err := next(c)
			before = c.RequestCtx.Response.StatusCode()
			c.AnswerError(err)
			after = c.RequestCtx.Response.StatusCode()
			return err
		}
	})
	app.GET("/", func(*goichi.Context) error { return &goichi.HTTPError{Status: 409} })
	send(t, app, "GET", "/", "")
	want(t, "before AnswerError", before, 200)
	want(t, "after AnswerError", after, 409)
}

func TestNoKeysRefuseEverybody(t *testing.T) {
	app := goichi.New()
	app.GET("/k", ok, middleware.KeyAuth(middleware.KeyAuthConfig{}))
	app.GET("/b", ok, middleware.BasicAuth(middleware.BasicAuthConfig{}))
	for _, p := range []string{"/k", "/b"} {
		code, _, _ := send(t, app, "GET", p, "", "X-API-Key: x", "Authorization: Basic Og==")
		want(t, p, code, 401)
	}
}

func partner(private bool) goichi.Middleware {
	return func(next goichi.Handler) goichi.Handler {
		return func(c *goichi.Context) error {
			name := c.Header("X-Partner-Token")
			if name == "" {
				return c.Unauthorized("unknown partner")
			}
			if private {
				c.SetPrivate()
			}
			c.Set("partner", name)
			return next(c)
		}
	}
}

func whose(c *goichi.Context) error { return c.Text(c.Get("partner").(string)) }

func TestCacheNeedsSetPrivate(t *testing.T) {
	for private, second := range map[bool]string{true: "b", false: "a"} {
		app := goichi.New()
		app.GET("/", whose, partner(private), middleware.Cache(middleware.CacheConfig{}))
		send(t, app, "GET", "/", "", "X-Partner-Token: a")
		_, body, _ := send(t, app, "GET", "/", "", "X-Partner-Token: b")
		want(t, "the answer to b", body, second)
	}
	for _, h := range []string{"Authorization: ", "X-API-Key: ", "Cookie: a="} {
		app := goichi.New()
		runs := 0
		app.GET("/", func(c *goichi.Context) error { runs++; return c.Text("ok") }, middleware.Cache(middleware.CacheConfig{}))
		send(t, app, "GET", "/", "", h+"1")
		send(t, app, "GET", "/", "", h+"1")
		want(t, "runs with "+h, runs, 2)
	}
}

func TestIdempotencyScope(t *testing.T) {
	scope := func(c *goichi.Context) string { name, _ := c.Get("partner").(string); return name }
	for _, c := range []struct {
		header string
		scope  func(*goichi.Context) string
		second string
	}{
		{"X-Partner-Token: ", scope, "b"},
		{"X-Partner-Token: ", nil, "a"},
	} {
		app := goichi.New()
		app.POST("/", whose, partner(true), middleware.Idempotency(middleware.IdempotencyConfig{Scope: c.scope}))
		send(t, app, "POST", "/", "", c.header+"a", "Idempotency-Key: 12345678")
		_, body, _ := send(t, app, "POST", "/", "", c.header+"b", "Idempotency-Key: 12345678")
		want(t, "the answer to b", body, c.second)
	}
}

func TestCORSBeforeAuth(t *testing.T) {
	cors := middleware.CORS(middleware.CORSConfig{AllowOrigins: []string{"https://app.example.com"}, AllowHeaders: []string{"Authorization"}})
	app := goichi.New(goichi.Config{JWT: middleware.JWTConfig{Secret: secret}})
	app.Use(cors)
	app.GET("/", ok)
	code, _, h := send(t, app, "OPTIONS", "/", "", "Origin: https://app.example.com", "Access-Control-Request-Method: GET")
	want(t, "preflight", code, 204)
	want(t, "allowed", h.Get("Access-Control-Allow-Origin"), "https://app.example.com")
	defer func() {
		if recover() == nil {
			t.Error("credentials with * do not panic")
		}
	}()
	middleware.CORS(middleware.CORSConfig{AllowOrigins: []string{"*"}, AllowCredentials: true})
}

func TestRedirectStaysOnTheSite(t *testing.T) {
	app := goichi.New()
	app.GET("/", func(c *goichi.Context) error {
		if err := c.Redirect(c.Query("next"), goichi.StatusSeeOther); err != nil {
			return c.BadRequest("elsewhere")
		}
		return nil
	})
	for next, status := range map[string]int{"/home": 303, "//evil.example": 400, "https://evil.example": 400} {
		code, _, _ := send(t, app, "GET", "/?next="+next, "")
		want(t, next, code, status)
	}
}

func TestRequestStringsStayValid(t *testing.T) {
	type in struct {
		ID   string `param:"id"`
		Q    string `query:"q"`
		H    string `header:"X-H"`
		Text string `json:"text"`
	}
	var kept [][]string
	app := goichi.New()
	goichi.Post(app, "/x/:id", func(c *goichi.Context, v in) (struct{}, error) {
		kept = append(kept, []string{v.ID, v.Q, v.H, v.Text, c.Param("id"), c.Query("q"), c.Header("X-H"), c.Cookie("k"), c.Path()[3:]})
		return struct{}{}, nil
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	go func() { _ = app.Listen(addr) }()
	defer func() { _ = app.Shutdown(t.Context()) }()

	var conn net.Conn
	for range 100 {
		if conn, err = net.Dial("tcp", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	values := []string{"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd"}
	for _, v := range values {
		body := `{"text":"` + v + `"}`
		fmt.Fprintf(conn, "POST /x/%s?q=%s HTTP/1.1\r\nHost: a\r\nX-H: %s\r\nCookie: k=%s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", v, v, v, v, len(body), body)
		res, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want(t, "status", res.StatusCode, 204)
	}
	for i, v := range values {
		for j, s := range kept[i] {
			if s != v {
				t.Errorf("value %d of request %d became %q, was %q", j, i, s, v)
			}
		}
	}
}

func TestIdempotencyGoesBehindTheGuard(t *testing.T) {
	once := func() goichi.Middleware { return middleware.Idempotency(middleware.IdempotencyConfig{}) }
	for _, c := range []struct {
		name  string
		stack []goichi.Middleware
		code  int
	}{
		{"behind", []goichi.Middleware{partner(true), once()}, 401},
		{"in front", []goichi.Middleware{once(), partner(true)}, 200},
	} {
		app := goichi.New()
		app.POST("/", whose, c.stack...)
		send(t, app, "POST", "/", "", "X-Partner-Token: a", "Idempotency-Key: 12345678")
		code, _, _ := send(t, app, "POST", "/", "", "Idempotency-Key: 12345678")
		want(t, c.name+" the guard, without credentials", code, c.code)
	}
}

func TestTimeoutCountsTheHandlerOnly(t *testing.T) {
	app := goichi.New()
	app.GET("/stream", func(c *goichi.Context) error {
		return c.SSE(func(s *goichi.SSEStream) error {
			time.Sleep(150 * time.Millisecond)
			return s.Send(goichi.SSEEvent{Data: "late"})
		})
	}, middleware.Timeout(50*time.Millisecond))
	app.GET("/slow", func(c *goichi.Context) error {
		<-c.Context().Done()
		return c.Context().Err()
	}, middleware.Timeout(50*time.Millisecond))
	code, body, _ := send(t, app, "GET", "/stream", "")
	want(t, "a stream", code, 200)
	want(t, "its event arrives", strings.Contains(body, "late"), true)
	code, _, _ = send(t, app, "GET", "/slow", "")
	want(t, "a slow handler", code, 503)
}

func TestListenReturnsNilAfterAStop(t *testing.T) {
	app := goichi.New()
	stopped := make(chan error, 1)
	closed := false
	app.OnShutdown(func() { closed = true })
	go func() { stopped <- app.Listen("127.0.0.1:0") }()
	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	want(t, "Shutdown", app.Shutdown(ctx), error(nil))
	want(t, "Listen after a clean stop", <-stopped, error(nil))
	want(t, "OnShutdown ran", closed, true)

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	want(t, "Listen on a port that is taken fails", goichi.New().Listen(taken.Addr().String()) != nil, true)
}
