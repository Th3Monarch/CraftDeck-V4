<div align="center">

<img src="build/appicon.png" alt="CraftDeck Icon" width="112" height="112" />

# CraftDeck v4.0 — Local Minecraft Installer

**Crea, configura y administra servidores locales de Minecraft en un solo ejecutable nativo `.exe` para Windows.**

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Wails v2](https://img.shields.io/badge/Wails-v2.17-DF0000?style=flat-square)](https://wails.io/)
[![TypeScript](https://img.shields.io/badge/TypeScript-Vite%206-3178C6?style=flat-square&logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Windows x64](https://img.shields.io/badge/Windows-10%2F11%20x64-0078D6?style=flat-square&logo=windows&logoColor=white)](https://github.com/Th3Monarch/CraftDeck-V4/releases)
[![Release](https://img.shields.io/github/v/release/Th3Monarch/CraftDeck-V4?style=flat-square&color=22c55e)](https://github.com/Th3Monarch/CraftDeck-V4/releases)
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg?style=flat-square)](LICENSE)

[⬇ Descargar desde la Web Oficial](https://craftdeck-minecraft.vercel.app/) · [💬 Discord Oficial](https://discord.gg/Mw46Dmacma) · [📦 GitHub Releases](https://github.com/Th3Monarch/CraftDeck-V4/releases) · [🐛 Reportar un bug](https://github.com/Th3Monarch/CraftDeck-V4/issues)

</div>

---

## ✨ ¿Qué es CraftDeck?

**CraftDeck** es una aplicación de escritorio 100% nativa para Windows escrita en **Go + Wails v2 + TypeScript** que compila en un único binario portable (`~15 MB`, sin Python, Node ni Electron pesado).

> [!WARNING]
> **Estado del proyecto (Fase de pruebas / Beta activa):**
> CraftDeck todavía se encuentra en **fase de pruebas** y recibe mejoras constantes, por lo que puede presentar errores puntuales o casos borde. Si encuentras algún fallo, repórtalo en nuestro **[Discord oficial](https://discord.gg/Mw46Dmacma)** o abre un **[Issue en GitHub](https://github.com/Th3Monarch/CraftDeck-V4/issues)** para corregirlo rápidamente.

Olvídate de crear archivos `start.bat`, pelear con versiones incompatibles de Java o abrir puertos manualmente en el router. Todo se controla desde una interfaz moderna inspirada en **Modrinth App**, **Pterodactyl** y **Crafty Controller**.

---

## 🚀 Características principales

| Área | Qué incluye |
| :--- | :--- |
| **6 Motores oficiales** | **PaperMC** (API Fill v3 + SHA-256), **Purpur**, **Fabric** (JAR launcher directo), **NeoForge**, **Forge** (`--installServer`) y **Vanilla** (Mojang), con soporte completo desde **1.8 hasta 26.x (CalVer)**. |
| **Java Portable (Adoptium v3)** | Detecta tus instalaciones locales de Java y descarga/instala **JRE 8, 17, 21 y 25** portables en 1 clic con protección anti Zip-Slip, sin modificar tu `PATH`. |
| **Modrinth v2 + Bedrock Crossplay** | Tienda integrada de mods y plugins con verificación **SHA-512**, resolución automática de dependencias, activación/desactivación (`.jar` ↔ `.jar.disabled`) e instalador oficial en 1 clic de **GeyserMC + Floodgate** (API v2 con SHA-256) para jugar desde PC, consola y móvil. |
| **Consola y Telemetría en vivo** | Gráficas SVG en tiempo real de **RAM y CPU**, consola con colores y comandos rápidos, lista de jugadores conectados y **diagnóstico inteligente de crashes** con sugerencias de solución. |
| **Red sin abrir puertos** | Detección de IP LAN/pública, mapeo automático **UPnP** e integración con túneles **playit.gg** para compartir tu mundo al instante. |
| **Mundos, Backups y Archivos** | Respaldos ZIP seguros con restauración, icono `server-icon.png` (redimensionado automático a 64×64), reinicio rápido de Nether/End, clonado de instancias y editor integrado de `server.properties`, whitelist, ops y banlists. |
| **Automatización y Personalización** | Tareas programadas (auto-backup / reinicio), **Webhooks de Discord**, **Bandeja de sistema (System Tray)** nativa de Windows, actualizador en 1 clic, **4 temas visuales** (*Esmeralda*, *Amatista*, *Redstone*, *Claro*) e internacionalización completa **i18n (`ES` / `EN`)**. |

---

## 💻 Plataformas, Consumo Estándar y Requisitos de PC

### Sistemas operativos
- **Windows 10 / 11 (x64):** **Disponible ahora** en un único ejecutable `.exe` portable (WebView2 nativo).
- **Linux:** **En desarrollo activo** *(base Go multiplataforma en progreso; aún no hay binario oficial publicado)*.

### Consumo estándar de la app vs. el servidor Minecraft
| Componente | Peso / Consumo típico | Notas técnicas |
| :--- | :--- | :--- |
| **CraftDeck (App)** | **~15 MB** en disco · **~80–180 MB RAM** en reposo · **< 2% CPU** | Binario nativo en **Go + Wails v2 + WebView2** (sin Electron pesado). |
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
1. Descarga **`CraftDeck-Setup-vX.Y.Z.exe`** (instalador recomendado por usuario sin UAC y auto-actualizable) o **`CraftDeck-Portable-vX.Y.Z.exe`** desde la **[Página Oficial de Descargas](https://craftdeck-minecraft.vercel.app/)** o **[GitHub Releases](https://github.com/Th3Monarch/CraftDeck-V4/releases/latest)**.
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
3. *(Opcional)* Verifica su integridad:
   ```bash
   sha256sum CraftDeck-v*-linux-*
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

### Comandos de desarrollo y compilación

```powershell
# 1. Clonar el repositorio
git clone https://github.com/Th3Monarch/CraftDeck-V4.git
cd CraftDeck-V4

# 2. Instalar dependencias del frontend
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

# 5. Compilar ejecutable final (.exe portable en build/bin/CraftDeck V4.0.3.exe)
wails build -clean
```

---

## 📦 Publicar una nueva Release (CI/CD automático)

El repositorio incluye un workflow de GitHub Actions ([`.github/workflows/release.yml`](.github/workflows/release.yml)) que corre pruebas, compila `CraftDeck V4.0.3.exe`, genera `SHA256SUMS.txt` y publica la Release automáticamente cuando creas un tag `v*`:

```powershell
git tag v4.0.0
git push origin v4.0.0
```

En pocos minutos el ejecutable aparecerá publicado en **GitHub Releases** y se sincronizará automáticamente con la web de descargas.

---

## 🗂️ Estructura del proyecto

```text
CraftDeck-V4/
├── main.go                     # Punto de entrada Wails v2 + System Tray
├── app.go                      # API Go expuesta al frontend
├── wails.json                  # Metadatos del binario Windows (.exe)
├── build/appicon.png           # Icono oficial CraftDeck (512×512)
├── internal/
│   ├── backup/                 # Backups ZIP seguros y restauración
│   ├── diagnostics/            # Analizador inteligente de logs y crashes
│   ├── downloader/             # PaperMC Fill v3, Purpur, Fabric, Forge, NeoForge, Vanilla
│   ├── files/                  # Explorador y editor seguro de archivos del servidor
│   ├── java/                   # Detección local e instalador portable Adoptium v3
│   ├── model/                  # Tipos compartidos (ServerInstance, Settings, Telemetry)
│   ├── modrinth/               # Modrinth API v2 + GeyserMC/Floodgate API v2
│   ├── network/                # LAN, UPnP e integración playit.gg
│   ├── runner/                 # Ciclo de vida del proceso Java y consola en vivo
│   ├── scheduler/              # Tareas programadas y Webhooks de Discord
│   ├── serverfiles/            # Parser de server.properties, ops, whitelist y bans
│   ├── store/                  # Persistencia atómica JSON de instancias y ajustes
│   ├── tray/                   # Bandeja del sistema Windows en Go puro (sin CGO)
│   ├── updater/                # Actualizador de servidores y verificación de versión
│   ├── version/                # Comparador semántico + CalVer (1.x y 26.x)
│   └── worlds/                 # Gestor de mundos, server-icon.png 64×64 y clonado
├── frontend/                   # Vite 6 + TypeScript + i18next (ES/EN)
│   ├── src/components/         # Sidebar, Home, Wizard, Consola, Addons, Red, Config
│   ├── src/i18n/locales/       # es.json y en.json verificados con scripts/check-i18n.mjs
│   └── src/styles/app.css      # 4 temas visuales (Esmeralda, Amatista, Redstone, Claro)
└── .github/workflows/
    └── release.yml             # CI/CD: tests, build .exe, SHA256SUMS y GitHub Release
```

---

## 📄 Licencia y Marca

- **Código fuente (`GNU GPLv3`):** El código fuente de CraftDeck está licenciado bajo **[GNU General Public License v3.0 o posterior (`GPL-3.0-or-later`)](LICENSE)**. Cualquier *fork*, redistribución o integración dentro de otra aplicación o launcher **debe** conservar los avisos de copyright originales (`Copyright (C) 2026 Manuel Guia — Th3Monarch`) y liberar el código fuente completo de la obra derivada también bajo **GNU GPLv3**.
- **Marca y recursos visuales (*Todos los derechos reservados*):** El nombre **"CraftDeck"**, sus logotipos (`build/appicon.png`, `build/windows/icon.ico`), iconos personalizados (`frontend/public/icons/`), wallpapers (`frontend/public/wallpapers/`) y material promocional están **excluidos de GPLv3** y protegidos con todos los derechos reservados (consulta [`TRADEMARK.md`](TRADEMARK.md) y [`NOTICE`](NOTICE)).
- **Permisos o licencias personalizadas:** Si deseas integrar CraftDeck en un proyecto no compatible con GPLv3 o solicitar uso de marca/assets, escribe a **[craftdeckv4@gmail.com](mailto:craftdeckv4@gmail.com)**.
