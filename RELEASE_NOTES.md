# 🚀 CraftDeck v4.1.1 — Hotfix Patch Log

Actualización de correcciones enfocada en **precisión de selección/verificación de versiones (Fabric `1.21.1` vs `26.x`)**, **advertencia al cambiar de versión mayor en el actualizador 1-clic** y **eliminación del bucle del aviso de Java incompatible (Java 25+)**.

---

## 🛠️ Selección de Versiones y Verificación de Fabric (`1.21.1` vs `26.x`)

- **Validación estricta en el backend** (`internal/downloader/mcjars.go`, `fabric.go`):
  - Ahora se verifica que `chosen.VersionID` coincida con la versión de Minecraft solicitada antes de descargar.
  - Se inspecciona `game-version` dentro de `install.properties` en el JAR lanzador de Fabric descargado; si detecta una discrepancia, elimina el archivo y hace *fallback* automático al endpoint oficial de `meta.fabricmc.net`.
- **Asistente de creación más claro y sin condiciones de carrera** (`wizard.ts`):
  - Nuevo badge persistente **`Seleccionada: <versión>`** en el Paso 2 y alerta amarilla si la versión seleccionada queda oculta por el filtro de búsqueda.
  - Autoselección segura al escribir una versión exacta (preservando el foco y el cursor) o al pulsar `Enter`.
  - Protección con contadores de secuencia en `loadVersions()` y `selectVersion()` para que respuestas tardías no sobrescriban tu selección.
  - Actualización automática del nombre/carpeta sugeridos al cambiar de versión (si aún no personalizaste el nombre).
  - Nuevo resumen de confirmación en el Paso 3 con **motor, versión de Minecraft y build** exactos antes de instalar.
- **Advertencia en cambios de versión mayor** (`configTab.ts`):
  - El actualizador 1-clic ahora muestra una confirmación en estilo de peligro cuando una actualización cambia la versión de Minecraft (p. ej. de `1.21.1` a `26.x`), advirtiendo que los mods o plugins existentes pueden dejar de funcionar hasta actualizarse.

---

## ☕ Corrección del Aviso Persistente de Java Incompatible (Java 25+)

- **Asignación automática y sin descargas repetidas** (`main.ts`, `consoleTab.ts`):
  - El botón del diagnóstico comprueba primero si ya existe una instalación compatible de Java (`>= requerido`) antes de volver a descargarla.
  - Tras detectar o instalar Java portable, **asigna y guarda automáticamente `javaPath`** en el servidor vía `UpdateServerConfig` y refresca el diagnóstico al instante para ocultar el aviso.
  - El botón de acción en la tarjeta de diagnóstico ahora se deshabilita mientras se ejecuta para evitar clics duplicados.
- **Diagnósticos reconciliados y sin falsos positivos antiguos** (`internal/diagnostics/analyzer.go`, `app.go`):
  - `readLatestCrashReport()` ignora reportes antiguos cuando `logs/latest.log` es más de 15 s más reciente.
  - `Analyze()` omite crash reports previos cuando la consola actual ya tuvo un arranque limpio (`Done (...)! For help`).
  - Nueva reconciliación `ReconcileJavaMismatch()` (usada también por el asistente IA): si el servidor ya usa Java compatible, el aviso desaparece; si Java ya está instalado pero no asignado a ese servidor, cambia el botón a **«Usar Java X en este servidor»**.
- **Configuración → Motor, RAM y Java** (`configTab.ts`):
  - Al instalar Java portable desde Configuración ahora se reconstruye el selector, se selecciona el nuevo runtime, se guarda en el perfil del servidor y se revalida con la ruta instalada.
- **Detección más tolerante en Windows** (`internal/java/detector.go`):
  - Timeout de `ProbeBinary` ampliado de `4s` a `8s` para evitar que Windows Defender descarte un `java.exe` portable recién extraído.

---

## 🌍 Internacionalización (`ES`, `EN`, `PT`, `FR`, `DE`)

- **994 claves y placeholders sincronizados** en los 5 idiomas (`es`, `en`, `pt`, `fr`, `de`) incluyendo los nuevos avisos del wizard, del actualizador y de asignación de Java.

---

## ⚠️ Fase Beta y Compatibilidad

- CraftDeck sigue en **fase de pruebas (beta)** y puede presentar fallos puntuales.
- Disponible para **Windows 10/11 (x64)** y **Linux (x86_64 · Beta)**.

---

## ⬇️ Descarga y Verificación

### Windows
1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.1.1.exe`** (o **`CraftDeck-Portable-v4.1.1.exe`** si prefieres no instalar) desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.1.1.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **AppImage (universal):**
   ```bash
   chmod +x CraftDeck-v4.1.1-linux-x86_64.AppImage
   ./CraftDeck-v4.1.1-linux-x86_64.AppImage
   ```
2. **Debian / Ubuntu (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v4.1.1-linux-amd64.deb
   ```
3. Verifica la integridad con **`SHA256SUMS.txt`**:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```
