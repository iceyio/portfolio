# Deploying to the VPS

CI (`.github/workflows/ci.yml`) runs tests on every push and PR. On push to `main` it builds the
image, pushes `ghcr.io/iceyio/portfolio:<sha>` and `:latest`, then SSHes to the VPS and runs
`deploy.sh <sha>`. The deploy job is skipped until the `VPS_HOST` repo variable exists.

The container runs on its own Docker network, `portfolio_net`, shared only with the existing Caddy, which
reaches it as `portfolio:8080`. It cannot reach any other container. No host port is published.
The mascot hit count is the only stored data. It lives in the `portfolio_data` volume, which `deploy.sh`
creates on first use; do not remove it.
CI does not update `/opt/portfolio/deploy.sh`: after changing `deploy/deploy.sh`, copy it to the VPS again.

## One-time setup

1. **DNS (name.com):** `A  @  <vps-ip>` and `CNAME  www  immanuelisaiah.dev`.
2. **GHCR:** after the first CI run, open the `portfolio` package settings on GitHub and set its
   visibility to public, so the VPS can pull without credentials.
3. **Brevo:** verify `immanuelisaiah.dev` as a sender domain (Brevo gives DKIM/DMARC records to
   add at name.com). `CONTACT_FROM` must be an address on it.
4. **VPS files:**
   ```sh
   mkdir -p /opt/portfolio
   # copy deploy/deploy.sh to /opt/portfolio/deploy.sh, chmod 700
   cat > /opt/portfolio/.env <<'ENV'
   BREVO_API_KEY=...
   CONTACT_FROM=hello@immanuelisaiah.dev
   CONTACT_TO=you@example.com
   GITHUB_TOKEN=...   # optional, raises the GitHub API rate limit
   TURNSTILE_SITE_KEY=...     # optional, both keys turn on the Cloudflare Turnstile check on the contact form
   TURNSTILE_SECRET_KEY=...
   ENV
   chmod 600 /opt/portfolio/.env
   ```
   Create the network and attach the running Caddy (no restart needed):
   ```sh
   docker network create portfolio_net
   docker network connect portfolio_net <caddy-container>
   ```
   Also add `portfolio_net` to Caddy's compose file, as an `external: true` network and in the Caddy
   service's `networks` (keep its current ones). Otherwise the link is lost when Caddy is recreated.
   Moving an existing install: do both steps before copying the new `deploy.sh` and deploying.
5. **Deploy key:** generate a key used only by CI (`ssh-keygen -t ed25519 -f portfolio_deploy -N ''`)
   and add this line to `/root/.ssh/authorized_keys` on the VPS. `restrict` plus `command=` means
   the key can only run `deploy.sh`, nothing else:
   ```
   restrict,command="/opt/portfolio/deploy.sh" ssh-ed25519 AAAA... portfolio-ci
   ```
6. **Tailscale (so CI deploys over Tailscale instead of public port 22):**
   - On the VPS: install Tailscale (`curl -fsSL https://tailscale.com/install.sh | sh`), allow `41641/udp` and `tailscale0` port `22/tcp` in UFW, run `tailscale up --hostname=portfolio-vps`, approve the node, and disable key expiry for `portfolio-vps` in the Tailscale admin console.
   - In Tailscale **Access Controls**, define `"tagOwners": { "tag:ci": ["autogroup:admin"] }`.
   - In Tailscale **Settings → Trust credentials → OAuth**, generate a client with **Devices → Auth Keys (Write)** scoped to `tag:ci`.
7. **GitHub repo settings:**
   - secret `TS_OAUTH_CLIENT_ID` and secret `TS_OAUTH_SECRET`: from step 6
   - secret `VPS_DEPLOY_KEY`: the private key from step 5
   - secret `VPS_KNOWN_HOSTS`: output of `ssh-keyscan -t ed25519 <vps-tailscale-ip>`
   - environment `production` (Settings, Environments)
   - variable `VPS_HOST`: `<vps-tailscale-ip>` (`tailscale ip -4` on the VPS; set this last; it turns deploys on)
8. **Caddy:** back up the Caddyfile, append `deploy/Caddyfile.snippet`, then reload in place.
   Reload validates first and keeps the old config if the new one is broken. Never restart the
   Caddy container to apply this: a bad config would then take the main site down.
   ```sh
   cp <path-to>/Caddyfile /root/Caddyfile.bak.$(date +%F)
   # Append with >> so the file keeps its inode: Caddy sees it through a single-file bind mount,
   # and editors that save by replacing the file would leave the container reading the old one.
   cat Caddyfile.snippet >> <path-to>/Caddyfile
   docker exec <caddy-container> caddy reload --config /etc/caddy/Caddyfile
   ```

## Rollback

Re-run an older commit's `deploy` job from the Actions tab, or on the VPS:
`/opt/portfolio/deploy.sh <older sha>`. If a new container crashes or does not answer over HTTP,
`deploy.sh` puts the previous one back automatically.
