<p align="center">
  <img src="docs/screenshots/hearthcycle-logo-horizontal.svg" alt="HearthCycle" width="640">
</p>

<p align="center">
  <strong>A menstrual cycle tracker you run yourself. Your data stays on your server.</strong>
</p>

<p align="center">
  <a href="https://www.gnu.org/licenses/agpl-3.0"><img src="https://img.shields.io/badge/License-AGPL%20v3-blue.svg" alt="License: AGPL v3"></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.27.5+-00ADD8?logo=go" alt="Go Version"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick Start</a> ·
  <a href="#features">Features</a> ·
  <a href="#demo-and-screenshots">Screenshots</a> ·
  <a href="docs/self-hosted.md">Self-hosting guide</a>
</p>

HearthCycle is a menstrual cycle tracker you run on your own server. If the thought of your period dates, symptoms, and fertile-window estimates sitting on someone else's cloud makes you uneasy, this is for you: quick daily logging, cycle insights that are actually useful, and health data that stays on a machine you control.

- **One service.** A single Go binary or container with a server-rendered web UI, installable on a phone home screen.
- **Your storage.** SQLite out of the box; PostgreSQL when you want it.
- **No strings.** No vendor account, no analytics, no telemetry. CSV and JSON export whenever you like.
- **Home Assistant.** Per-account API keys, used by the [HearthCycle Home Assistant integration](https://github.com/sjfehlen/hearthcycle-ha).

This README describes the current `main` branch.

## Contents

- [Quick Start](#quick-start) · [Configuration](#configuration)
- [Demo and Screenshots](#demo-and-screenshots)
- [Why HearthCycle](#why-hearthcycle) · [Features](#features) · [How Predictions Work](#how-predictions-work)
- [Reminders & Notifications](#reminders--notifications) · [Supported Languages](#supported-languages)
- [Privacy and Security](#privacy-and-security) · [Short FAQ](#short-faq)
- [Architecture](#architecture) · [Operator CLI](#operator-cli) · [Related Projects](#related-projects)
- [Development](#development) · [Contributing](#contributing) · [License](#license)

## Quick Start

### Docker

```bash
mkdir -p hearthcycle && cd hearthcycle
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/sjfehlen/hearthcycle/main/docker-compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/sjfehlen/hearthcycle/main/.env.example
# set SECRET_KEY in .env, or mount a secret file and set SECRET_KEY_FILE
echo 'OVUMCY_IMAGE=ghcr.io/sjfehlen/hearthcycle:main' >> .env
docker compose up -d
```

Then open `http://127.0.0.1:8080`.

Images are built from every push to `main` and published as `ghcr.io/sjfehlen/hearthcycle:main`
plus an immutable `ghcr.io/sjfehlen/hearthcycle:sha-<commit>` tag. Pin a `sha-` tag for anything
you rely on. (Some variable names, such as `OVUMCY_IMAGE`, keep their original names so existing
installs keep working.)

The base compose file binds to loopback. For a deliberate LAN or private-network bind, set `HOST_BIND_ADDRESS` in `.env` to a specific private IP you control; only compose reads it, the binary itself listens on `PORT` on every interface.

For production-style setups:

- put HearthCycle behind a reverse proxy with the examples in [docs/self-hosted.md](docs/self-hosted.md) instead of exposing `8080` directly;
- for Postgres, start from [docs/examples/postgres/docker-compose.yml](docs/examples/postgres/docker-compose.yml) and [docs/examples/postgres/.env.example](docs/examples/postgres/.env.example);
- choose one storage engine per deployment: there is no SQLite-to-Postgres migration tool yet.

<a id="manual" name="manual"></a>
### From source

A binary started this way listens on `PORT` (default `8080`) on every interface; `HOST_BIND_ADDRESS` has no effect outside compose. On a machine other hosts can reach, block the port with a firewall.

Requirements:

- Go 1.27.5+
- Node.js 22+

```bash
git clone https://github.com/sjfehlen/hearthcycle.git
cd hearthcycle
npm ci
npm run build
export SECRET_KEY="$(node -e "console.log(require('crypto').randomBytes(32).toString('hex'))")"
go run ./cmd/ovumcy
```

Or keep the secret in a readable file and point `SECRET_KEY_FILE` at that path:

```bash
export SECRET_KEY_FILE=/absolute/path/to/ovumcy-secret.txt
go run ./cmd/ovumcy
```

PowerShell:

```powershell
$env:SECRET_KEY = node -e "console.log(require('crypto').randomBytes(32).toString('hex'))"
go run ./cmd/ovumcy
```

```powershell
$env:SECRET_KEY_FILE = "C:\\path\\to\\ovumcy-secret.txt"
go run ./cmd/ovumcy
```

<a id="demo" name="demo"></a>
<a id="screenshots" name="screenshots"></a>
## Demo and Screenshots

<p align="center">
  <img src="docs/demo.gif" alt="HearthCycle demo — sign up, onboarding, dashboard, calendar, settings, and dark theme" width="720">
</p>

<table>
  <tr>
    <th>Check today at a glance</th>
    <th>Review the month</th>
  </tr>
  <tr>
    <td><img src="docs/screenshots/dashboard.jpg" alt="HearthCycle dashboard screen"></td>
    <td><img src="docs/screenshots/calendar.jpg" alt="HearthCycle calendar screen"></td>
  </tr>
  <tr>
    <th>Export what you need</th>
    <th>Use a comfortable dark theme</th>
  </tr>
  <tr>
    <td><img src="docs/screenshots/settings-export.jpg" alt="HearthCycle export settings screen"></td>
    <td><img src="docs/screenshots/dark-theme.jpg" alt="HearthCycle dark theme screen"></td>
  </tr>
  <tr>
    <th>Get started quickly</th>
    <th>Install it on a phone</th>
  </tr>
  <tr>
    <td><img src="docs/screenshots/register.jpg" alt="HearthCycle registration screen"></td>
    <td align="center"><img src="docs/screenshots/install-prompt.png" alt="HearthCycle mobile install prompt" width="300"></td>
  </tr>
</table>

The privacy-safe hero demo asset pack, including the mobile install prompt capture contract, lives in [docs/hero-demo.md](docs/hero-demo.md).

<a id="why-ovumcy-exists" name="why-ovumcy-exists"></a>
<a id="how-ovumcy-is-different" name="how-ovumcy-is-different"></a>
## Why HearthCycle

Most cycle tracking apps start by asking you to sign up for a cloud account, then lean on analytics and third-party services you never really see.

HearthCycle goes the other way. You host it yourself, so the sensitive parts — your cycle history, your symptoms — stay with you. In return you get simple daily tracking and cycle insights that genuinely help, without handing your health data to anyone.

The table compares broad product models rather than specific brands, since privacy, export, and telemetry policies shift too often between apps to pin to names.

| Capability | HearthCycle | Local-first app | Cloud-first tracker |
| --- | --- | --- | --- |
| Self-hosted by the user or operator | :white_check_mark: | Device-local | :x: |
| No vendor account required | :white_check_mark: | :white_check_mark: | :x: |
| Multi-device browser access | :white_check_mark: | :x: | :white_check_mark: |
| No telemetry or ad trackers by product default | :white_check_mark: | Varies | Varies |
| Open data export | :white_check_mark: | Varies | Varies |
| Operator-controlled storage | :white_check_mark: | Device-only | :x: |

HearthCycle trades single-device simplicity for self-hosted control, operator-managed storage, and browser access from any device.

## Features

- Log the day-to-day: period days, flow intensity, symptoms, and free-form notes.
- Your own custom symptoms — create, rename, hide, or restore them, and past entries stay intact through all of it.
- Predictions for your next period, ovulation, fertile window, and cycle phase.
- Calendar and statistics views for spotting patterns over the longer term.
- Reminders, three ways: an in-app dashboard banner, webhook reminders to your own self-hosted ntfy/Gotify endpoint, and a private, read-only calendar (`.ics`) subscription.
- Install it to your phone's home screen — a web app manifest and install prompt, no service worker or offline cache.
- CSV and JSON export — for backups, for moving your data, or just for looking back.
- Optional OIDC sign-in in hybrid or SSO-only mode, with guarded owner auto-provision and provider logout.
- Optional TOTP two-factor authentication for owner sign-in, working with any RFC 6238 authenticator app (Google Authenticator, 1Password, Aegis, and the like).
- Speaks English, Russian, Spanish, French, German, and Italian.
- Runs self-hosted, either via Docker or as a single Go binary.

## How Predictions Work

HearthCycle works out ovulation, the fertile window, and your next period from the
dates you log. There are no sensors and no hormone readings involved; it is
calendar math, and the model is deliberately simple:

- Your next period is your last period start plus your typical cycle length (the
  median of your recent cycles).
- Ovulation is counted back from there. The luteal phase, from ovulation to the
  next period, is treated as about 14 days by default — and refined toward your
  own value when your temperature or cervical-mucus entries allow — so ovulation
  lands near cycle length minus the luteal length.
- The fertile window is the six days ending on ovulation day, since sperm can
  survive a few days and the egg about one.

These are estimates, not medical advice and not a form of contraception, and they
get less reliable for irregular cycles.

The full algorithm, with every constant and edge case, is in
[docs/cycle-prediction.md](docs/cycle-prediction.md). The worked examples there are
checked by reference tests, so the doc and the code stay in sync. You can read how
a prediction is made and check it against the numbers yourself.

## Reminders & Notifications

HearthCycle can surface an upcoming period or ovulation estimate through three self-hosted channels, all driven by the same prediction and the same owner-configurable lead time:

- **In-app dashboard banner** — shown automatically; the owner sets how many days ahead it appears (0–14, default 3) from Settings.
- **Webhook reminders** — the owner points Settings at their own webhook endpoint (a self-hosted ntfy, Gotify, or similar instance); delivery runs via the `ovumcy notify` CLI on your own schedule (cron, systemd timer, Docker one-shot, Task Scheduler) or an optional built-in daily scheduler, off by default (`REMINDER_SCHEDULER_ENABLED`).
- **Calendar (.ics) subscription** — the owner generates a private, read-only subscribe URL from Settings, shown once, for any calendar app that supports "subscribe by URL."

Every reminder — banner, webhook payload, and calendar feed alike — carries the same medical-safety framing as the rest of the app: these are estimates, not medical advice or a method of contraception.

Full setup steps, exact environment variables, and the CLI reference are in [docs/notifications.md](docs/notifications.md).

## Supported Languages

| Language | Code |
| --- | --- |
| English | `en` |
| Russian | `ru` |
| Spanish | `es` |
| French | `fr` |
| German | `de` |
| Italian | `it` |

All six are full first-party UI localizations. Operators set the instance default with `DEFAULT_LANGUAGE` (any code above); users switch language from the UI without changing deployment defaults.

## Privacy and Security

- No analytics, ad trackers, or remote telemetry, and no outbound network calls in the default configuration. Outbound traffic only happens when an owner opts into it: the server talks to the configured identity provider when OIDC is enabled, and to the owner's own webhook endpoint when webhook reminders are configured. Nothing is ever sent to the project maintainers, and no egress happens that the owner did not configure; see [docs/security/data-handling.md](docs/security/data-handling.md) for the canonical egress statement.
- First-party cookies only; see [docs/security/cryptography.md](docs/security/cryptography.md#cookies) for the full inventory and attributes.
- Data stays on infrastructure you control: SQLite by default, Postgres through the official example stacks.
- Automated security checks cover CodeQL, gosec, Trivy filesystem/container scans, and CycloneDX SBOM generation in GitHub Actions.
- Every published image is signed and attested; see [Verify the image](#verify-the-image) under Quick Start.

The security documentation index, the threat model, and the test-enforcement matrix are in [SECURITY.md](SECURITY.md). If you found a security issue, see its [Reporting a Vulnerability](SECURITY.md#reporting-a-vulnerability) section.

## Short FAQ

### Does HearthCycle require a cloud account?

No — you run it yourself, on your own server, with no vendor account in the middle.

### Where is the data stored?

On the server you deploy HearthCycle to. SQLite is the default and works out of the box; PostgreSQL is there when you want it for a more involved setup. Nothing leaves that server unless you switch it on yourself: the optional webhook reminders POST the predicted dates to a URL you choose, and a calendar app you subscribe to the `.ics` feed fetches those dates wherever it runs — onto Google's or Apple's servers if that is where your calendar lives.

### Does HearthCycle use analytics or ad trackers?

No. No analytics, no ad trackers, no telemetry baked in.

### Can I export my data?

Yes, and easily. Export to CSV or JSON whenever you like, so your records are always yours to take elsewhere. See [docs/export.md](docs/export.md) for the exact JSON shape, CSV columns, and stability contract.

### Is there an HTTP API specification?

Yes. The canonical JSON surface lives at `/api/v1/*` and is described in [docs/openapi.yaml](docs/openapi.yaml) (OpenAPI 3.1). `/api/v1/*` is the stable contract for external clients and wrappers — see [CONTRIBUTING.md](CONTRIBUTING.md) for the API Stability Contract. Building a wrapper? Start with `GET /api/v1/users/current` to confirm the session subject, then branch on the documented status code plus `error_detail.category` for error handling.

### Do I need technical knowledge to install HearthCycle?

Not much. If you're comfortable with the basics of Docker, the quick start will get you there — the repository ships a `docker-compose.yml` with working defaults, so you're not starting from a blank page.

### Is HearthCycle a medical product?

No. HearthCycle provides estimates and logs based on recorded data. It is not a medical device and should not be treated as diagnostic or treatment advice.

Period and fertile-window predictions in particular are statistical estimates derived from the cycle data you log. They are not a contraceptive method, a fertility treatment, or a substitute for medical care. Use a medically appropriate method when you need one.

## Configuration

Most self-hosted setups only need a small set of variables:

```env
TZ=UTC
DEFAULT_LANGUAGE=en
REGISTRATION_MODE=open
# Set one secret source before first start. SECRET_KEY wins if both are set.
SECRET_KEY=
# SECRET_KEY_FILE=/run/secrets/ovumcy_secret_key
PORT=8080
HOST_BIND_ADDRESS=127.0.0.1
COOKIE_SECURE=false

DB_DRIVER=sqlite
DB_PATH=data/ovumcy.db
# DATABASE_URL=postgres://ovumcy:change-me@127.0.0.1:5432/ovumcy?sslmode=disable

TRUST_PROXY_ENABLED=false
PROXY_HEADER=X-Forwarded-For
TRUSTED_PROXIES=127.0.0.1,::1
```

The essentials:

- Always set a strong secret through `SECRET_KEY` or `SECRET_KEY_FILE`; the file path must be readable by the running process, which for Docker means a path inside the container.
- `DEFAULT_LANGUAGE` accepts `en`, `ru`, `es`, `fr`, `de`, and `it`.
- `REGISTRATION_MODE` is `open` or `closed`; use `closed` for pre-provisioned or otherwise operator-restricted internet-facing instances where self-service sign-up must stay disabled.
- Set `COOKIE_SECURE=true` when serving over HTTPS, and enable `TRUST_PROXY_ENABLED` only behind a trusted reverse proxy.
- `HOST_BIND_ADDRESS=127.0.0.1` keeps the base compose path local. It is a compose setting, not an app setting: the binary ignores it and listens on `PORT` on every interface.
- `AUDIT_LOG_ENABLED` is off by default. Flip it to `true` only while investigating a specific incident: the resulting stream contains `user_id` and is as sensitive as the database. See [docs/security/logging.md](docs/security/logging.md#logging-policy).
- Keep database storage persistent, whether that is a SQLite volume/bind mount or operator-managed Postgres storage. Postgres requires `DATABASE_URL`.

Beyond the essentials:

- **Every variable, with defaults and comments:** [.env.example](.env.example).
- **Rate limits** (`RATE_LIMIT_*`): each limiter has a ceiling it cannot be widened past, let alone switched off; an out-of-range value is logged at boot and the default is used. Policy and ranges: [SECURITY.md › Rate Limits](SECURITY.md#rate-limits).
- **OIDC / SSO** (`OIDC_*`): optional, `hybrid` or `oidc_only` login modes, requires HTTPS plus `COOKIE_SECURE=true`. A verified email claim matching an existing local account does **not** link automatically; linking needs a password-confirmed step-up or the operator CLI. Setup, the account-linking contract, and the provider compatibility matrix (Keycloak, authentik, Authelia, Pocket ID, Dex, ZITADEL): [docs/oidc.md](docs/oidc.md).
- **Deployment, reverse proxies, backups, restores, upgrades, Postgres:** [docs/self-hosted.md](docs/self-hosted.md).

<a id="tech-stack" name="tech-stack"></a>
## Architecture

```text
Browser / Mobile Home Screen
            |
            v
   Reverse Proxy (optional)
            |
            v
       HearthCycle Server
            |
            v
SQLite (default) / PostgreSQL (advanced)
```

- **Browser UI**: server-rendered HTML templates with HTMX, plain JavaScript, and Tailwind CSS, plus mobile home-screen install support.
- **Go application**: a single service on Fiber and GORM that handles routing, templates, i18n, and domain logic.
- **Storage**: SQLite is the baseline default; Postgres is an advanced self-hosted option.
- **Deployment**: one binary or container, typically behind a reverse proxy.

For the internal layering, trust boundaries, and request lifecycle, see [docs/architecture.md](docs/architecture.md).

## Operator CLI

The binary includes a small local-only CLI for account provisioning, audit, removal, and emergency password reset. Treat it as operator-only access from a shell on the instance, never as remote administration.

```bash
go run ./cmd/ovumcy users create owner@example.com
printf '%s' "$OWNER_PASSWORD" | go run ./cmd/ovumcy users create owner@example.com
go run ./cmd/ovumcy users list
go run ./cmd/ovumcy users delete owner@example.com
go run ./cmd/ovumcy users delete owner@example.com --yes
go run ./cmd/ovumcy users delete --id 7
go run ./cmd/ovumcy users set-email --id 7 owner@example.com
go run ./cmd/ovumcy reset-password owner@example.com
go run ./cmd/ovumcy reset-password --id 7
go run ./cmd/ovumcy repair symptom-names
```

- `users create <email>` provisions an owner account, so an install script can set an instance up without opening registration, signing up, then closing it again. Run it once per person for household self-hosting: each owner's data stays isolated by `user_id`. `--skip-if-exists` makes re-runs idempotent (an existing email is skipped, never overwritten). The password never touches argv or the environment: an interactive terminal prompts twice with echo disabled, piped stdin supplies it as the first line. No recovery code is printed unless you pass `--show-recovery-code`, so none leaks into install logs. No health data passes through provisioning; each owner completes onboarding on first sign-in.
- `users list` prints a minimal audit table: `id`, `email`, `role`, display name, onboarding state, and creation time.
- `users delete <email>|--id <id>` removes the account together with its health data, after an explicit `DELETE` confirmation that quotes the stored address, id, and role — unless `--yes` is given. An address matching more than one row is refused, naming the ids; retry with `--id`.
- `users set-email --id <id> <email>` re-homes one account to a new address. It is the repair for an account whose stored email predates strict sign-in normalization and can no longer be signed in to or addressed by email; it validates the new address under the sign-in rule, refuses one another account already answers to, leaves the health record untouched, and bumps `auth_session_version` because the address is the login identity. Runbook: [docs/self-hosted.md](docs/self-hosted.md#an-account-cannot-sign-in-after-upgrading-email-stored-in-a-legacy-form).
- `reset-password <email>|--id <id>` prompts for a new password, validates it against the password policy, writes its bcrypt hash, and atomically bumps `auth_session_version` so every existing session is invalidated. Use it when an owner has lost both their password and their recovery code. `--id` exists for the same legacy-row reason as `set-email`, and an ambiguous address is refused rather than resolved to whichever row the database returns first.
- `notify` runs one webhook reminder pass and is meant to be scheduled (cron, systemd timer, Docker one-shot, Task Scheduler), not run continuously; `REMINDER_SCHEDULER_ENABLED` runs the same pass in-process instead. `webhook show|set <email>` inspects or configures an owner's webhook settings from the shell, the same settings the Settings page writes; it has no `--id` form and refuses an ambiguous address. Both: [docs/notifications.md](docs/notifications.md).
- `repair` lists the offline data repairs the binary carries; each inspects and reports by default and changes nothing until `--apply`. Unlike every other subcommand it opens the database *without* applying migrations, because it exists for the case where a migration is refusing to run — which also stops the server, so there is no application to fix the data in. Today it carries `symptom-names`, for an account holding two symptoms under the same name. Runbook: [docs/self-hosted.md](docs/self-hosted.md#duplicate-rows-that-refuse-a-migration).

Running the CLI against the shell-free container, and which subcommands need the server's restore fence: [docs/self-hosted.md](docs/self-hosted.md#running-the-operator-cli-against-the-container).

<a id="clients-and-deployment-models" name="clients-and-deployment-models"></a>
## Related Projects

- [HearthCycle for Home Assistant](https://github.com/sjfehlen/hearthcycle-ha) — sensors and a sidebar panel, using a HearthCycle API key.

## Development

Common commands from the repository root:

```bash
# scoped past node_modules/, where a vendored JS dep ships a .go file;
# -timeout 30m raises Go's 10-minute PER PACKAGE default, which internal/api
# outruns on a dev host (see TESTING.md)
go test ./cmd/... ./internal/... ./migrations/... ./scripts/... ./web/... -timeout 30m
npm run build
go run ./cmd/ovumcy
```

Project structure:

- `cmd/ovumcy` - application entrypoint and runtime bootstrap
- `internal/api` - HTTP transport, handlers, and response mapping
- `internal/services` - domain logic
- `internal/db` - persistence and migrations
- `web/` - templates, JavaScript, and CSS assets

CI runs staticcheck, `go vet`, tests, and the frontend build on pull requests and on the merge queue's validation of the commit that lands.
The post-merge run on `main` deliberately skips that work — the queue already proved this exact commit — and executes only the work the queue does not: the cross-browser e2e, image-smoke and Postgres-smoke lanes, and the image publish.
Dedicated security workflows run CodeQL plus `gosec`, `govulncheck`, Trivy filesystem/container scanning, and publish a CycloneDX image SBOM artifact for each scan run.

Beyond plain unit and integration tests, the suite uses property-based tests,
native fuzzing, reference-vector tests for the cycle math, and mutation testing to
verify the tests themselves catch real bugs. See **[TESTING.md](TESTING.md)** for
the full quality and security approach.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). HearthCycle is a personal project; issues and pull requests are welcome at [sjfehlen/hearthcycle](https://github.com/sjfehlen/hearthcycle).

## License

Copyright (C) 2026 Ovumcy Contributors.
Copyright (C) 2026 HearthCycle contributors.

HearthCycle is a modified version of [Ovumcy](https://github.com/ovumcy/ovumcy-web) and is
licensed under AGPL v3. See
[LICENSE](LICENSE) for the full text of the license.

If you run a modified version of HearthCycle as a network service, section 13 of the license
obliges you to make the complete source code of that version available to its users.

Third-party software redistributed with the built application (e.g. htmx) is listed with its
license in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
