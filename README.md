Source code for [immanuelisaiah.dev](https://immanuelisaiah.dev)

## Run locally

Requires Go 1.27+.

```bash
PORT=8080 go run .
```

Run checks and tests:

```bash
go vet ./... && go test -race ./...
```

## Docker

```bash
docker build -t portfolio .
docker run -p 8080:8080 portfolio
```

## Environment variables

| Variable               | Description                                                                                  |
| ---------------------- | -------------------------------------------------------------------------------------------- |
| `PORT`                 | HTTP port to listen on (default `8080`)                                                      |
| `CONTACT_DEV`          | Set to `1` or `true` to log contact form submissions instead of sending email                |
| `BREVO_API_KEY`        | Brevo API key for sending contact form emails                                                |
| `CONTACT_FROM`         | Sender email address (must be verified in Brevo; defaults to `email` in `content/site.json`) |
| `CONTACT_TO`           | Recipient email address (defaults to `email` in `content/site.json`)                         |
| `TURNSTILE_SITE_KEY`   | Cloudflare Turnstile site key (enabled when both Turnstile keys are set)                     |
| `TURNSTILE_SECRET_KEY` | Cloudflare Turnstile secret key                                                              |
| `HITS_FILE`            | File path to persist the mascot hit counter across restarts                                  |
