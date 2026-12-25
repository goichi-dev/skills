# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

- `goichi-app` and `goichi-protocols` look at the error of `app.Listen`: it returns nil after
  a clean stop, which the `log.Fatal(app.Listen(addr))` they showed ended with status 1.

## 0.1.0

- `goichi-app`, `goichi-middleware` and `goichi-protocols`, for goichi v0.26.
