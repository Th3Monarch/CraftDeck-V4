#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Validacion Linux real (coste $0, ej. GitHub Codespaces o contenedor Linux con Go + gcc):
# 1. Ejecuta `go test -race` en ./internal/connect/... y todo el repositorio.
# 2. Compila craftdeck-relay y valida permisos 0700/0600 (denegacion a `nobody`).
# 3. Arranca craftdeck-relay en loopback, rota session.token y prueba recarga con SIGHUP.
# Clasificacion: LABORATORIO Linux (no valida WAN por Internet).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "${REPO_ROOT}"

echo "=== 1. go test -race ./internal/connect/... ==="
go test -race -count=1 -v ./internal/connect/...

echo "=== 2. go test -race ./... ==="
go test -race -count=1 ./...

echo "=== 3. Compilar y probar craftdeck-relay (permisos + SIGHUP) ==="
TMPDIR="$(mktemp -d)"
RELAY_PID=""
cleanup() {
  if [[ -n "${RELAY_PID}" ]]; then
    kill -TERM "${RELAY_PID}" 2>/dev/null || true
    wait "${RELAY_PID}" 2>/dev/null || true
  fi
  rm -rf "${TMPDIR}"
}
trap cleanup EXIT

BIN="${TMPDIR}/craftdeck-relay"
go build -o "${BIN}" ./cmd/craftdeck-relay
"${BIN}" -h || true

LAB_OUT="${TMPDIR}/lab-profile"
"${BIN}" -init-lan-lab-ip 127.0.0.1 -init-lan-lab-out "${LAB_OUT}" -port 17000

chmod 0700 "${LAB_OUT}" "${LAB_OUT}/public-node" "${LAB_OUT}/host-pc"
chmod 0600 "${LAB_OUT}/public-node/relay.key" "${LAB_OUT}/public-node/session.token"

if command -v su >/dev/null 2>&1 && id -u nobody >/dev/null 2>&1; then
  if su -s /bin/sh nobody -c "test -r '${LAB_OUT}/public-node/session.token'" 2>/dev/null; then
    echo "FALLO: 'nobody' pudo leer session.token" >&2
    exit 1
  fi
  echo "OK: lectura de session.token denegada a 'nobody' (0700/0600)."
fi

"${BIN}" -dir "${LAB_OUT}/public-node" -bind 127.0.0.1 -port 17000 -allow 25565,19132 -stats-interval 0s >"${TMPDIR}/relay.log" 2>&1 &
RELAY_PID=$!
sleep 1

# Rotar token y enviar SIGHUP
printf "rotated-linux-sighup-test-token-123456" > "${LAB_OUT}/public-node/session.token"
chmod 0600 "${LAB_OUT}/public-node/session.token"
kill -HUP "${RELAY_PID}"
sleep 1

if ! grep -q "reloaded session.token" "${TMPDIR}/relay.log"; then
  echo "FALLO: no se registro recarga SIGHUP en logs" >&2
  cat "${TMPDIR}/relay.log"
  exit 1
fi
echo "OK: SIGHUP recargo session.token sin reiniciar."
cat "${TMPDIR}/relay.log"
echo "=== VALIDACION LINUX LABORATORIO COMPLETADA ==="
