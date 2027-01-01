# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

- All three skills write handlers as `func(c goichi.Context) error`, without the star, for goichi v0.27.
- `goichi-app` and `goichi-protocols` look at the error of `app.Listen`: it returns nil after
  a clean stop, which the `log.Fatal(app.Listen(addr))` they showed ended with status 1.
- `goichi-app` names `DisableSecurityHeaders` and Cloudflare Workers, new in goichi v0.28.
- New skill `goichi-workers`: an app as a Cloudflare Worker, with a D1 database through goichi-orm. With goichi v0.29 it covers
  work after the answer, cron triggers, rate limits, static files, calls to other servers and passwords.
- `goichi-middleware` names `Burst`, new in goichi v0.29.
- `goichi-workers` names goichi-rs for a new Worker on the free plan.
- `goichi-workers` covers files in R2, queues, WebSockets through a Durable Object and Web Push, new in goichi v0.30.
- `goichi-protocols` names the client an app behind Redis Sentinel needs.
- `goichi-middleware` covers `NewRequestLog`, a record of every request, new in goichi v0.31.
- `goichi-workers` uses the names of goichi-orm v0.13: `RequireChange` was `MustChange`.
- `goichi-app` covers `Group.NotFound`, `RequestError` and `RequireContentType`, new in goichi v0.32.
- `goichi-app` covers descriptions on the API page from the comments of the code: `DescribeFields`, `fieldcomments`, the `example` tag
  and `MissingDocs`, new in goichi v0.33.
- `goichi-app` covers `ResponseAt` with several types, `ResponseContentType` and `NoAuthDoc`, new in goichi v0.34.
- `goichi-app` covers `SwaggerPath` and `DisableScalar`, new in goichi v0.35.

## 0.1.0

- `goichi-app`, `goichi-middleware` and `goichi-protocols`, for goichi v0.26.
