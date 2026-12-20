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

run() {
	docker run -d --name portfolio --restart unless-stopped \
		--network backend_default \
		--env-file "$env_file" \
		--read-only --cap-drop ALL --security-opt no-new-privileges \
		--memory 256m --pids-limit 256 \
		--log-opt max-size=10m --log-opt max-file=3 \
		"$1" >/dev/null
}

docker pull -q "$image"
prev=$(docker inspect -f '{{.Config.Image}}' portfolio 2>/dev/null || true)
docker rm -f portfolio >/dev/null 2>&1 || true
run "$image"

sleep 3
if [ "$(docker inspect -f '{{.State.Running}}' portfolio)" != true ]; then
	echo "deploy: $image did not stay up, logs:" >&2
	docker logs --tail 50 portfolio >&2 || true
	docker rm -f portfolio >/dev/null 2>&1 || true
	if [ -n "$prev" ]; then
		echo "deploy: rolling back to $prev" >&2
		run "$prev"
	fi
	exit 1
fi

# Only ever remove our own old image; never prune globally (the main project shares this Docker host).
if [ -n "$prev" ] && [ "$prev" != "$image" ]; then
	docker rmi "$prev" >/dev/null 2>&1 || true
fi
echo "deploy: running $image"
