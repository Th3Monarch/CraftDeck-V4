# Changelog

Todos los cambios notables de **CraftDeck** se documentan en este archivo.

## [4.0.2] - 2026-12-14

### Agregado
- **MCJars API v2** con 11 motores soportados (`PaperMC`, `Purpur`, `Folia`, `Spigot`, `Fabric`, `Quilt`, `NeoForge`, `Forge`, `Arclight`, `Mohist`, `Vanilla`, MC `1.8` → `26.4`).
- **Arclight (Fabric)** como tarjeta dedicada y selector de sub-loader (`Fabric + Plugins`, `NeoForge + Plugins`, `Forge + Plugins`).
- **Tienda Modrinth Dual (`Mods | Plugins`)** con conteo en vivo y validación estricta de sub-loader para híbridos.
- **Túnel Pinggy.io en Go puro** (`golang.org/x/crypto/ssh`, 0 ejecutables externos, 0 alertas de Defender) + chip copiable de IP pública en la cabecera.
- **Panel integrado de Tailscale y Radmin VPN**: MagicDNS, lista de amigos online (Direct/Relay), botones Conectar/Desconectar/Abrir, instalación 1-clic vía `winget`, Firewall Windows 1-clic (TCP Java + UDP Bedrock) y botón "Copiar invitación" (WhatsApp/Discord).
- **Estudio de Personalización Pro**: 7 temas, 10 fondos HD integrados, 26 iconos de servidor/loader, acento libre o adaptativo al tema/fondo, logo dinámico, editor visual de MOTD, macros de consola editables y plantillas personalizadas de Discord Webhook.
- **Guardado seguro de `server.properties`**: flujo `SavePropertiesAndRestart` ("Detener, guardar y reiniciar") y campo `server-ip`.

### Modificado
- Reorganización de **Red y Auto** y **Configuración** en 3 sub-pestañas cada una con carga progresiva no bloqueante.
- Eliminación de `bore.exe` (`bore.pub`) en favor de Pinggy.io en Go puro.
- Detección automática del puerto real desde `server.properties` y puerto UDP desde `Geyser-Spigot/config.yml`.

### Corregido
- Eliminación universal de códigos ANSI (`▯[m▯[0m`) en consola y coloreado correcto de `WARN`/`ERROR` en Arclight/Paper/Purpur/Folia.
- Reparación de `playit.gg` v2.1.0 (CLI sin `--secret_path`, `playit.exe reset`, diagnóstico TLS, exclusión de `api.playit.gg`).
- Corrección de detección de Radmin VPN (`RvRvpnGui.exe` + Registro), manejo de `winget` `0x8a15002b`, filtrado de IPs APIPA `169.254.x.x` y estado `Stopped`/`NeedsLogin` de Tailscale.
- Corrección de visibilidad de plugins en servidores híbridos, limpieza de servidores fantasma, reseteo de color de acento al cambiar fondo y badges/bordes en la UI.

---

## [4.0.1] - 2026-12-13

### Agregado y Mejorado
- Reintentos automáticos con backoff para conexiones de internet inestables.
- Backups transaccionales verificables y restauración segura.
- Sistema de migraciones de configuración y endurecimiento contra doble envío.
- Optimización de memoria y consumo de batería.

---

## [4.0.0] - 2026-12-12

### Agregado
- Reescritura completa a aplicación nativa de escritorio en **Go + Wails v2 + TypeScript** en un solo ejecutable `.exe`.
- Soporte i18n completo (Español / Inglés), instalador portable de Java (Adoptium), integración con Modrinth y GeyserMC Bedrock Crossplay.
