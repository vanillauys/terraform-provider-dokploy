#!/bin/sh
# Installs the pinned Dokploy release into the Docker daemon of this machine:
# the runner in CI, the docker-in-docker sandbox of up.sh on a workstation.
# Run it as root, and only on a disposable machine. It follows
# https://docs.dokploy.com/docs/core/manual-installation ("Existing Docker
# Swarm") and not https://dokploy.com/install.sh, which changes without notice
# and stops when a host process listens on port 80 or 443.
#
# To move the pin, change DOKPLOY_IMAGE, start a fresh rig, and update the
# census (internal/client/census_test.go). DOKPLOY_VERSION=v0.31.13 installs
# another release instead of the pin.
set -eu

DOKPLOY_IMAGE=dokploy/dokploy:v0.32.3@sha256:9d4572d11a15634355b882be14da839750ed3a252d218deb7f8de6e77a09d352
POSTGRES_IMAGE=postgres:16@sha256:8c56a5f8982cf54400049fdfa1887ac6c3894f9a3c2e1c96646a69a7b9751084
TRAEFIK_IMAGE=traefik:v3.8.3@sha256:1b619d8d1a5b81c0669c88bb131d09e8fbf578f5105e6d4bc516121ef7db0a09
if [ -n "${DOKPLOY_VERSION:-}" ]; then
  DOKPLOY_IMAGE="dokploy/dokploy:$DOKPLOY_VERSION"
fi

echo "installing $DOKPLOY_IMAGE" >&2
pids=
for image in "$DOKPLOY_IMAGE" "$POSTGRES_IMAGE" "$TRAEFIK_IMAGE"; do
  docker pull -q "$image" >&2 &
  pids="$pids $!"
done
for pid in $pids; do wait "$pid"; done

docker swarm init --advertise-addr 127.0.0.1 >/dev/null
docker network create --driver overlay --attachable dokploy-network >/dev/null
mkdir -p /etc/dokploy
chmod 755 /etc/dokploy
openssl rand -hex 16 | docker secret create dokploy_postgres_password - >/dev/null
openssl rand -hex 32 | docker secret create dokploy_auth_secret - >/dev/null

# dnsrr: some nested Docker hosts cannot route the virtual IP of a Swarm
# service, and Dokploy then never reaches its database.
docker service create --detach --name dokploy-postgres \
  --constraint 'node.role==manager' --endpoint-mode dnsrr --network dokploy-network \
  --env POSTGRES_USER=dokploy --env POSTGRES_DB=dokploy \
  --secret source=dokploy_postgres_password,target=/run/secrets/postgres_password \
  --env POSTGRES_PASSWORD_FILE=/run/secrets/postgres_password \
  --mount type=volume,source=dokploy-postgres,target=/var/lib/postgresql/data \
  "$POSTGRES_IMAGE" >/dev/null

docker service create --detach --name dokploy \
  --constraint 'node.role==manager' --endpoint-mode dnsrr --network dokploy-network \
  --mount type=bind,source=/var/run/docker.sock,target=/var/run/docker.sock \
  --mount type=bind,source=/etc/dokploy,target=/etc/dokploy \
  --mount type=volume,source=dokploy,target=/root/.docker \
  --secret source=dokploy_postgres_password,target=/run/secrets/postgres_password \
  --secret source=dokploy_auth_secret,target=/run/secrets/dokploy_auth_secret \
  --publish published=3000,target=3000,mode=host \
  --update-parallelism 1 --update-order stop-first \
  --env RELEASE_TAG=latest \
  --env POSTGRES_PASSWORD_FILE=/run/secrets/postgres_password \
  --env BETTER_AUTH_SECRET_FILE=/run/secrets/dokploy_auth_secret \
  "$DOKPLOY_IMAGE" >/dev/null

# Dokploy writes the Traefik configuration on its first start.
i=0
until [ -f /etc/dokploy/traefik/traefik.yml ]; do
  i=$((i + 1))
  if [ "$i" -gt 90 ]; then
    echo "Dokploy did not start in 180 seconds" >&2
    docker service ps --no-trunc dokploy >&2
    docker service logs --tail 100 dokploy >&2
    exit 1
  fi
  sleep 2
done

# No published ports: no test sends a request through Traefik, and some GitHub
# runners already use port 443 (actions/runner-images#15496).
docker run -d --name dokploy-traefik --restart always --network dokploy-network \
  -v /etc/dokploy/traefik/traefik.yml:/etc/traefik/traefik.yml \
  -v /etc/dokploy/traefik/dynamic:/etc/dokploy/traefik/dynamic \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  "$TRAEFIK_IMAGE" >/dev/null
