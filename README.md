<div align="center">

<img src="build/appicon.png" alt="CraftDeck Icon" width="112" height="112" />

# CraftDeck v4.0 — Local Minecraft Installer

**Crea, configura y administra servidores locales de Minecraft en un solo ejecutable nativo `.exe` para Windows.**

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Wails v2](https://img.shields.io/badge/Wails-v2.17-DF0000?style=flat-square)](https://wails.io/)
[![TypeScript](https://img.shields.io/badge/TypeScript-Vite%206-3178C6?style=flat-square&logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Windows x64](https://img.shields.io/badge/Windows-10%2F11%20x64-0078D6?style=flat-square&logo=windows&logoColor=white)](https://github.com/Th3Monarch/Local-Minecraft-Installer/releases)
[![Release](https://img.shields.io/github/v/release/Th3Monarch/Local-Minecraft-Installer?style=flat-square&color=22c55e)](https://github.com/Th3Monarch/Local-Minecraft-Installer/releases)

[⬇ Descargar desde la Web Oficial](https://th3monarch.github.io/CraftDeckWebPage/) · [📦 GitHub Releases](https://github.com/Th3Monarch/Local-Minecraft-Installer/releases) · [🐛 Reportar un bug](https://github.com/Th3Monarch/Local-Minecraft-Installer/issues)

</div>

---

## ✨ ¿Qué es CraftDeck?

**CraftDeck** es una aplicación de escritorio 100% nativa para Windows escrita en **Go + Wails v2 + TypeScript** que compila en un único binario portable (`~12.8 MB`, sin Python ni dependencias externas).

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

## 📥 Descarga rápida (Windows 10/11)

1. Descarga `MinecraftServerManager.exe` desde la **[Página Oficial de Descargas](https://th3monarch.github.io/CraftDeckWebPage/)** o desde **[GitHub Releases](https://github.com/Th3Monarch/Local-Minecraft-Installer/releases/latest)**.
2. Ejecútalo directamente (es **100% portable**, no requiere instalador ni Python).
3. *(Opcional)* Verifica su integridad en PowerShell comparándolo con `SHA256SUMS.txt`:
   ```powershell
   Get-FileHash .\MinecraftServerManager.exe -Algorithm SHA256
   ```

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
git clone https://github.com/Th3Monarch/Local-Minecraft-Installer.git
cd Local-Minecraft-Installer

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

# 5. Compilar ejecutable final (.exe portable en build/bin/MinecraftServerManager.exe)
wails build -clean
```

---

## 📦 Publicar una nueva Release (CI/CD automático)

El repositorio incluye un workflow de GitHub Actions ([`.github/workflows/release.yml`](.github/workflows/release.yml)) que corre pruebas, compila `MinecraftServerManager.exe`, genera `SHA256SUMS.txt` y publica la Release automáticamente cuando creas un tag `v*`:

```powershell
git tag v4.0.0
git push origin v4.0.0
```

En pocos minutos el ejecutable aparecerá publicado en **GitHub Releases** y se sincronizará automáticamente con la web de descargas.

---

## 🗂️ Estructura del proyecto

```text
Local-Minecraft-Installer/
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

## 📄 Licencia

Proyecto open source mantenido por **[Th3Monarch](https://github.com/Th3Monarch)**.
