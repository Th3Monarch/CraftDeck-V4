<div align="center">

<img src="build/appicon.png" alt="CraftDeck Icon" width="112" height="112" />

# CraftDeck — Gestor Local de Servidores Minecraft

**Crea, configura y administra servidores locales de Minecraft en una aplicación de escritorio nativa, ligera y multiplataforma para Windows y Linux.**

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Wails v2](https://img.shields.io/badge/Wails-v2.17-DF0000?style=flat-square)](https://wails.io/)
[![TypeScript](https://img.shields.io/badge/TypeScript-Vite%206-3178C6?style=flat-square&logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Windows x64](https://img.shields.io/badge/Windows-10%2F11%20x64-0078D6?style=flat-square&logo=windows&logoColor=white)](https://github.com/Th3Monarch/CraftDeck-V4/releases)
[![Linux x86_64 Beta](https://img.shields.io/badge/Linux-x86__64%20Beta-FCC624?style=flat-square&logo=linux&logoColor=black)](https://github.com/Th3Monarch/CraftDeck-V4/releases)
[![Release](https://img.shields.io/github/v/release/Th3Monarch/CraftDeck-V4?style=flat-square&color=22c55e)](https://github.com/Th3Monarch/CraftDeck-V4/releases)
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg?style=flat-square)](LICENSE)

[⬇ Descargar desde la Web Oficial](https://craftdeck-minecraft.vercel.app/) · [💬 Discord Oficial](https://dsc.gg/craftdeckv4) · [📦 GitHub Releases](https://github.com/Th3Monarch/CraftDeck-V4/releases) · [🐛 Reportar un bug](https://github.com/Th3Monarch/CraftDeck-V4/issues)

[TikTok](https://www.tiktok.com/@craftdeck.v4) · [Instagram](https://www.instagram.com/craftdeckv4/) · [YouTube](https://www.youtube.com/@craftdeckv4)

</div>

---

## ✨ ¿Qué es CraftDeck?

**CraftDeck** es una aplicación de escritorio 100% nativa para **Windows (10/11 x64)** y **Linux (x86_64 · Beta)** escrita en **Go + Wails v2 + TypeScript**, compilada en un binario nativo ligero (`~15 MB`, sin Python, Node ni Electron pesado).

> [!WARNING]
> **Estado del proyecto (Fase de pruebas / Beta activa):**
> CraftDeck todavía se encuentra en **fase de pruebas** y recibe mejoras constantes, por lo que puede presentar errores puntuales o casos borde. Si encuentras algún fallo, repórtalo en nuestro **[Discord oficial](https://dsc.gg/craftdeckv4)** o abre un **[Issue en GitHub](https://github.com/Th3Monarch/CraftDeck-V4/issues)** para corregirlo rápidamente.

Olvídate de crear archivos `start.bat`, pelear con versiones incompatibles de Java o abrir puertos manualmente en el router. Todo se controla desde una interfaz moderna inspirada en **Modrinth App**, **Pterodactyl** y **Crafty Controller**.

---

## 🚀 Características principales

| Área | Qué incluye |
| :--- | :--- |
| **11 Motores vía MCJars v2** | **PaperMC**, **Purpur**, **Folia**, **Spigot**, **Fabric**, **Quilt**, **NeoForge**, **Forge**, **Arclight** (Fabric / NeoForge / Forge + Plugins), **Mohist** y **Vanilla**, con soporte completo desde **1.8 hasta 26.x (CalVer)**, verificación criptográfica (*fail-closed*) y fallback automático a APIs oficiales. |
| **Java Portable (Adoptium v3)** | Detección local automática (Windows y Linux) e instalación 1-clic de **JRE 8, 17, 21 y 25** portables (`.zip` / `.tar.gz`) con verificación SHA-256, protección anti Zip-Slip y asignación automática al servidor sin modificar tu `PATH`. |
| **Tienda Dual Modrinth + CurseForge, Modpacks y DataPacks** | Búsqueda e instalación de **mods**, **plugins**, **modpacks** (`.mrpack`, `.zip` y locales con selector multi-versión) y **DataPacks por mundo** (compatible incluso con Vanilla), verificación **SHA-512 / SHA-1**, resolución automática de dependencias, soporte dual `Mods | Plugins` en servidores híbridos e instalador 1-clic de **GeyserMC + Floodgate** para **Bedrock Crossplay**. |
| **Asistente IA Integrado (0 MB RAM)** | Impulsado por **Cloudflare Workers AI** con **7 modelos gratuitos en la nube** (*Llama 4 Scout 17B*, *Llama 3.3 70B*, *Mistral Small 3.1 24B*, *Qwen 3.8 27B*, *Gemma 4 26B*, *Granite 4.0 Micro* y *Llama 3.1 8B*), **propuestas de acción seguras con confirmación en 1 clic** (crear servidor, encendido/apagado, propiedades, jugadores, túneles, backups y comandos), soporte opcional para **Ollama / LM Studio** locales y **Guía Instantánea 100% offline**. |
| **Consola, Telemetría y Diagnósticos** | Gráficas SVG en tiempo real de **RAM y CPU**, consola limpia (sin códigos ANSI) con macros editables y lista de jugadores conectados, más **diagnóstico inteligente de crashes** (Java incompatible con asignación 1-clic, Geyser/Floodgate, conflictos de mods/plugins y builds experimentales). |
| **Red sin abrir puertos y VPN** | Túnel **Pinggy.io en Go puro** (sin ejecutables externos ni falsos positivos de antivirus), integración con **playit.gg**, panel integrado de **Tailscale** y **Radmin VPN** (Windows), detección IP LAN/pública, **UPnP** y apertura de **Firewall en 1 clic** (Windows Netsh / Linux `ufw` y `firewalld` vía `pkexec`). |
| **Mundos, Backups Transaccionales y Archivos** | Respaldos ZIP seguros con restauración protegida contra *Zip-Slip* y *path traversal*, explorador y editor seguro de archivos, editor visual de **MOTD**, icono `server-icon.png` (64×64), reinicio rápido de Nether/End, clonado de instancias y editor de `server.properties`, whitelist, ops y banlists. |
| **Discord, Automatización y Bandeja del Sistema** | **Login con Discord (OAuth2 PKCE)**, **Discord Rich Presence** nativo (Windows + Linux, sin exponer IPs ni túneles), **Webhooks de Discord** con plantillas personalizables, tareas programadas (auto-backup / reinicio), **instancia única (`SingleInstanceLock`)** y **bandeja del sistema** nativa (Windows Win32 + Linux D-Bus `StatusNotifierItem`). |
| **Estudio de Personalización Pro e i18n (5 idiomas)** | **7 temas visuales** (*Esmeralda*, *Amatista*, *Redstone*, *Diamante*, *Netherite*, *OLED*, *Claro*), **10 fondos HD integrados** (o propios), color de acento libre o adaptativo al fondo, iconos personalizables, **auto-actualizador 1-clic verificado con SHA-256** e interfaz 100% traducida en **5 idiomas** (`ES`, `EN`, `PT`, `FR`, `DE`). |

---

## 💻 Plataformas, Consumo Estándar y Requisitos de PC

### Sistemas operativos
- **Windows 10 / 11 (x64):** **Disponible ahora** — Instalador **NSIS** por usuario (`CraftDeck-Setup-vX.Y.Z.exe`, sin UAC, multilenguaje en 5 idiomas y auto-actualizable) y edición **Portable** (`CraftDeck-Portable-vX.Y.Z.exe`) sobre WebView2 nativo.
- **Linux (x86_64 · Beta):** **Disponible ahora** — Paquete universal **`.AppImage`** (auto-actualizable en 1 clic) y paquete **`.deb`** (Ubuntu / Debian / Linux Mint) sobre GTK3 + WebKit2GTK 4.1.

### Consumo estándar de la app vs. el servidor Minecraft
| Componente | Peso / Consumo típico | Notas técnicas |
| :--- | :--- | :--- |
| **CraftDeck (App)** | **~15 MB** en disco · **~80–180 MB RAM** en reposo · **< 2% CPU** | Binario nativo en **Go + Wails v2** (WebView2 en Windows / WebKit2GTK en Linux). El Asistente IA en la nube consume **0 MB de RAM local**. |
| **Servidor Minecraft (Java)** | **2 GB – 10 GB+ RAM** *(configurable, mínimo `2048 MB` por defecto)* | La carga real de CPU/RAM depende de tus mundos, chunks, jugadores, plugins y mods, usando Java JRE + preset **Aikar's Flags**. |

### Requisitos recomendados de PC
> Ten en cuenta si **hosteas y juegas en la misma PC** al elegir tu configuración:

| Escenario | RAM total del PC | RAM asignada al servidor | CPU y almacenamiento recomendados |
| :--- | :--- | :--- | :--- |
| **Básico** *(Vanilla / Paper · 2–5 amigos)* | **8 GB RAM** | `2 – 3 GB` | CPU de 4 núcleos · SSD recomendado |
| **Recomendado** *(Host + Jugar en la misma PC / Plugins / Crossplay Bedrock)* | **16 GB RAM** | `4 – 6 GB` | CPU de 6+ núcleos · SSD |
| **Pesado** *(Modpacks / Híbridos Arclight o Mohist · 10+ jugadores)* | **32 GB RAM** | `6 – 10 GB` *(Aikar's Flags)* | Buena CPU **mononúcleo (single-core)** · SSD + cable **Ethernet** |

---

## 📥 Descarga rápida (Windows 10/11 y Linux x86_64)

### Windows
1. Descarga **`CraftDeck-Setup-vX.Y.Z.exe`** (instalador recomendado por usuario en `%LOCALAPPDATA%\Programs\CraftDeck`, sin UAC, auto-actualizable y preserva tus servidores/datos al desinstalar) o **`CraftDeck-Portable-vX.Y.Z.exe`** desde la **[Página Oficial de Descargas](https://craftdeck-minecraft.vercel.app/)** o **[GitHub Releases](https://github.com/Th3Monarch/CraftDeck-V4/releases/latest)**.
2. *(Opcional)* Verifica su integridad en PowerShell comparándolo con `SHA256SUMS.txt`:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.1.1.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **Universal (`.AppImage`, auto-actualizable en 1 clic):**
   ```bash
   chmod +x CraftDeck-v*-linux-x86_64.AppImage
   ./CraftDeck-v*-linux-x86_64.AppImage
   ```
2. **Ubuntu / Debian / Linux Mint (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v*-linux-amd64.deb
   ```
3. *(Opcional)* Verifica su integridad con `SHA256SUMS.txt`:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```
4. **Notas Linux:** configuración en `~/.config/craftdeck`, servidores en `~/MinecraftServers`. Requiere `libgtk-3-0` y `libwebkit2gtk-4.1-0` (Ubuntu 22.04+/24.04, Debian 12+, Mint 22+, Fedora 39+, Arch). Para controlar Tailscale sin `sudo`, ejecuta una vez `sudo tailscale set --operator=$USER`. En GNOME sin extensión AppIndicator, al cerrar con servidores activos se pedirá confirmación en lugar de ocultar la ventana.

---

## 🛠️ Compilar desde el código fuente

### Requisitos
- **Go 1.26+** (`CGO_ENABLED=0` soportado nativamente en Windows)
- **Node.js 22+** y **npm**
- **Wails CLI v2**:
  ```powershell
  go install github.com/wailsapp/wails/v2/cmd/wails@latest
  ```
- *(Opcional en Windows)* **NSIS** para generar el instalador `CraftDeck-Setup-vX.Y.Z.exe`
- *(En Linux)* `libgtk-3-dev libwebkit2gtk-4.1-dev pkg-config`

### Windows (PowerShell)

```powershell
# 1. Clonar el repositorio
git clone https://github.com/Th3Monarch/CraftDeck-V4.git
cd CraftDeck-V4

# 2. Instalar y validar el frontend
cd frontend
npm ci
npm run check:i18n
npm run typecheck
npm run build
cd ..

# 3. Ejecutar pruebas unitarias de Go
go test ./...

# 4. Modo desarrollo (hot reload)
wails dev

# 5. Compilar binario portable
wails build -clean

# 6. (Opcional) Generar instalador NSIS + Portable + SHA256SUMS.txt
.\scripts\build-installer.ps1 -Version "4.1.1" -Clean
```

### Linux (Bash)

```bash
# Ejecutar pruebas unitarias de Go
go test -tags webkit2_41 ./...

# Modo desarrollo (hot reload)
wails dev -tags webkit2_41

# Generar paquetes .AppImage y .deb
bash scripts/build-linux.sh
```

---

## 📦 Publicar una nueva Release (CI/CD automático)

El repositorio incluye un workflow de GitHub Actions ([`.github/workflows/release.yml`](.github/workflows/release.yml)) que se dispara al crear y subir un tag `v*`: ejecuta las pruebas, compila en paralelo **Windows** (`CraftDeck-Setup-vX.Y.Z.exe` y `CraftDeck-Portable-vX.Y.Z.exe`, preparado para firma Authenticode opcional con SignPath.io en [`docs/SIGNPATH_SETUP.md`](docs/SIGNPATH_SETUP.md)) y **Linux** (`CraftDeck-vX.Y.Z-linux-x86_64.AppImage` y `CraftDeck-vX.Y.Z-linux-amd64.deb`), genera un `SHA256SUMS.txt` unificado y publica la Release usando `RELEASE_NOTES.md`:

```powershell
git tag -a v4.1.1 -m "CraftDeck v4.1.1"
git push origin v4.1.1
```

En pocos minutos los artefactos aparecerán publicados en **GitHub Releases** y se sincronizarán automáticamente con la web de descargas.

---

## 🗂️ Estructura del proyecto

```text
CraftDeck-V4/
├── main.go                           # Punto de entrada Wails v2 + SingleInstanceLock + Tray
├── app.go                            # API Go expuesta al frontend
├── wails.json                        # Metadatos y versión de CraftDeck
├── build/
│   ├── appicon.png                   # Icono oficial CraftDeck (512×512)
│   └── windows/installer/
│       └── craftdeck.nsi             # Script del instalador NSIS multilenguaje
├── internal/
│   ├── assistant/                    # Asistente IA (Cloudflare Workers AI, Ollama/LM Studio, acciones 1-clic y guía offline)
│   ├── backup/                       # Backups ZIP transaccionales seguros y restauración
│   ├── curseforge/                   # Integración oficial CurseForge (proxy + BYOK, verificación SHA-1)
│   ├── diagnostics/                  # Analizador inteligente de logs, crashes y reconciliación de Java
│   ├── discord/                      # Login OAuth2 PKCE y Discord Rich Presence nativo (Windows/Linux)
│   ├── downloader/                   # MCJars API v2 (11 motores) + fallback a APIs oficiales
│   ├── files/                        # Explorador y editor seguro de archivos del servidor
│   ├── java/                         # Detección local e instalador portable Adoptium v3 (.zip / .tar.gz)
│   ├── media/                        # Procesamiento seguro de iconos, banners y fondos
│   ├── model/                        # Tipos compartidos (ServerInstance, AppSettings, telemetría)
│   ├── modpacks/                     # Instalador multi-versión de modpacks (Modrinth .mrpack, CurseForge .zip, local)
│   ├── modrinth/                     # Modrinth API v2 (mods, plugins, datapacks) + GeyserMC/Floodgate
│   ├── network/                      # LAN, UPnP, Pinggy.io en Go puro, playit.gg, Tailscale, Radmin VPN y Firewall
│   ├── paths/                        # Rutas nativas multiplataforma (%APPDATA% en Windows / ~/.config en Linux)
│   ├── runner/                       # Ciclo de vida del proceso Java, limpieza ANSI y consola en vivo
│   ├── safenet/                      # Validación HTTPS estricta, anti-SSRF y fallback IPv6 → IPv4
│   ├── scheduler/                    # Tareas programadas y Webhooks de Discord
│   ├── serverfiles/                  # Parser seguro de server.properties, ops, whitelist y bans
│   ├── store/                        # Persistencia atómica JSON y migraciones con respaldo
│   ├── tray/                         # Bandeja del sistema nativa (Windows Win32 sin CGO + Linux D-Bus SNI)
│   ├── updater/                      # Auto-actualizador 1-clic con verificación SHA-256 fail-closed
│   ├── version/                      # Comparador semántico + CalVer (1.x y 26.x)
│   └── worlds/                       # Gestor de mundos, DataPacks, server-icon.png 64×64 y clonado
├── frontend/                         # Vite 6 + TypeScript + i18next (5 idiomas)
│   ├── src/components/               # Sidebar, Home, Wizard, Consola, Addons, Modpacks, DataPacks, IA, Red, Config
│   ├── src/i18n/locales/             # es.json, en.json, pt.json, fr.json, de.json
│   ├── src/styles/app.css            # 7 temas visuales (Esmeralda, Amatista, Redstone, Diamante, Netherite, OLED, Claro)
│   └── public/wallpapers/            # 10 fondos HD integrados
├── scripts/
│   ├── build-installer.ps1           # Build Windows: Setup NSIS + Portable + SHA256SUMS
│   └── build-linux.sh                # Build Linux: .AppImage + .deb
├── docs/
│   └── SIGNPATH_SETUP.md             # Configuración de firma Authenticode OSS con SignPath.io
└── .github/workflows/
    └── release.yml                   # CI/CD Windows + Linux, SHA256SUMS.txt y GitHub Releases
```

---

## 📄 Licencia y Marca

- **Código fuente (`GNU GPLv3`):** El código fuente de CraftDeck está licenciado bajo **[GNU General Public License v3.0 o posterior (`GPL-3.0-or-later`)](LICENSE)**. Cualquier *fork*, redistribución o integración dentro de otra aplicación o launcher **debe** conservar los avisos de copyright originales (`Copyright (C) 2026 Manuel Guia — Th3Monarch`) y liberar el código fuente completo de la obra derivada también bajo **GNU GPLv3**.
- **Marca y recursos visuales (*Todos los derechos reservados*):** El nombre **"CraftDeck"**, sus logotipos (`build/appicon.png`, `build/windows/icon.ico`), iconos personalizados (`frontend/public/icons/`), wallpapers (`frontend/public/wallpapers/`) y material promocional están **excluidos de GPLv3** y protegidos con todos los derechos reservados (consulta [`TRADEMARK.md`](TRADEMARK.md) y [`NOTICE`](NOTICE)).
- **Permisos o licencias personalizadas:** Si deseas integrar CraftDeck en un proyecto no compatible con GPLv3 o solicitar uso de marca/assets, escribe a **[craftdeckv4@gmail.com](mailto:craftdeckv4@gmail.com)**.
