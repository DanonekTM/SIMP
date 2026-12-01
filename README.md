# SIMP - Simple Image Management Platform

![Welcome to SIMP](welcome.png)

A modern, secure, and feature-rich image hosting platform built with Go and React.

[![Go Version](https://img.shields.io/badge/Go-1.27-blue.svg)](https://go.dev/)
[![Node Version](https://img.shields.io/badge/Node-26_LTS-green.svg)](https://nodejs.org/)
[![License](https://img.shields.io/badge/License-AGPLv3-blue.svg)](LICENSE)

[Documentation](https://usesimp.app/docs) | [Live Demo](https://demo.usesimp.app/admin)

## Features

- 🔒 Secure authentication with JWT and CSRF protection
- 📊 Detailed analytics and view tracking
- 🌍 Geographic view statistics
- 🔐 Public/private uploads with unguessable private links
- 🖼️ Images (JPG, PNG, GIF, WebP, BMP, SVG), videos (MP4, WebM), and download-only files (PSD, XCF, TIFF, MPEG, or any extension you allow)
- 📱 Modern, responsive UI
- 📈 Storage usage monitoring
- 🚀 Fast and efficient image serving

## Development & Testing

Requirements: Go 1.27+ with a C compiler (SQLite uses cgo), Node.js 26 LTS.

**Backend** (unit and full-stack HTTP tests, race detector on):

```bash
cd backend
go test -race -coverpkg="$(go list ./... | grep -v /testutil | paste -sd, -)" -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1   # total coverage
```

**Frontend** (Playwright, with coverage):

```bash
cd frontend
npm ci
npx playwright install chromium   # first time only
npm run test:e2e
```

`test:e2e` builds an instrumented bundle and then runs two Playwright projects:
- `ui`: every page and control against a mocked API (`e2e/mock-api.ts`).
- `integration`: a login → upload → private link → delete flow against the real Go server, started by `e2e/start-backend.sh`. This needs Go installed.

Afterwards it prints a coverage report (HTML in `frontend/coverage/index.html`) and fails if coverage drops below the thresholds in `frontend/.nycrc.json`, or if any source file was never loaded by a test.

CI (`.github/workflows/ci.yml`) runs both suites on every push and pull request, and the release workflows only build after it passes.

Deploying behind Cloudflare, nginx, Caddy, Traefik or ngrok? See [Reverse Proxy & Cloudflare](docs/deployment/reverse-proxy.mdx) and set `proxy.trusted_proxies`.

## Contributing

Contributions are welcome! Please run both test suites above before opening a Pull Request.

## License

This project is licensed under the AGPLv3 License - see the [LICENSE](LICENSE) file for details.
