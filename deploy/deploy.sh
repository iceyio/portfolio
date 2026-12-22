#!/bin/sh
# Runs on the VPS as the forced command of the CI deploy key (see deploy/README.md).
# Usage: deploy.sh <40-char commit sha>   (over SSH the sha arrives in SSH_ORIGINAL_COMMAND)
set -eu

tag="${SSH_ORIGINAL_COMMAND:-${1:-}}"
if ! printf '%s' "$tag" | grep -Eqx '[0-9a-f]{40}'; then
	echo "deploy: expected a commit sha, got '$tag'" >&2
	exit 2
fi

image="ghcr.io/iceyio/portfolio:$tag"
env_file=/opt/portfolio/.env
network=portfolio_net # shared only with Caddy; see deploy/README.md

run() {
	docker run -d --name portfolio --restart unless-stopped \
		--network "$network" \
		--env-file "$env_file" \
		-v portfolio_data:/data -e HITS_FILE=/data/hits \
		--read-only --cap-drop ALL --security-opt no-new-privileges \
		--memory 256m --cpus 1 --pids-limit 256 \
		--log-opt max-size=10m --log-opt max-file=3 \
		"$1" >/dev/null
}

# Check what we need before touching the running container.
command -v curl >/dev/null || { echo "deploy: curl is not installed" >&2; exit 1; }
docker network inspect "$network" >/dev/null || { echo "deploy: create the $network network first (deploy/README.md)" >&2; exit 1; }

docker pull -q "$image"
prev=$(docker inspect -f '{{.Config.Image}}' portfolio 2>/dev/null || true)
docker stop -t 8 portfolio >/dev/null 2>&1 || true # lets the app save the mascot hit count
docker rm -f portfolio >/dev/null 2>&1 || true

rollback() {
	if docker inspect portfolio >/dev/null 2>&1; then
		docker logs --tail 50 portfolio >&2 || true
		docker rm -f portfolio >/dev/null 2>&1 || true
	fi
	if [ -n "$prev" ]; then
		echo "deploy: rolling back to $prev" >&2
		run "$prev"
	fi
	exit 1
}

if ! run "$image"; then
	echo "deploy: failed to start $image" >&2
	rollback
fi

# True once the app answers over HTTP; gives up after about 10 tries.
answers() {
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' portfolio 2>/dev/null || true)
		if [ -n "$ip" ] && curl -fsS -m 2 -o /dev/null "http://$ip:8080/robots.txt" 2>/dev/null; then
			return 0
		fi
		sleep 1
	done
	return 1
}

sleep 3
if ! answers; then
	echo "deploy: $image does not answer on port 8080, logs:" >&2
	rollback
fi
state=$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' portfolio 2>/dev/null || true)
if [ "$state" != "true 0" ]; then
	echo "deploy: $image did not stay up (state: ${state:-unknown}), logs:" >&2
	rollback
fi

# Only ever remove our own old image; never prune globally (the main project shares this Docker host).
if [ -n "$prev" ] && [ "$prev" != "$image" ]; then
	docker rmi "$prev" >/dev/null 2>&1 || true
fi
echo "deploy: running $image"
