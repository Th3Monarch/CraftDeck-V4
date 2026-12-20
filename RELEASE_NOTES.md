# 🚀 CraftDeck v4.1.0 — Patch Log

Actualización mayor de CraftDeck con **Asistente IA integrado (Cloudflare Workers AI · 0 MB RAM) y propuestas de acción 1-clic**, **internacionalización completa en 5 idiomas (`ES`, `EN`, `PT`, `FR`, `DE`)**, **Login con Discord (OAuth2 PKCE) + Rich Presence**, **fix de selección multi-versión de modpacks** y **botones oficiales de redes sociales**.

---

## 🤖 Asistente IA Integrado (Cloudflare Workers AI · 0 MB RAM) y Acciones 1-Clic

- **7 modelos gratuitos y rápidos en la nube** (sin descargar gigas, sin consumir RAM de tu PC y sin pedir API key):
  - `Meta: Llama 4 Scout 17B` *(predeterminado)*
  - `Meta: Llama 3.3 70B FP8 Fast`
  - `Mistral: Small 3.1 24B`
  - `Qwen: Qwen 3.8 27B`
  - `Google: Gemma 4 26B A4B`
  - `IBM: Granite 4.0 Micro`
  - `Meta: Llama 3.1 8B FP8 Fast`
- **Escritura suave estilo Gemini**: animación fluida a 60 fps (`requestAnimationFrame`), indicador shimmer de carga y soporte completo para `Reducir animaciones`.
- **Propuestas de acción seguras con confirmación 1-clic**: pídele cosas como *"Crea un servidor 1.20.1 Paper"*, *"dale op a Steve"*, *"haz un backup"* o *"abre el túnel Pinggy"* y CraftDeck muestra una tarjeta de confirmación antes de ejecutar (`create_server`, `server_power`, `update_properties`, `update_server_config`, `manage_player`, `tunnel_control`, `create_backup`, `send_command`).
- **Respaldo automático 100% offline**: Guía Instantánea integrada cuando no hay conexión o se alcanza el límite diario gratuito (reinicio a las `00:00 UTC`), más soporte opcional para servidores locales **Ollama / LM Studio** en `127.0.0.1`.
- **Barra de progreso sin parpadeos**: al crear un servidor desde el chat, la barra de descarga se actualiza suavemente en el sitio sin repetir animaciones de entrada.
- **Limpieza de caché antiguo**: botón en **Ajustes → Asistente IA** para liberar espacio de pruebas locales previas en `tools/ai`.

---

## 🌍 Soporte Completo en 5 Idiomas (`ES`, `EN`, `PT`, `FR`, `DE`)

- **Interfaz traducida al 100% (989 claves sincronizadas)** en:
  - **Español (`es`)**
  - **English (`en`)**
  - **Português (`pt`)**
  - **Français (`fr`)**
  - **Deutsch (`de`)**
- **Sincronización en vivo con IA, Java y descargas**: al cambiar de idioma en **Ajustes → General**, el Asistente IA, sus botones rápidos, los mensajes de compatibilidad de Java, el progreso de descarga de `.jar`/modpacks, las propuestas de acción y los avisos de bandeja/cierre se actualizan automáticamente al idioma elegido.
- **Instalador Windows NSIS multilenguaje**: ahora soporta **Spanish**, **English**, **Portuguese (BR & PT)**, **French** y **German**, y CraftDeck inicia automáticamente en el idioma elegido durante el Setup (o `$LANG` en Linux) en el primer arranque.

---

## 🎮 Integración con Discord (OAuth2 PKCE + Rich Presence + Perfil)

- **Panel de Login con Discord (OAuth2 PKCE)**: inicio de sesión seguro en el navegador sin `client_secret` y sin guardar tokens en disco; muestra tu **avatar y nombre real de Discord** en el **Sidebar** y en la pantalla de **Inicio**.
- **Discord Rich Presence nativo (Windows + Linux)**: conecta por IPC local (Windows Named Pipe y Linux Unix Socket / Flatpak / Snap) para mostrar en tu perfil de Discord el servidor que estás administrando, motor, versión y jugadores en línea, con vista previa en vivo y controles de privacidad (nunca expone IPs ni túneles).

---

## 📦 Modpacks Multi-Versión y Redes Sociales

- **Fix de versiones en Modpacks (Modrinth y CurseForge)**: los modpacks con varias versiones de Minecraft (p. ej. `26.4` y `1.20.1`) ahora incluyen un **selector explícito de versión** con cascada correcta (`loader + mc` → `mc` → `loader` → todas) y re-verificación automática de Java al cambiar de versión.
- **Botones de comunidad y redes sociales**: barra compacta en el pie del **Sidebar** y sección en **Ajustes → General** con acceso directo a **Discord**, **TikTok**, **Instagram** y **YouTube**.

---

## ⚠️ Fase Beta y Compatibilidad

- CraftDeck sigue en **fase de pruebas (beta)** y puede presentar fallos puntuales.
- Disponible para **Windows 10/11 (x64)** y **Linux (x86_64 · Beta)**.

---

## ⬇️ Descarga y Verificación

### Windows
1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.1.0.exe`** (o **`CraftDeck-Portable-v4.1.0.exe`** si prefieres no instalar) desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.1.0.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **AppImage (universal):**
   ```bash
   chmod +x CraftDeck-v4.1.0-linux-x86_64.AppImage
   ./CraftDeck-v4.1.0-linux-x86_64.AppImage
   ```
2. **Debian / Ubuntu (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v4.1.0-linux-amd64.deb
   ```
3. Verifica la integridad con **`SHA256SUMS.txt`**:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```

### Enlaces Oficiales
- Web oficial: **https://craftdeck-minecraft.vercel.app/**
- Discord: **https://dsc.gg/craftdeckv4**
- TikTok: **https://www.tiktok.com/@craftdeck.v4**
- Instagram: **https://www.instagram.com/craftdeckv4/**
- YouTube: **https://www.youtube.com/@craftdeckv4**
