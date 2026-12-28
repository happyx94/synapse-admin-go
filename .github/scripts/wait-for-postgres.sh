#!/usr/bin/env bash
# wait-for-postgres.sh CONTAINER USER [SECONDS]
#
# Waits until Postgres in CONTAINER accepts TCP connections three checks in a
# row. Checking over TCP matters: the image runs a socket-only server while it
# initialises the database and then restarts, so a plain pg_isready can pass
# too early. If the container exits it is started once more. A second exit, a
# missing container or the time limit fails the step and prints the log.
set -u
name=$1
user=$2
limit=${3:-120}

started=$(date +%s)
restarted=0
ok=0

logs() {
  echo "--- last lines of docker logs $name"
  docker logs "$name" 2>&1 | grep -iv 'password\|secret\|token' | tail -n "${LOG_LINES:-100}"
}

while :; do
  if docker exec "$name" pg_isready -q -h 127.0.0.1 -U "$user" 2>/dev/null; then
    ok=$((ok + 1))
    if [ "$ok" -ge 3 ]; then
      echo "$name is up after $(($(date +%s) - started))s"
      exit 0
    fi
  else
    ok=0
  fi

  state=$(docker inspect -f '{{.State.Status}}' "$name" 2>/dev/null || echo missing)
  case "$state" in
    exited | dead)
      code=$(docker inspect -f '{{.State.ExitCode}}' "$name")
      if [ "$restarted" = 1 ]; then
        echo "::error::$name exited again during startup (code $code)"
        logs
        exit 1
      fi
      echo "::warning::$name exited during startup (code $code), starting it once more"
      logs
      docker start "$name" > /dev/null
      restarted=1
      ok=0
      ;;
    missing)
      echo "::error::no container named $name"
      exit 1
      ;;
  esac

  if [ $(($(date +%s) - started)) -ge "$limit" ]; then
    echo "::error::$name not ready after ${limit}s"
    logs
    exit 1
  fi
  sleep 2
done
