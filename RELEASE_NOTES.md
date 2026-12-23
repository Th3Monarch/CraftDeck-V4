# 🛡️ CraftDeck v4.2.1 — Seguridad, Integridad de Datos y Estabilidad

Actualización de mantenimiento y fortalecimiento tras una auditoría completa de **CraftDeck-V4**. Refuerza la protección de archivos, credenciales, red y lanzamientos JVM, hace transaccionales las importaciones y eliminaciones, mejora la atomicidad de backups y alinea el pipeline de CI/CD.

---

## 🔒 Seguridad

- **Sistema de archivos seguro (`internal/safefs` + `os.Root`)**:
  - Bloqueo de *Zip-Slip*, traversal (`..`), rutas absolutas, bytes nulos, flujos NTFS (`:`) y **enlaces simbólicos** en directorios ancestros, destino o *dangling* en extracción de modpacks, `mcjars` y paquetes `.craftdeck`.
  - Escrituras atómicas anti-TOCTOU con archivos temporales únicos, `Sync()` y reemplazo atómico (`MoveFileExW` en Windows / `Rename` + `dir.Sync` en Unix).
- **Aceptación explícita del EULA de Minecraft**:
  - CraftDeck **nunca** vuelve a aceptar `eula.txt` automáticamente al iniciar, importar o actualizar servidores.
  - Nuevo diálogo de confirmación explícito antes de guardar `eula=true`, y casilla desmarcada por defecto en el Asistente de creación.
- **Validación de manifiestos `.craftdeck` y arranque JVM**:
  - Lista blanca de `LaunchMode`, verificación de rutas (`JarFile` / `ArgsFile`) y bloqueo de argumentos peligrosos (`-XX:OnError`, `-XX:OnOutOfMemoryError`, `-javaagent`, `-agentlib`, `-agentpath`, `-cp`, `-jar`, `@argfiles` y metacaracteres de shell).
  - Aviso y confirmación obligatoria antes de importar paquetes con parámetros de lanzamiento personalizados o desde Google Drive.
- **Protección de red y webhooks**:
  - `safenet` ahora bloquea **CGNAT (`100.64.0.0/10`)**, `0.0.0.0/8`, `240.0.0.0/4`, NAT64 (`64:ff9b::/96`), rangos de documentación/benchmarking y zonas IPv6.
  - Los webhooks de Discord usan el transporte seguro anti-SSRF con `CheckRedirect` y rechazan credenciales embebidas.
- **Protección real de CraftDeck Connect en backend**:
  - Los 12 métodos Wails de Connect y la inyección de flags en inicio/reinicio quedan bloqueados en backend cuando `CRAFTDECK_ENABLE_CONNECT` no está activo.
- **Credenciales más honestas y seguras**:
  - En Linux/Unix nunca se muestra `"Linux Keyring"` si `secret-tool` falta o falla: se usa un respaldo local cifrado **AES-256-GCM** con aviso visible en *Ajustes → Cuentas* y migración transparente de sesiones previas.
  - En Windows se aplica DACL NTFS exclusiva del usuario y reemplazo atómico en sesiones DPAPI.

---

## 🧱 Integridad de Datos y Estabilidad

- **Importación `.craftdeck` transaccional**: validación previa completa (incluyendo duplicados por mayúsculas/minúsculas y espacio libre), extracción en *staging* aislado y *rollback* limpio ante errores o cancelación.
- **Eliminación recuperable de servidores**: lock de operación, bloqueo de rutas inseguras (raíz, home, config, symlinks o carpetas compartidas), movimiento reversible previo y restauración automática si falla el borrado. Botón de eliminar deshabilitado con el servidor encendido.
- **Backups, paquetes y stores atómicos**: sin borrado previo al renombre, verificación ZIP antes de sustituir y conservación del respaldo `rollbackDir` si una restauración falla.
- **Fix de diálogo en Connect**: corregido el botón *Cancelar* en la confirmación de compartir servidor.

---

## ⚙️ Arquitectura, CI e Internacionalización

- División modular de `app.go` en 7 archivos cohesivos (`app.go`, `app_servers.go`, `app_packages.go`, `app_network.go`, `app_backups.go`, `app_assistant.go`, `app_accounts.go`) conservando los 165 bindings Wails intactos.
- CI endurecido (`.github/workflows/release.yml`): permisos mínimos (`contents: read` global), `persist-credentials: false`, `concurrency:`, Wails CLI fijado a `@v2.17.2`, `go vet ./...` y `-race` en Linux.
- **`1,408` claves y placeholders sincronizados** en `es`, `en`, `pt`, `fr` y `de`.
- Nuevas suites de pruebas de seguridad e integración en `safefs`, `modpacks`, `runner`, `model`, `craftdeckpkg`, `backup`, `safenet` y `app_test.go`.

---

## ⬇️ Descarga y Verificación

### Windows
1. **Recomendado:** descarga e instala **`CraftDeck-Setup-v4.2.1.exe`** (o **`CraftDeck-Portable-v4.2.1.exe`** si prefieres no instalar) desde los *Assets* de esta Release.
2. Verifica su integridad opcionalmente con **`SHA256SUMS.txt`**:
   ```powershell
   Get-FileHash ".\CraftDeck-Setup-v4.2.1.exe" -Algorithm SHA256
   ```

### Linux (x86_64 · Beta)
1. **AppImage (universal):**
   ```bash
   chmod +x CraftDeck-v4.2.1-linux-x86_64.AppImage
   ./CraftDeck-v4.2.1-linux-x86_64.AppImage
   ```
2. **Debian / Ubuntu (`.deb`):**
   ```bash
   sudo apt install ./CraftDeck-v4.2.1-linux-amd64.deb
   ```
3. Verifica la integridad con **`SHA256SUMS.txt`**:
   ```bash
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```
