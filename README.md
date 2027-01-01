# goichi skills

[![CI](https://github.com/goichi-dev/skills/actions/workflows/ci.yml/badge.svg)](https://github.com/goichi-dev/skills/actions/workflows/ci.yml)

Skills that teach coding agents to write [goichi](https://github.com/goichi-dev/goichi) apps. goichi looks like
Fiber, Gin and Echo, and an agent that writes it from habit gets names wrong, or leaves a route open that looks
guarded. The skills hold the current API and those traps.

Written for goichi v0.35.

## Install

Claude Code:

```bash
claude plugin marketplace add goichi-dev/skills
claude plugin install goichi@goichi
```

Codex:

```bash
codex plugin marketplace add goichi-dev/skills
codex plugin add goichi@goichi
```

Other agents can read the files in [`plugins/goichi/skills/`](plugins/goichi/skills/) directly.

## Skills

| Skill | What it covers |
|---|---|
| [goichi-app](plugins/goichi/skills/goichi-app/SKILL.md) | The app, routes, typed handlers, binding and validation, errors, files, cookies, docs, tests |
| [goichi-middleware](plugins/goichi/skills/goichi-middleware/SKILL.md) | What a middleware covers, authentication, `Cache` and `Idempotency`, limits, CORS, logging |
| [goichi-protocols](plugins/goichi/skills/goichi-protocols/SKILL.md) | WebSocket, SSE, pub/sub, MCP, GraphQL, gRPC, Connect, MQTT, one port or several |
| [goichi-workers](plugins/goichi/skills/goichi-workers/SKILL.md) | Cloudflare Workers and D1: what suits them, build, secrets, migrations, the limits of the free plan |

## How they are checked

CI runs [`tests`](tests) against the goichi release in `tests/go.mod`:

- every Go example compiles, and every goichi name in the text exists
- what the skills say about guards, order, status codes and shared answers is tried on a running app

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). A skill that made an agent write wrong code is a bug: please open an issue.

## License

MIT, see [LICENSE](LICENSE).
