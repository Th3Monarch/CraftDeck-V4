# Manual de Usuario — CraftDeck Connect

CraftDeck Connect permite compartir tu servidor de Minecraft alojado localmente sin que tus amigos tengan que instalar CraftDeck, Tailscale, Radmin VPN, Playit.gg ni Pinggy (siempre que su plataforma permita agregar servidores externos).

## Flujo rápido (Java, Bedrock o Crossplay)

1. Crea o abre un servidor en CraftDeck V4.
2. Ve a la pestaña **Red → CraftDeck Connect**.
3. Elige tu modalidad en **Compatibilidad y ediciones**:
   - **Java Edition** (`25565/TCP`).
   - **Bedrock Edition** (`19132/TCP` señalización NetherNet + `19132/UDP` juego).
   - **Crossplay (Java + Bedrock)** (recomendado en **Paper** con Geyser + Floodgate).
4. Si usas Paper/Purpur/Spigot y quieres Crossplay o compatibilidad entre versiones, pulsa **Instalar Geyser + Floodgate** y opcionalmente **ViaVersion / ViaBackwards / ViaRewind**.
   - CraftDeck inspecciona dinámicamente el JAR de Geyser instalado para detectar qué versión de **Minecraft Java Edition** emula (distinta de la versión del **JDK** 21/25 que ejecuta Paper) y recomienda o instala `ViaVersion` solo cuando el servidor es anterior.
5. Pulsa **Compartir servidor**.
6. Revisa el aviso de privacidad y autoriza la publicación temporal de los puertos necesarios en tu router.
7. Espera el diagnóstico automático y pulsa **Copiar IP**, **Copiar instrucciones Java** o **Copiar instrucciones Bedrock**.

## Métodos de conexión

- **Automático (Recomendado):** intenta **CraftDeck Direct** (UPnP IGD → PCP/NAT-PMP → IPv6 global) y, si tu red lo bloquea y tienes un nodo propio configurado, usa **CraftDeck Relay**.
- **CraftDeck Direct:** conexión directa sin servidores intermedios. Requiere IPv4 pública y puertos accesibles (o IPv6 global verificada en ambos extremos).
- **CraftDeck Relay:** requiere **tu propio nodo público Linux** con `craftdeck-relay-linux-amd64` (Go nativo sobre **TLS 1.3**, sin necesidad de binarios externos `frpc`/`frps`). Deja el campo opcional de ruta `frpc` vacío para usar el cliente nativo. En modo `both`, añade `19133` al flag `-allow` (por defecto `25565,19132`).
- **Red local LAN:** funciona únicamente dentro de tu misma red doméstica (sin cambios en el router).
- **Configuración avanzada:** puerta de enlace IPv4 manual, transporte Geyser (`nethernet`, `both`, `raknet`), opción `-Djava.net.preferIPv4Stack=true`, generación de perfiles TLS privados (en Windows se protegen con DACL exclusiva del usuario y DPAPI para `host-pc/`), y analizador de piloto CSV (Wilson 95 %).

> **Importante al cambiar de ruta:** si alternas entre **Direct** y **Relay**, la dirección IP pública cambia. Tus invitados deberán reconectar usando la nueva IP copiada.

## Declaración manual vs. verificación automática

- Un mapeo UPnP exitoso, un ping local o una sonda STUN (que usa un socket UDP efímero saliente) **no** confirman conectividad desde Internet.
- Los botones **Confirmar ingreso Java (manual)**, **Confirmar ingreso Bedrock (manual)** y **Confirmar Crossplay simultáneo (manual)** registran una **declaración manual del operador** vinculada a la sesión, ruta e IP activas.
- Dos ingresos separados (Java primero y Bedrock después) **no** acreditan Crossplay simultáneo.
- La declaración se invalida automáticamente al detener la sesión, salir el servidor o cambiar de ruta o IP.

## Limitaciones y reversión segura

- **IP pública visible:** en modo directo los jugadores ven tu IP pública. Usa lista blanca (`whitelist`) y **nunca** expongas RCON.
- **CGNAT / Doble NAT:** si tu ISP comparte la IP (`100.64.0.0/10`) o tienes doble router, el modo directo IPv4 requiere IP pública del ISP, IPv6 en ambos extremos o un nodo **CraftDeck Relay** propio.
- **Router bloqueado por la operadora + datos móviles solo-IPv4:** si tu proveedor de Internet prohíbe el acceso al panel del router y mantiene UPnP/PCP/NAT-PMP apagados, **CraftDeck Direct** por IPv4 no funcionará. Direct por IPv6 tampoco funcionará si el invitado está en una red móvil/hotspot que no asigna IPv6 global (comprobado en campo). En ese escenario, la única ruta sin VPNs en los invitados es **CraftDeck Relay nativo** sobre un nodo Linux público propio con IPv4 y puertos TCP+UDP.
- **Consolas:** algunas consolas con restricciones de plataforma no permiten agregar servidores externos por IP.
- **Seguridad de credenciales:** no copies archivos `session.token.dpapi` de Windows a un servidor Linux; usa únicamente la carpeta `public-node/` con usuario dedicado y permisos `0700`/`0600`.
- **Reversión:** puedes desactivar CraftDeck Connect y volver a **Heredado** (si `showLegacyTunnels` está activo) sin afectar mundos, respaldos ni `instances.json`.
