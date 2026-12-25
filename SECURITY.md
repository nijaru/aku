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
  Applications own `http.Server` and must configure connection timeouts.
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
