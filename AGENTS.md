---
description: Invariantes técnicos, APIs de Minecraft (MCJars v2), loaders híbridos, túneles CLI, seguridad y estándar visual de CraftDeck (Go + Wails v2).
---

# Reglas del Proyecto — CraftDeck (Go + Wails v2)

## Arquitectura y Seguridad
- **Backend**: Go (`main.go`, `app.go`, `internal/*`) empaquetado con **Wails v2** (`wails build`).
- **Frontend**: Vite + TypeScript + CSS puro en `frontend/src/` con `i18next` (`es.json` y `en.json`). Toda nueva cadena visible debe añadirse en **ambos** locales y verificarse con `node scripts/check-i18n.mjs`.
- **XSS y Rutas**: Usar siempre `el()` / `textContent` en `frontend/src/utils/dom.ts`; nunca interpolar datos del usuario o logs en `innerHTML`. Validar siempre rutas de archivos, media y extracción ZIP contra *Path Traversal* y *Zip-Slip*.
- **Persistencia**: Guardar datos de usuario en `%APPDATA%\MinecraftServerManager\` (`instances.json`, `settings.json`, `media/`, `tools/`) con escrituras atómicas y migración con backup `.vN.bak`.

## APIs de Minecraft y Loaders Híbridos
- **MCJars API v2 (`https://mcjars.app/api/v2/`)**: Fuente principal unificada para los 11 motores (`VANILLA`, `PAPER`, `PURPUR`, `FOLIA`, `SPIGOT`, `FABRIC`, `QUILT`, `FORGE`, `NEOFORGE`, `ARCLIGHT`, `MOHIST`), con fallback automático a APIs oficiales (Paper Fill v3, Purpur, Mojang, Fabric Meta, Forge/NeoForge Maven) para los 6 motores base.
- **Versiones CalVer (`26.x`)**: Soportar `1.x.y` y `26.x.y` (Java 25+). Nunca asumir prefijo `"1."`.
- **Loaders Híbridos (`Arclight`, `Mohist`)**:
  - Soportan **ambos**: `mods/` (`project_type:mod`) y `plugins/` (`project_type:plugin`). Nunca mostrar solo uno de los dos.
  - Detectar siempre el **sub-loader exacto** desde `inst.Build`/`inst.JarFile` (`arclight-*-forge` → `forge`, `*-neoforge` → `neoforge`, `*-fabric` → `fabric`; `mohist` ≤ `1.20.x` → `forge`). **Nunca** mezclar `["forge","neoforge","fabric"]` en un mismo facet OR de Modrinth.

## Descarga y Supervisión de Herramientas CLI (Túneles)
- **Filtrado exacto de binarios en GitHub Releases**: Al buscar binarios CLI Windows (`playit-agent`, `bore`, etc.), exigir coincidencia exacta con el nombre CLI (`playit-windows-x86_64-signed.exe`) y excluir explícitamente variantes `gui`, `tray`, `daemon`/`playitd` y `.msi`.
- **Parseo de salida de subprocesos**: Limpiar siempre secuencias ANSI (`\x1b\[[0-9;]*[a-zA-Z]`) antes de aplicar regex de URLs o dominios (`*.joinmc.link`, `*.ply.gg`, `bore.pub`, `*.pinggy.link`).
- **Sondeo de flags**: Comprobar `--help` antes de pasar flags opcionales entre versiones CLI y ocultar consolas con `CREATE_NO_WINDOW` (`0x08000000`).

## Invariantes de Build y UI en Windows
- Mantener `root: fs.realpathSync(process.cwd())` y `base: './'` en `frontend/vite.config.ts`; referenciar assets estáticos de `frontend/public/` con rutas relativas `./...`.
- Evitar controles nativos de SO que rompan el tema (usar `colorPicker.ts` y diálogos propios). Mantener el logo de marca y gráficas atados a variables CSS (`var(--accent)`), y proteger guardados asíncronos en UI con contador secuencial (`saveSeq`) para evitar condiciones de carrera.
- Verificar antes de cerrar cada cambio con: `go test ./...`, `node scripts/check-i18n.mjs`, `npx tsc --noEmit`, `npm run build` y `wails build`.
