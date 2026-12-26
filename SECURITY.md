# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 0.x.x   | :white_check_mark: |

## Reporting a Vulnerability

Please report security vulnerabilities privately to the maintainers.

**Do not open a public issue.**

We aim to acknowledge reports within 48 hours and provide a fix or mitigation
within 90 days, depending on complexity.

## Framework Security

Aku is built on Go's `net/http` standard library and follows these principles:

- **Request limits** — Typed JSON bodies default to 1 MiB. Configure
  `Config.MaxBodyBytes` or wrap the API with `middleware.BodySizeLimit`.
  For multipart uploads, apply the body limit before parsing. `MaxMultipartMemory`
  controls buffering, not total size. Larger files spill to temporary storage;
  `net/http` removes them when the handler returns. Copy files you need to keep.
  Applications own `http.Server` and must configure connection timeouts.
- **Compression** — Avoid compressing responses that combine secrets with
  attacker-controlled text. Mount compression only on suitable routes or set
  `Cache-Control: no-transform` before writing a sensitive response.
- **Credentials** — Prefer headers to query strings. Proxies and access logs
  may record request URLs. Optional credentials can be absent, but malformed
  or repeated bearer and API-key credentials are rejected. Header API keys
  must be a single nonempty value without commas.
- **WebSockets** — The default handshake checks browser origins and incoming
  messages are limited to 32 KiB. Verify credentials even when Origin is absent.
  Applications own connection lifetimes, idle deadlines and shutdown.
- **Middleware opt-in** — Security headers, rate limiting, CORS, and CSRF are available
  as middleware but must be explicitly configured.
- **Problem Details (RFC 9457)** — Typed endpoint errors follow the Problem Details
  standard, avoiding information leakage through stack traces.
- **Dependency hygiene** — Dependencies are kept minimal and updated regularly.
  Vulnerability scanning is part of CI.

## What Aku Does NOT Handle

These are outside the framework's scope and must be handled by your application
or middleware:

- Session management
- Authentication verification and authorization (Aku extracts Bearer/API-key
  credentials and emits OpenAPI metadata, but does not verify subjects, manage
  sessions, or implement OAuth flows)
- Rate limiting by user/IP (the built-in `Limit` middleware is a simple global
  limiter)
