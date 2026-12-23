# 🚀 CraftDeck v4.2.0 — Perfiles, Cuenta CraftDeck, Google Drive `.craftdeck`, SFX de Estudio y Más

Actualización mayor repleta de novedades: **Perfiles estilo Netflix**, **Cuenta CraftDeck (100% opcional · local-first)** en `craftdeck.space`, **exportación/importación `.craftdeck` local y en Google Drive (multi-GB)**, **actualizador integrado con verificación SHA-256**, **20 nuevos modelos visuales Nano Banana**, **conversor de iconos con auto-enderezado EXIF y rotación/volteo**, **plantillas editables de MOTD**, **10 sonidos reales de consola (ElevenLabs SFX)**, **Asistente IA potenciado** y **soporte mejorado para modpacks de +700 mods**.

---

## 👥 Perfiles de Espacio de Trabajo (Estilo Netflix)

- Hasta **8 perfiles locales** bajo una misma instalación/cuenta, cada uno con su propio **tema, idioma, colores, macros, plantillas de MOTD, preferencias de sonido y servidores aislados**.
- Nueva pantalla de selección y edición de perfiles con **avatar personalizable**, **pantalla de carga difuminada** y transición suave al entrar.
- Encuadre corregido en todos los avatares y logos (pantalla de carga circular, tarjetas de perfil, vista previa del editor y miniaturas del selector).

---

## 👤 Cuenta CraftDeck (Opcional · Local-First) y Cloud Sync

- **Portal oficial** en `https://craftdeck.space` (`/login` y `/account`):
  - Inicio de sesión con **Correo electrónico (OTP / contraseña / 2FA)**, **Google** o **Discord**.
  - Entrega segura hacia la app de escritorio por `POST` local (`127.0.0.1`) con protección CSRF.
- **Almacenamiento cifrado nativo (sin CGO)** con **Windows DPAPI** y **Linux Keyring** (fallback protegido `0600`).
- **Vinculación de Minecraft (Mojang)** con UUID y avatar/cabeza pixelada sin recortes.
- **Sincronización ligera en la nube** por lista blanca de preferencias (tema, idioma, colores, macros, plantillas de MOTD y alertas); **nunca** se suben claves API, mundos ni archivos privados.

---

## 📦 Exportación e Importación `.craftdeck` (Local + Google Drive Multi-GB)

- Empaqueta servidores completos en un archivo portátil **`.craftdeck`** listo para abrir con **doble clic** en Windows.
- **Respaldo directo en Google Drive** (alcance mínimo `drive.file`, sin cargar servidores de terceros):
  - Subidas y descargas reanudables en bloques de **16 MiB** con reintentos automáticos y backoff exponencial.
  - Verificación previa de **cuota disponible en Google Drive** y **espacio libre en disco local**.
  - Empaquetado rápido sin recomprimir `.jar`, `.mca`, `.zip` ni multimedia (soporte hasta **64 GB** / `250,000` entradas / `8 GB` por archivo).
- **Tarjeta de Google Drive renovada** en *Ajustes → Cuentas* con el mismo diseño limpio que CraftDeck y Discord.

---

## 🔄 Actualizador Integrado (In-App Updater) y Canal Beta

- Nuevo modal de actualizaciones dentro de la app con **notas en Markdown** renderizadas de forma segura.
- **Descarga directa con barra de progreso**, soporte para **Setup NSIS** y **Portable** con reemplazo atómico (rollback ante error) y **reinicio automático limpio**.
- Soporte para canales **`stable`** y **`beta`** (para cuentas CraftDeck), con verificación estricta **SHA-256** (`SHA256SUMS.txt`).

---

## 🎨 Estudio Visual: 20 Nuevos Modelos, Conversor de Iconos y Plantillas MOTD

- **20 nuevos modelos visuales generados con Nano Banana** (10 fondos `1600×900` WebP + 10 logos/avatares `160×160` WebP):
  - *Abismo Sculk, Islas del Cielo, Cueva Frondosa, Monumento Abisal, Caldera Volcánica, Aurora Boreal, Oasis Dorado, Ciudadela Vapor, Fortaleza Real y Horizonte Synth*.
  - La galería pasa a **20 fondos integrados** y **36 iconos de servidor** (también disponibles como avatares de perfil).
- **Conversor unificado de iconos** (`256×256` HD para CraftDeck y `64×64` `server-icon.png` para Minecraft) en Asistente, Configuración y Mundos:
  - **Auto-enderezado EXIF automático** para fotos JPEG tomadas desde el celular.
  - Controles en vivo de **rotación (`↺ -90°`, `↻ +90°`)**, **volteo (`⇆ H`, `⇅ V`)** y **Restablecer**, además de encuadre `cover`/`contain` y modo pixel-art.
- **Plantillas editables de MOTD** (`Configuración → Mundo y reglas`):
  - Crea, edita, aplica, reordena, elimina y restablece hasta **30 plantillas reutilizables** con vista previa real de colores Minecraft y variable dinámica **`{name}`**.
  - Botón rápido **`+ Guardar actual`** para convertir tu MOTD actual en plantilla en un clic.
- **UI pulida**: pestañas de servidor en barra segmentada con más respiro, **Configuración** reorganizada en 4 sub-pestañas (*Mundo*, *Motor*, *Apariencia*, *Gestión*) y progreso visual en botones con carga.

---

## 🔊 10 Sonidos Reales de Consola (ElevenLabs SFX)

- 10 efectos de estudio reales empaquetados (`~101 KB` MP3 mono `44.1 kHz`, normalizados a `-16 LUFS`):
  - **Ciclo de vida** *(todos los servidores)*: `ready` (al detectar `Done! For help`), `stop`, `crash`.
  - **Jugadores y chat**: `join` y `leave` *(todos los servidores)*, `chat` *(servidor seleccionado)*.
  - **Eventos de consola** *(servidor seleccionado)*: `error`, `warn` *(desactivado por defecto)*, `lag` (`Can't keep up!`) y `command`.
- **Protección anti-spam** por categoría + **período de gracia de 12 s** al arrancar (silencia `ERROR`/`WARN` iniciales en modpacks grandes).
- **Slider de volumen (`5–100 %`)**, botón rápido de **silencio/activar** en la barra de Consola y botón **▶** de prueba individual en *Ajustes → Notificaciones*.

---

## 🤖 Asistente IA Potenciado y Modpacks de +700 Mods

- **Cuotas dinámicas vía JWT** por cuenta/rol (`Invitado`, `Estándar`, `Plus / Beta`, `Staff / Fundador`).
- **Contexto en vivo enriquecido** (núcleos CPU, uso CPU/RAM, jugadores, uptime, preset JVM, conteo de mods/plugins, estado de Google Drive y carpetas reales del sistema).
- Nuevas acciones: **optimización de servidor** y **exportación `.craftdeck`** a Escritorio, Descargas, Documentos, ruta personalizada o Google Drive.
- **Modpacks grandes (+700 mods)** y resiliencia ante `HTTP 429` de CurseForge con backoff y concurrencia adaptativa.

---

## 🌐 CraftDeck Connect (Próximamente)

- Ocultado detrás de *feature flag* para mantener la experiencia principal estable mientras avanzan las pruebas externas por Internet; nueva tarjeta informativa **3×2** con vista previa de características (*En desarrollo...*).

---

## 🌍 Internacionalización (`ES`, `EN`, `PT`, `FR`, `DE`)

- **1,399 claves y placeholders sincronizados** en los 5 idiomas (`es`, `en`, `pt`, `fr`, `de`).

---

## ⚠️ Fase Beta y Compatibilidad

- CraftDeck sigue en **fase beta** y puede presentar fallos puntuales.
- Disponible para **Windows 10/11 (x64)** y **Linux (x86_64 · Beta)**.

---

## ⬇️ Descarga y Verificación

### Windows
1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.2.0.exe`** (o **`CraftDeck-Portable-v4.2.0.exe`** si prefieres no instalar) desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.2.0.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **AppImage (universal):**
   ```bash
   chmod +x CraftDeck-v4.2.0-linux-x86_64.AppImage
   ./CraftDeck-v4.2.0-linux-x86_64.AppImage
   ```
2. **Debian / Ubuntu (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v4.2.0-linux-amd64.deb
   ```
3. Verifica la integridad con **`SHA256SUMS.txt`**:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```
