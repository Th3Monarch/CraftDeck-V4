#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-4.1.0}"
SKIP_FRONTEND="${SKIP_FRONTEND:-0}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="${ROOT_DIR}/build/bin"
ICON_PATH="${ROOT_DIR}/build/appicon.png"

cd "${ROOT_DIR}"

echo "==> Building CraftDeck v${VERSION} for Linux (x86_64)..."
BUILD_ARGS=(-clean -tags webkit2_41 -ldflags "-X minecraft-server-manager/internal/updater.AppVersion=${VERSION}")
if [[ "${SKIP_FRONTEND}" == "1" ]]; then
  BUILD_ARGS+=(-s)
fi
wails build "${BUILD_ARGS[@]}"

RAW_BIN="${BIN_DIR}/CraftDeck"
if [[ ! -f "${RAW_BIN}" ]]; then
  echo "ERROR: Expected compiled binary not found at ${RAW_BIN}" >&2
  exit 1
fi
chmod +x "${RAW_BIN}"

# ── 1. Package AppImage (x86_64) ────────────────────────────────────────────
APPIMAGE_OUT="${BIN_DIR}/CraftDeck-v${VERSION}-linux-x86_64.AppImage"
APPDIR="$(mktemp -d)"
chmod 0755 "${APPDIR}"
trap 'rm -rf "${APPDIR}" "${DEB_ROOT:-}"' EXIT

mkdir -p "${APPDIR}/usr/bin" "${APPDIR}/usr/share/applications" "${APPDIR}/usr/share/icons/hicolor/256x256/apps"
cp "${RAW_BIN}" "${APPDIR}/usr/bin/craftdeck"
chmod 755 "${APPDIR}/usr/bin/craftdeck"
cp "${ICON_PATH}" "${APPDIR}/craftdeck.png"
cp "${ICON_PATH}" "${APPDIR}/usr/share/icons/hicolor/256x256/apps/craftdeck.png"

cat > "${APPDIR}/craftdeck.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=CraftDeck
Comment=Local Minecraft Server Manager
Exec=craftdeck
Icon=craftdeck
Terminal=false
Categories=Game;
StartupWMClass=craftdeck
EOF
cp "${APPDIR}/craftdeck.desktop" "${APPDIR}/usr/share/applications/craftdeck.desktop"

cat > "${APPDIR}/AppRun" <<'EOF'
#!/usr/bin/env bash
HERE="$(dirname "$(readlink -f "$0")")"
exec "${HERE}/usr/bin/craftdeck" "$@"
EOF
chmod 755 "${APPDIR}/AppRun"

APPIMAGETOOL="${APPIMAGETOOL:-}"
if [[ -z "${APPIMAGETOOL}" ]]; then
  if command -v appimagetool >/dev/null 2>&1; then
    APPIMAGETOOL="$(command -v appimagetool)"
  else
    APPIMAGETOOL="${BIN_DIR}/appimagetool-x86_64.AppImage"
    if [[ ! -f "${APPIMAGETOOL}" ]]; then
      echo "==> Downloading appimagetool..."
      curl -fsSL -o "${APPIMAGETOOL}" \
        "https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage"
      chmod +x "${APPIMAGETOOL}"
    fi
  fi
fi

echo "==> Creating ${APPIMAGE_OUT}..."
chmod -R a+rX "${APPDIR}"
chmod 0755 "${APPDIR}/AppRun"
rm -f "${APPIMAGE_OUT}"
ARCH=x86_64 "${APPIMAGETOOL}" --appimage-extract-and-run "${APPDIR}" "${APPIMAGE_OUT}"
chmod +x "${APPIMAGE_OUT}"

# ── 2. Package Debian (.deb, amd64) ─────────────────────────────────────────
DEB_OUT="${BIN_DIR}/CraftDeck-v${VERSION}-linux-amd64.deb"
DEB_ROOT="$(mktemp -d)"
chmod 0755 "${DEB_ROOT}"
mkdir -p "${DEB_ROOT}/DEBIAN" "${DEB_ROOT}/usr/bin" "${DEB_ROOT}/usr/share/applications" "${DEB_ROOT}/usr/share/icons/hicolor/256x256/apps"
cp "${RAW_BIN}" "${DEB_ROOT}/usr/bin/craftdeck"
chmod 755 "${DEB_ROOT}/usr/bin/craftdeck"
cp "${APPDIR}/craftdeck.desktop" "${DEB_ROOT}/usr/share/applications/craftdeck.desktop"
cp "${ICON_PATH}" "${DEB_ROOT}/usr/share/icons/hicolor/256x256/apps/craftdeck.png"

cat > "${DEB_ROOT}/DEBIAN/control" <<EOF
Package: craftdeck
Version: ${VERSION}
Section: games
Priority: optional
Architecture: amd64
Depends: libgtk-3-0, libwebkit2gtk-4.1-0
Maintainer: Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
Homepage: https://craftdeck-minecraft.vercel.app
Description: CraftDeck - Local Minecraft Server Manager
 Create and manage local Minecraft servers (Paper, Purpur, Folia, Fabric,
 Quilt, NeoForge, Forge, Arclight, Mohist, Vanilla) with Modrinth & CurseForge
 integration, modpacks, datapacks, Pinggy.io/playit.gg tunnels and Tailscale.
EOF

echo "==> Creating ${DEB_OUT}..."
chmod 0755 "${DEB_ROOT}/DEBIAN"
chmod -R a+rX "${DEB_ROOT}/usr"
rm -f "${DEB_OUT}"
dpkg-deb --build --root-owner-group "${DEB_ROOT}" "${DEB_OUT}"

# ── 3. Linux checksums ──────────────────────────────────────────────────────
(
  cd "${BIN_DIR}"
  sha256sum "$(basename "${APPIMAGE_OUT}")" "$(basename "${DEB_OUT}")" > SHA256SUMS-linux.txt
)

echo "==> Linux artifacts ready:"
ls -lh "${APPIMAGE_OUT}" "${DEB_OUT}" "${BIN_DIR}/SHA256SUMS-linux.txt"
