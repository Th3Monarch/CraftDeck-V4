# 🚀 CraftDeck v4.0.4 — Patch Log

Actualización centrada en el **Instalador NSIS oficial + Edición Portable + Auto-Actualizador 1-clic**, soporte completo de **Modpacks y DataPacks (Modrinth, CurseForge y Local)**, y la **Tienda Dual CurseForge + Modrinth** con mejoras clave de búsqueda, compatibilidad y estabilidad.

---

## 📦 Instalador NSIS, Edición Portable y Auto-Actualizador

- **Instalador oficial `CraftDeck-Setup-v4.0.4.exe`**:
  - Instalación por usuario en `%LOCALAPPDATA%\Programs\CraftDeck` **sin requerir UAC (permisos de administrador)**.
  - Asistente bilingüe (**Español / Inglés**) con verificación automática de Microsoft Edge WebView2 y espera limpia si hay una instancia abierta.
  - Desinstalador seguro en *Agregar o quitar programas* que **preserva tus servidores, mundos y `%APPDATA%\MinecraftServerManager`**.
- **Edición `CraftDeck-Portable-v4.0.4.exe` y verificación criptográfica**:
  - Se mantiene el ejecutable portable independiente acompañado de `SHA256SUMS.txt` para comprobar la integridad de todos los artefactos.
- **Auto-Actualizador 1-clic dentro de CraftDeck**:
  - Botón de actualización directa desde **Inicio** y **Ajustes** con descarga verificada mediante **SHA-256 *fail-closed*** contra `SHA256SUMS.txt`.
  - Protección activa para impedir el reinicio mientras haya servidores en ejecución y relanzamiento automático tras actualizar (`/S /RELAUNCH`).
- **Pipeline CI/CD por tags `v*`**:
  - Flujo automatizado en `.github/workflows/release.yml` para compilar Setup, Portable y `SHA256SUMS.txt`, preparado para firma Authenticode OSS con SignPath.io (`docs/SIGNPATH_SETUP.md`).

---

## 🧩 Modpacks y DataPacks (Modrinth, CurseForge y Local)

- **Creación de servidores *Desde Modpack* y aplicación sobre servidores existentes**:
  - Soporte para paquetes de **Modrinth** (`.mrpack`), **CurseForge** (`.zip`) y archivos locales.
  - Filtros integrados por **versión de Minecraft** y **loader**, con paginación **`Cargar más`** y copia de seguridad preventiva antes de aplicar cambios sobre un servidor existente.
- **Búsqueda y compatibilidad mejoradas**:
  - Buscador en vivo con *debounce*, expansión inteligente *camelCase* (ej. `BetterMC` → `Better MC`), verificación multiversión real (`InspectRemoteModpackFor`) y prioridad a *Server Packs* en CurseForge con respaldo `manifest.json` y aviso de mods con descarga manual.
- **Gestor integrado de DataPacks por mundo**:
  - Búsqueda e instalación desde **Modrinth** y **CurseForge**, importación local `.zip`, activar/desactivar/eliminar sin perder archivos y envío de `/reload` en vivo (compatible incluso con servidores **Vanilla**).

---

## 🛒 Tienda Dual CurseForge + Modrinth y Estabilidad

- **Integración oficial de CurseForge**:
  - Tienda unificada para mods, plugins, modpacks y datapacks mediante proxy oficial + soporte opcional de API key propia (BYOK) en **Ajustes**, con verificación **SHA-1** y resolución automática de dependencias.
- **Correcciones y estabilidad de red**:
  - Corrección de la consulta de versiones en Modrinth (`/v2/project/{id}/version`), fallback rápido **IPv6 → IPv4** en `internal/safenet` y filtrado estricto para evitar instalar mods de Forge/Fabric en servidores Paper/Spigot/Purpur desde CurseForge.

---

## ⚠️ Fase Beta y Compatibilidad

- CraftDeck sigue en **fase de pruebas (beta)** y puede presentar fallos puntuales.
- Disponible actualmente para **Windows** (versión para Linux en desarrollo).

---

## ⬇️ Descarga y Verificación

1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.0.4.exe`** desde los *Assets* de esta Release (o **`CraftDeck-Portable-v4.0.4.exe`** si prefieres no instalar).
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.0.4.exe" -Algorithm SHA256
   ```
3. Web oficial: **https://craftdeck-minecraft.vercel.app/**
4. Discord oficial: **https://discord.gg/Mw46Dmacma**
