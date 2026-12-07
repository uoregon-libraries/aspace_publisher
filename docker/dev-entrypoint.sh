#!/bin/sh
#
# Entrypoint for the "dev" image only. It compiles the mounted source, then runs
# it, so restarting a container picks up code changes. If the code doesn't
# compile, the container stops, and the error is at the end of its log.
set -eu

case ${1:-} in
  server) package=. ;;
  worker) package=./river_service ;;

  # Anything else (e.g., "podman compose run --rm web bash") runs as-is
  *) exec "$@" ;;
esac

echo "Compiling $1"
go build -o "/usr/local/bin/$1" "$package"
echo "Starting $1"
exec "$@"
