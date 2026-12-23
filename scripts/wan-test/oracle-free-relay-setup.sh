#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Despliegue idempotente de CraftDeck Relay nativo (Go TLS 1.3) en Linux amd64
# Compatible con Oracle Cloud Always Free (VM.Standard.E2.1.Micro) sin coste adicional.
#
# IMPORTANTE antes de ejecutar:
# 1. Confirmar elegibilidad Always Free (NO depender de creditos temporales).
# 2. NO subir session.token.dpapi de Windows; subir SOLO:
#      public-node/relay.crt
#      public-node/relay.key
#      public-node/session.token
#      craftdeck-relay-linux-amd64
# 3. Variables opcionales:
#      RELAY_BIN=/ruta/craftdeck-relay-linux-amd64
#      CREDS_DIR=/ruta/public-node
#      ALLOW_PORTS="25565,19132"        # agrega 19133 si usas Geyser transport=both
#      HOST_CIDR="203.0.113.5/32"       # recomendado para restringir 7000/TCP al anfitrion
set -euo pipefail

RELAY_BIN="${RELAY_BIN:-./craftdeck-relay-linux-amd64}"
CREDS_DIR="${CREDS_DIR:-./public-node}"
ALLOW_PORTS="${ALLOW_PORTS:-25565,19132}"
CONTROL_PORT="${CONTROL_PORT:-7000}"
HOST_CIDR="${HOST_CIDR:-}"
INSTALL_DIR="/opt/craftdeck-relay"
BIN_DEST="/usr/local/bin/craftdeck-relay"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Ejecuta con sudo." >&2
  exit 1
fi
for f in relay.crt relay.key session.token; do
  if [[ ! -f "${CREDS_DIR}/${f}" ]]; then
    echo "Falta ${CREDS_DIR}/${f}" >&2
    exit 1
  fi
done
if [[ -f "${CREDS_DIR}/session.token.dpapi" ]]; then
  echo "ERROR: session.token.dpapi es exclusivo de Windows. Retiralo antes de desplegar." >&2
  exit 1
fi
if [[ ! -f "${RELAY_BIN}" ]]; then
  echo "Falta el binario ${RELAY_BIN}" >&2
  exit 1
fi

if ! id -u cdrelay >/dev/null 2>&1; then
  useradd --system --home "${INSTALL_DIR}" --shell /usr/sbin/nologin cdrelay
fi

install -d -o cdrelay -g cdrelay -m 0700 "${INSTALL_DIR}" "${INSTALL_DIR}/public-node"
install -o cdrelay -g cdrelay -m 0600 "${CREDS_DIR}/relay.crt" "${CREDS_DIR}/relay.key" "${CREDS_DIR}/session.token" "${INSTALL_DIR}/public-node/"
install -o root -g cdrelay -m 0750 "${RELAY_BIN}" "${BIN_DEST}"

# Comprobar que otra cuenta ordinaria NO puede leer session.token
if sudo -u nobody test -r "${INSTALL_DIR}/public-node/session.token"; then
  echo "FALLO DE SEGURIDAD: nobody puede leer session.token" >&2
  exit 1
fi
echo "OK: lectura de session.token denegada a 'nobody'."

# Mostrar ayuda real del binario instalado
"${BIN_DEST}" -h || true

# Firewall UFW (si esta presente): exponer SOLO puertos de juego y control restringido
if command -v ufw >/dev/null 2>&1; then
  IFS=',' read -ra PORTS <<< "${ALLOW_PORTS}"
  for p in "${PORTS[@]}"; do
    p="$(echo "${p}" | tr -d ' ')"
    if [[ "${p}" == "25565" ]]; then
      ufw allow "${p}/tcp" comment "CraftDeck Java"
    else
      ufw allow "${p}/tcp" comment "CraftDeck Bedrock signal"
      ufw allow "${p}/udp" comment "CraftDeck Bedrock game"
    fi
  done
  if [[ -n "${HOST_CIDR}" ]]; then
    ufw allow from "${HOST_CIDR}" to any port "${CONTROL_PORT}" proto tcp comment "CraftDeck Relay control"
  else
    echo "AVISO: sin HOST_CIDR, configura manualmente el firewall para ${CONTROL_PORT}/TCP."
  fi
fi

CIDR_ARG=""
if [[ -n "${HOST_CIDR}" ]]; then
  CIDR_ARG="-control-cidr ${HOST_CIDR}"
fi

cat > /etc/systemd/system/craftdeck-relay.service <<EOF
[Unit]
Description=CraftDeck Native Go TLS 1.3 Relay
After=network-online.target
Wants=network-online.target

[Service]
User=cdrelay
Group=cdrelay
WorkingDirectory=${INSTALL_DIR}
ExecStart=${BIN_DEST} -dir ${INSTALL_DIR}/public-node -bind 0.0.0.0 -port ${CONTROL_PORT} -allow ${ALLOW_PORTS} ${CIDR_ARG} -max-tcp 128 -max-udp 256 -stats-interval 60s
ExecReload=/bin/kill -HUP \$MAINPID
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
echo "Servicio instalado en /etc/systemd/system/craftdeck-relay.service"
echo "Iniciar:  sudo systemctl enable --now craftdeck-relay"
echo "Logs UTC: sudo journalctl -u craftdeck-relay -f"
echo "Rotar token (sin reinicio): reemplazar session.token (0600 cdrelay) y ejecutar sudo systemctl reload craftdeck-relay"
echo "Detener:  sudo systemctl stop craftdeck-relay"
