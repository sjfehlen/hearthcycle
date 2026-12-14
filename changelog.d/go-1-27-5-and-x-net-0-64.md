### Security

- **Go toolchain bumped to 1.27.5, with `golang.org/x/net` 0.64.0.** The module's `go` line and the
  `Dockerfile` builder stage move together, which clears GO-2026-7037, GO-2026-7038, GO-2026-7039,
  GO-2026-7049 and GO-2026-7051 in the standard library (`net/http`, its HTTP/2 transport,
  `mime/multipart` and `encoding/json`) and GO-2026-7052 in `golang.org/x/net`, all flagged by the
  Security workflow.
- **`cross-spawn` 7.1.2 in the asset toolchain.** A dev-only dependency of ESLint; clears
  CVE-2026-137199 and CVE-2026-137197 flagged by the Trivy filesystem scan. Nothing it touches
  ships in the image.
