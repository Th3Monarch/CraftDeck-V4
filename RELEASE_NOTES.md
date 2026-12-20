# 🚀 CraftDeck v4.0.5 — Patch Log

Primera versión de CraftDeck con **soporte nativo para Linux (x86_64 · Beta)**, además de **instancia única (`SingleInstanceLock`)**, aviso nativo en la bandeja del sistema y cierre limpio desde el instalador y auto-actualizador (`/RELAUNCH`).

---

## 🐧 Soporte Nativo para Linux (x86_64 · Beta)

- **Paquetes oficiales `.AppImage` y `.deb`**:
  - **`CraftDeck-v4.0.5-linux-x86_64.AppImage`** (universal para la mayoría de distribuciones x86_64).
  - **`CraftDeck-v4.0.5-linux-amd64.deb`** (Ubuntu / Debian y derivadas).
  - Compilados automáticamente en CI sobre `ubuntu-22.04` con **WebKit2GTK 4.1**, acompañados de **`SHA256SUMS.txt`** unificado con Windows.
- **Rutas nativas, Java y Modloaders**:
  - Configuración y datos en `~/.config/craftdeck` (en Windows se mantiene `%APPDATA%\MinecraftServerManager`).
  - Descarga segura de Java en formato `.tar.gz` con detección automática de JDKs instalados en Linux.
  - Soporte automático de **`unix_args.txt`** para servidores modernos de **Forge / NeoForge**.
- **Bandeja del sistema D-Bus**:
  - Integración nativa en Linux mediante **`StatusNotifierItem`** / `dbusmenu` y notificaciones de escritorio.
  - Respaldo seguro con diálogo de confirmación si el entorno de escritorio no dispone de bandeja del sistema.
- **Red, Firewall y Tailscale adaptados a Linux**:
  - Detección automática de Firewall (**`ufw`** / **`firewalld`**) con apertura en 1 clic mediante **`pkexec`** y comando listo para copiar.
  - Soporte de **Tailscale** en Linux con ayuda de permisos/operador.
  - Interfaz multiplataforma que oculta automáticamente opciones exclusivas de Windows (como Radmin VPN).
- **Auto-Actualizador 1-clic en Linux**:
  - Actualización directa verificada mediante **SHA-256 *fail-closed*** para **`AppImage`** (reemplazo atómico y relanzamiento automático).
  - Aviso directo para instalaciones **`.deb`** indicando la descarga del nuevo paquete.

---

## 🪟 Instancia Única, Bandeja y Actualizador (`/RELAUNCH`)

- **Instancia única (`SingleInstanceLock`)**:
  - Identificador fijo para la aplicación: al abrir una segunda instancia de CraftDeck, se restaura y trae al frente la ventana existente (incluso si estaba oculta en la bandeja del sistema) y la segunda instancia se cierra.
- **Aviso nativo en bandeja**:
  - La primera vez que CraftDeck se oculta a la bandeja muestra la notificación: *"CraftDeck sigue activo en la bandeja con tu servidor encendido"*.
- **Cierre limpio en actualizaciones**:
  - El instalador NSIS y el auto-actualizador (`/S /RELAUNCH`) ahora envían una señal de cierre limpio (`WM_CRAFTDECK_QUIT` / `WMTrayQuit`) para cerrar correctamente la app aunque esté oculta en la bandeja.

---

## ⚠️ Fase Beta y Compatibilidad

- CraftDeck sigue en **fase de pruebas (beta)** y puede presentar fallos puntuales.
- Disponible para **Windows 10/11 (x64)** y **Linux (x86_64 · Beta)**.

---

## ⬇️ Descarga y Verificación

### Windows
1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.0.5.exe`** (o **`CraftDeck-Portable-v4.0.5.exe`** si prefieres no instalar) desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.0.5.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **AppImage (universal):**
   ```bash
   chmod +x CraftDeck-v4.0.5-linux-x86_64.AppImage
   ./CraftDeck-v4.0.5-linux-x86_64.AppImage
   ```
2. **Debian / Ubuntu (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v4.0.5-linux-amd64.deb
   ```
3. Verifica la integridad con **`SHA256SUMS.txt`**:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```

### Enlaces Oficiales
- Web oficial: **https://craftdeck-minecraft.vercel.app/**
- Discord oficial: **https://discord.gg/Mw46Dmacma**
