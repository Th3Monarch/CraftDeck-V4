// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package assistant

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// KBEntry represents a bilingual structured guide about CraftDeck.
type KBEntry struct {
	ID        string
	Keywords  []string
	TitleEs   string
	TitleEn   string
	SummaryEs string
	SummaryEn string
	BodyEs    string
	BodyEn    string
	ActionsEs []model.AssistantAction
	ActionsEn []model.AssistantAction
}

// KBMatch pairs a KB entry with its deterministic relevance score.
type KBMatch struct {
	Entry KBEntry
	Score int
}

var craftDeckKB = []KBEntry{
	{
		ID: "create_server",
		Keywords: []string{
			"crear", "nuevo", "primer", "empezar", "inicio", "asistente", "servidor", "instancia",
			"create", "new", "first", "start", "wizard", "server", "instance", "setup", "guide", "perdido", "lost", "help", "ayuda",
		},
		TitleEs:   "Crear tu primer servidor",
		TitleEn:   "Create your first server",
		SummaryEs: "Usa el botón Nuevo en la barra lateral para elegir nombre, motor, versión de Minecraft y RAM.",
		SummaryEn: "Use the New button in the sidebar to pick name, server engine, Minecraft version, and RAM.",
		BodyEs: "Para crear un servidor paso a paso en CraftDeck:\n" +
			"1. Pulsa **Nuevo** en la barra lateral izquierda.\n" +
			"2. Elige un **nombre** y la **carpeta** donde se guardará el mundo.\n" +
			"3. Selecciona el **motor**: **Paper** si quieres rendimiento/plugins, **Fabric** o **NeoForge** si quieres mods, o **Vanilla** para jugar tal cual.\n" +
			"4. Elige la **versión de Minecraft**, asigna **RAM** (2–4 GB para Vanilla/Paper, 4–8 GB para mods) y marca aceptar el **EULA**.\n" +
			"5. Al terminar, entra al servidor y pulsa **Iniciar**.",
		BodyEn: "To create a server step by step in CraftDeck:\n" +
			"1. Click **New** in the left sidebar.\n" +
			"2. Choose a **name** and **folder** for the world data.\n" +
			"3. Pick an **engine**: **Paper** for performance/plugins, **Fabric** or **NeoForge** for mods, or **Vanilla** for pure Minecraft.\n" +
			"4. Select the **Minecraft version**, assign **RAM** (2–4 GB Vanilla/Paper, 4–8 GB modded), and accept the **EULA**.\n" +
			"5. When finished, open the server and click **Start**.",
		ActionsEs: []model.AssistantAction{
			{Type: "open_wizard", Label: "Crear nuevo servidor"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "open_wizard", Label: "Create new server"},
		},
	},
	{
		ID: "choose_engine",
		Keywords: []string{
			"motor", "loader", "paper", "purpur", "folia", "spigot", "vanilla", "fabric", "quilt", "forge", "neoforge", "arclight", "mohist", "hibrido", "diferencia", "cual", "elegir",
			"engine", "hybrid", "difference", "which", "choose", "best", "mejor", "recomendado", "recommended",
		},
		TitleEs:   "Qué motor elegir (Paper, Fabric, Forge, Híbridos)",
		TitleEn:   "Which server engine to choose",
		SummaryEs: "Vanilla=simple, Paper/Purpur=plugins y FPS, Fabric/NeoForge/Forge=mods, Arclight/Mohist=mods+plugins.",
		SummaryEn: "Vanilla=simple, Paper/Purpur=plugins & performance, Fabric/NeoForge/Forge=mods, Arclight/Mohist=mods+plugins.",
		BodyEs: "Resumen rápido de los 11 motores que soporta CraftDeck:\n" +
			"- **Vanilla**: oficial de Mojang, sin mods ni plugins.\n" +
			"- **Paper / Purpur / Spigot**: ideales para **plugins** y mejor rendimiento con amigos.\n" +
			"- **Folia**: para servidores grandes con muchos jugadores en zonas distintas.\n" +
			"- **Fabric / Quilt**: ligeros y rápidos para **mods** modernos.\n" +
			"- **NeoForge / Forge**: clásicos para **mods** grandes y modpacks (Forge en ≤1.20.x, NeoForge en 1.21+).\n" +
			"- **Arclight / Mohist (híbridos)**: permiten usar **mods y plugins a la vez**. CraftDeck detecta automáticamente el sub-loader exacto.",
		BodyEn: "Quick summary of the 11 engines supported by CraftDeck:\n" +
			"- **Vanilla**: official Mojang server, no mods or plugins.\n" +
			"- **Paper / Purpur / Spigot**: best for **plugins** and smooth performance.\n" +
			"- **Folia**: designed for large multi-region servers.\n" +
			"- **Fabric / Quilt**: lightweight and fast for modern **mods**.\n" +
			"- **NeoForge / Forge**: best for large **mods** and modpacks (Forge for ≤1.20.x, NeoForge for 1.21+).\n" +
			"- **Arclight / Mohist (hybrid)**: support both **mods and plugins**. CraftDeck detects the exact sub-loader automatically.",
		ActionsEs: []model.AssistantAction{
			{Type: "open_wizard", Label: "Abrir asistente de creación"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "open_wizard", Label: "Open creation wizard"},
		},
	},
	{
		ID: "invite_friends",
		Keywords: []string{
			"amigo", "amigos", "invitar", "compartir", "ip", "publica", "puerto", "puertos", "router", "tunel", "pinggy", "playit", "tailscale", "cgnat", "entrar", "conectar", "unirse", "online", "red", "bedrock",
			"friend", "friends", "invite", "share", "public", "port", "forward", "tunnel", "join", "connect", "network", "external", "internet",
		},
		TitleEs:   "Invitar amigos sin abrir puertos",
		TitleEn:   "Invite friends without port forwarding",
		SummaryEs: "Abre la pestaña Red y usa Pinggy.io (1 clic), playit.gg (dirección fija Java/Bedrock) o Tailscale (VPN privada).",
		SummaryEn: "Open the Network tab and use Pinggy.io (1-click), playit.gg (persistent Java/Bedrock address), or Tailscale (private VPN).",
		BodyEs: "No necesitas tocar tu router. Ve a la pestaña **Red** del servidor y elige:\n" +
			"- **Pinggy.io**: la forma más rápida (1 clic, dirección temporal gratuita para jugar ya).\n" +
			"- **playit.gg**: ideal si quieres una **dirección fija** (funciona con CGNAT, TCP para Java y UDP para Bedrock).\n" +
			"- **Tailscale**: red privada directa entre amigos (requiere que todos instalen Tailscale).\n" +
			"- **LAN / UPnP**: si están en el mismo Wi-Fi o tu router soporta UPnP.\n" +
			"Asegúrate de tener el servidor **iniciado** antes de compartir la dirección.",
		BodyEn: "You don't need to touch your router. Open the server's **Network** tab and choose:\n" +
			"- **Pinggy.io**: fastest option (1-click free temporary tunnel).\n" +
			"- **playit.gg**: best for a **persistent address** (works behind CGNAT, TCP for Java & UDP for Bedrock).\n" +
			"- **Tailscale**: private mesh VPN between friends (everyone installs Tailscale).\n" +
			"- **LAN / UPnP**: for the same Wi-Fi network or UPnP-enabled routers.\n" +
			"Make sure your server is **running** before sharing the address.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Red y túneles", Target: "network"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Network & tunnels", Target: "network"},
		},
	},
	{
		ID: "java_versions",
		Keywords: []string{
			"java", "jdk", "jre", "temurin", "unsupportedclassversionerror", "class", "version", "compatible", "instalar", "portable", "8", "17", "21", "25", "26",
			"install", "mismatch", "runtime",
		},
		TitleEs:   "Versiones de Java compatibles (portable)",
		TitleEn:   "Compatible Java versions (portable)",
		SummaryEs: "MC ≤1.16.5→Java 8, 1.18–1.20.4→Java 17, 1.20.5–1.21.x→Java 21, 26.x→Java 25. Se instala desde Ajustes > Java.",
		SummaryEn: "MC ≤1.16.5→Java 8, 1.18–1.20.4→Java 17, 1.20.5–1.21.x→Java 21, 26.x→Java 25. Install from Settings > Java.",
		BodyEs: "Cada versión de Minecraft necesita un Java distinto:\n" +
			"- **Minecraft ≤ 1.16.5** → Java **8**\n" +
			"- **Minecraft 1.18 – 1.20.4** → Java **17**\n" +
			"- **Minecraft 1.20.5 – 1.21.x** → Java **21**\n" +
			"- **Minecraft 26.x (CalVer)** → Java **25**\n" +
			"CraftDeck puede descargar **Eclipse Temurin en modo portable** sin permisos de administrador desde **Ajustes → Java**.",
		BodyEn: "Each Minecraft era requires a specific Java major:\n" +
			"- **Minecraft ≤ 1.16.5** → Java **8**\n" +
			"- **Minecraft 1.18 – 1.20.4** → Java **17**\n" +
			"- **Minecraft 1.20.5 – 1.21.x** → Java **21**\n" +
			"- **Minecraft 26.x (CalVer)** → Java **25**\n" +
			"CraftDeck downloads **portable Eclipse Temurin** without admin rights inside **Settings → Java**.",
		ActionsEs: []model.AssistantAction{
			{Type: "open_settings", Label: "Abrir Ajustes > Java", Target: "java"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "open_settings", Label: "Open Settings > Java", Target: "java"},
		},
	},
	{
		ID: "mods_plugins_modpacks",
		Keywords: []string{
			"mod", "mods", "plugin", "plugins", "modpack", "modpacks", "datapack", "datapacks", "modrinth", "curseforge", "addon", "addons", "instalar", "geyser",
			"install", "mrpack", "pack", "complemento",
		},
		TitleEs:   "Instalar mods, plugins, modpacks y datapacks",
		TitleEn:   "Install mods, plugins, modpacks, and datapacks",
		SummaryEs: "Usa la pestaña Addons (Modrinth/CurseForge). En Arclight/Mohist puedes usar ambos mods y plugins.",
		SummaryEn: "Use the Addons tab (Modrinth/CurseForge). On Arclight/Mohist you can use both mods and plugins.",
		BodyEs: "Para añadir contenido a tu servidor:\n" +
			"- **Mods y plugins**: abre la pestaña **Addons** del servidor para buscar e instalar desde **Modrinth** o **CurseForge**.\n" +
			"- **Servidores híbridos (Arclight / Mohist)**: verás soporte para **ambos** `mods/` y `plugins/`.\n" +
			"- **Modpacks**: impórtalos o créalos desde el flujo de modpacks (`.mrpack` o CurseForge).\n" +
			"- **Datapacks**: se gestionan dentro de la pestaña **Mundos**.\n" +
			"Recuerda **reiniciar** el servidor después de instalar o quitar mods/plugins.",
		BodyEn: "To add content to your server:\n" +
			"- **Mods and plugins**: open the server's **Addons** tab to browse and install from **Modrinth** or **CurseForge**.\n" +
			"- **Hybrid servers (Arclight / Mohist)**: both `mods/` and `plugins/` are supported.\n" +
			"- **Modpacks**: import or create them from the modpack modal (`.mrpack` or CurseForge).\n" +
			"- **Datapacks**: manage them inside the **Worlds** tab.\n" +
			"Remember to **restart** the server after installing or removing mods/plugins.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Addons", Target: "addons"},
			{Type: "navigate_tab", Label: "Ir a Mundos / Datapacks", Target: "worlds"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Addons", Target: "addons"},
			{Type: "navigate_tab", Label: "Open Worlds / Datapacks", Target: "worlds"},
		},
	},
	{
		ID: "export_craftdeck_package",
		Keywords: []string{
			"exportar", "export", "importar", "import", "craftdeck", ".craftdeck", "migrar", "migrate", "compartir", "drive", "google drive", "escritorio", "desktop", "paquete", "package", "mover", "otra pc",
		},
		TitleEs:   "Exportar e importar servidores (.craftdeck)",
		TitleEn:   "Export and import servers (.craftdeck)",
		SummaryEs: "Empaqueta tu servidor en un .craftdeck hacia tu Escritorio, cualquier carpeta o Google Drive. Doble clic en el archivo lo instala.",
		SummaryEn: "Pack your server into a .craftdeck archive to Desktop, any folder, or Google Drive. Double-clicking it opens Import.",
		BodyEs: "Con los paquetes **`.craftdeck`** puedes mover tu servidor a otra PC sin perder nada:\n" +
			"1. Detén el servidor y abre **Configuración → Exportar y avanzado** (o **Mundos y Archivos**).\n" +
			"2. Elige **Completo** (incluye motor) o **Ligero** (reinstala el motor automáticamente al importar).\n" +
			"3. Guarda en tu **Escritorio**, cualquier carpeta o súbelo directo a **Google Drive**.\n" +
			"4. En otra PC con CraftDeck, basta con hacer **doble clic** sobre el archivo `.craftdeck` para abrir el importador.\n" +
			"También puedes pedírmelo directamente: *«Exporta mi servidor al Escritorio»*.",
		BodyEn: "With **`.craftdeck`** packages you can move your server to another PC safely:\n" +
			"1. Stop the server and open **Config → Export & advanced** (or **Worlds & Files**).\n" +
			"2. Choose **Full** (includes engine) or **Lightweight** (auto-reinstalls the engine on import).\n" +
			"3. Save to your **Desktop**, any folder, or upload straight to **Google Drive**.\n" +
			"4. On another PC with CraftDeck, **double-click** the `.craftdeck` file to open the importer.\n" +
			"You can also just ask me: *\"Export my server to Desktop\"*.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Configuración", Target: "config"},
			{Type: "navigate_tab", Label: "Ir a Mundos y archivos", Target: "worlds"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Config", Target: "config"},
			{Type: "navigate_tab", Label: "Open Worlds & files", Target: "worlds"},
		},
	},
	{
		ID: "ram_performance",
		Keywords: []string{
			"ram", "memoria", "lag", "lento", "tps", "aikar", "flags", "optimizar", "rendimiento", "outofmemoryerror", "heap", "asignar", "cuanta", "gb", "mb",
			"memory", "slow", "optimize", "performance", "allocate", "much", "jvm",
		},
		TitleEs:   "Cuánta RAM asignar y reducir el lag",
		TitleEn:   "How much RAM to allocate and reduce lag",
		SummaryEs: "Vanilla/Paper: 2–4 GB. Mods: 4–8 GB. Nunca asignes más del 75% de tu RAM total. Usa flags Aikar.",
		SummaryEn: "Vanilla/Paper: 2–4 GB. Modded: 4–8 GB. Never exceed ~75% of total RAM. Use Aikar's flags.",
		BodyEs: "Guía práctica de memoria en CraftDeck:\n" +
			"- **Vanilla / Paper (pocos amigos)**: 2 a 4 GB (`2048`–`4096 MB`).\n" +
			"- **Mods / Modpacks**: 4 a 8 GB (`4096`–`8192 MB`) según cantidad de mods.\n" +
			"- **Regla de oro**: deja libre al menos el **25% de la RAM del PC** (y más si juegas Minecraft en el mismo equipo).\n" +
			"- En **Configuración → Preset JVM** puedes activar **Aikar's Flags** para recolectar basura de Java con menos tirones.\n" +
			"- Si usas IA local, CraftDeck la cierra sola tras unos minutos para devolver toda la RAM al servidor.",
		BodyEn: "Practical memory guide in CraftDeck:\n" +
			"- **Vanilla / Paper (small group)**: 2 to 4 GB (`2048`–`4096 MB`).\n" +
			"- **Mods / Modpacks**: 4 to 8 GB (`4096`–`8192 MB`) depending on mod count.\n" +
			"- **Rule of thumb**: leave at least **25% of your PC's RAM free** (more if playing Minecraft on the same PC).\n" +
			"- Inside **Config → JVM Preset** you can enable **Aikar's Flags** for smoother GC pauses.\n" +
			"- When using Local AI, CraftDeck auto-unloads it after idle minutes so all RAM returns to your server.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Configuración", Target: "config"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Config", Target: "config"},
		},
	},
	{
		ID: "crashes_diagnostics",
		Keywords: []string{
			"error", "errores", "crash", "crasheo", "falla", "fallo", "arranca", "abre", "inicia", "cierra", "eula", "puerto", "ocupado", "bind", "dependencia", "falta", "consola", "log", "logs", "diagnostico",
			"failed", "fail", "wont", "start", "broken", "address", "already", "use", "missing", "dependency", "console", "diagnostic", "fix", "arreglar", "solucion",
		},
		TitleEs:   "Solucionar errores y crashes de arranque",
		TitleEn:   "Fix startup errors and crashes",
		SummaryEs: "Revisa el panel de diagnósticos en Consola para arreglar EULA, puerto ocupado, Java incompatible o RAM insuficiente.",
		SummaryEn: "Check the diagnostics bar in Console to fix EULA, port in use, Java mismatch, or out-of-memory crashes.",
		BodyEs: "Los 5 fallos más comunes al iniciar un servidor:\n" +
			"1. **EULA no aceptado**: acepta `eula=true` desde el aviso en **Consola** o en **Configuración**.\n" +
			"2. **Puerto ocupado (`bind to port`)**: cambia el puerto en **Configuración** (ej. `25566`) o cierra el otro servidor.\n" +
			"3. **Java incompatible (`UnsupportedClassVersionError`)**: instala la versión correcta en **Ajustes → Java**.\n" +
			"4. **Sin memoria (`OutOfMemoryError`)**: sube la RAM en **Configuración**.\n" +
			"5. **Falta dependencia de mod**: revisa la **Consola** e instala la librería faltante desde **Addons**.",
		BodyEn: "The 5 most common server startup failures:\n" +
			"1. **EULA not accepted**: set `eula=true` from the **Console** banner or **Config**.\n" +
			"2. **Port in use (`bind to port`)**: change the port in **Config** (e.g. `25566`) or stop the other server.\n" +
			"3. **Java mismatch (`UnsupportedClassVersionError`)**: install the required version in **Settings → Java**.\n" +
			"4. **Out of memory (`OutOfMemoryError`)**: raise RAM in **Config**.\n" +
			"5. **Missing mod dependency**: check **Console** and install the required library in **Addons**.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ver Consola", Target: "console"},
			{Type: "run_diagnostics", Label: "Analizar errores ahora"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Console", Target: "console"},
			{Type: "run_diagnostics", Label: "Run diagnostics now"},
		},
	},
	{
		ID: "backups_worlds",
		Keywords: []string{
			"backup", "backups", "respaldo", "copia", "seguridad", "guardar", "restaurar", "mundo", "mundos", "semilla", "seed", "archivos",
			"restore", "world", "worlds", "files", "save",
		},
		TitleEs:   "Backups, mundos y archivos",
		TitleEn:   "Backups, worlds, and files",
		SummaryEs: "Crea respaldos manuales o automáticos y gestiona mundos y datapacks desde la pestaña Mundos.",
		SummaryEn: "Create manual or scheduled backups and manage worlds and datapacks inside the Worlds tab.",
		BodyEs: "En la pestaña **Mundos** del servidor puedes:\n" +
			"- Hacer **backups ZIP** en cualquier momento (incluso con el servidor encendido usando `save-off` / `save-all flush` automático).\n" +
			"- Restaurar copias anteriores o subir/explorar archivos.\n" +
			"- Instalar o gestionar **datapacks** del mundo.\n" +
			"Para backups **automáticos** programados, usa la sección de automatización dentro de **Red**.",
		BodyEn: "Inside the server's **Worlds** tab you can:\n" +
			"- Create **ZIP backups** anytime (even while running via automatic `save-off` / `save-all flush`).\n" +
			"- Restore previous backups or browse/manage server files.\n" +
			"- Install or manage world **datapacks**.\n" +
			"For scheduled **automatic** backups, use the automation controls inside **Network**.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Mundos y archivos", Target: "worlds"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Worlds & files", Target: "worlds"},
		},
	},
	{
		ID: "players_whitelist",
		Keywords: []string{
			"jugador", "jugadores", "op", "operador", "admin", "permiso", "permisos", "whitelist", "lista", "blanca", "ban", "banear", "no", "premium", "cracked", "offline", "online-mode", "pirata",
			"player", "players", "operator", "permission", "permissions", "allowlist", "kick",
		},
		TitleEs:   "Jugadores, OP, whitelist y modo no-premium",
		TitleEn:   "Players, OP, whitelist, and offline mode",
		SummaryEs: "Administra permisos OP, whitelist y bans en Jugadores. Si desactivas online-mode, activa whitelist.",
		SummaryEn: "Manage OP, whitelist, and bans in Players. If disabling online-mode, turn on whitelist.",
		BodyEs: "Desde la pestaña **Jugadores** puedes:\n" +
			"- Dar o quitar **OP** (permisos de administrador).\n" +
			"- Activar la **whitelist** para controlar exactamente quién entra.\n" +
			"- **Banear** jugadores o IPs.\n" +
			"- Si usas **no-premium (`online-mode=false`)** en Configuración, te recomendamos activar **whitelist** y un plugin de autenticación si el servidor es público.",
		BodyEn: "From the **Players** tab you can:\n" +
			"- Grant or revoke **OP** (operator privileges).\n" +
			"- Enable **whitelist** to control exactly who can join.\n" +
			"- **Ban** players or IPs.\n" +
			"- If using **offline mode (`online-mode=false`)** in Config, enable **whitelist** (and an auth plugin if public) to prevent impersonation.",
		ActionsEs: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Ir a Jugadores", Target: "players"},
			{Type: "navigate_tab", Label: "Ir a Configuración", Target: "config"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "navigate_tab", Label: "Open Players", Target: "players"},
			{Type: "navigate_tab", Label: "Open Config", Target: "config"},
		},
	},
	{
		ID: "ai_help",
		Keywords: []string{
			"ia", "ai", "chatbot", "modelo", "cloudflare", "llama", "mistral", "qwen", "gemma", "granite", "ollama", "lmstudio", "privacidad", "gratis", "offline", "ram",
			"model", "local", "free", "privacy",
		},
		TitleEs:   "Cómo funciona el Asistente IA de CraftDeck (0 MB RAM)",
		TitleEn:   "How CraftDeck's AI Assistant works (0 MB RAM)",
		SummaryEs: "Usa modelos gratuitos de Cloudflare Workers AI sin consumir RAM ni API keys, más Guía Instantánea offline.",
		SummaryEn: "Uses Cloudflare Workers AI models with zero RAM usage and no API key required, plus the offline Instant Guide.",
		BodyEs: "El asistente de CraftDeck está pensado para laptops modestas y no consume RAM mientras juegas:\n" +
			"- **Cloudflare AI (0 MB RAM)**: elige entre **Llama 4 Scout 17B**, **Llama 3.3 70B**, **Mistral Small 3.1 24B**, **Qwen 3.8 27B**, **Gemma 4 26B** o **IBM Granite 4.0** directamente desde el selector del chat.\n" +
			"- **Guía Instantánea Offline**: 0 internet, 0 RAM, responde siempre al instante.\n" +
			"- **Ollama / LM Studio (Avanzado)**: opcional si ya los tienes corriendo en `127.0.0.1`.",
		BodyEn: "CraftDeck's assistant is built for small laptops and uses zero RAM while Minecraft runs:\n" +
			"- **Cloudflare AI (0 MB RAM)**: choose from **Llama 4 Scout 17B**, **Llama 3.3 70B**, **Mistral Small 3.1 24B**, **Qwen 3.8 27B**, **Gemma 4 26B**, or **IBM Granite 4.0** right from the chat picker.\n" +
			"- **Offline Instant Guide**: zero internet, zero RAM, always available.\n" +
			"- **Ollama / LM Studio (Advanced)**: optional if already running on `127.0.0.1`.",
		ActionsEs: []model.AssistantAction{
			{Type: "open_settings", Label: "Abrir Ajustes > Asistente IA", Target: "assistant"},
		},
		ActionsEn: []model.AssistantAction{
			{Type: "open_settings", Label: "Open Settings > AI Assistant", Target: "assistant"},
		},
	},
}

func foldText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'ä', 'â':
			r = 'a'
		case 'é', 'è', 'ë', 'ê':
			r = 'e'
		case 'í', 'ì', 'ï', 'î':
			r = 'i'
		case 'ó', 'ò', 'ö', 'ô':
			r = 'o'
		case 'ú', 'ù', 'ü', 'û':
			r = 'u'
		case 'ñ':
			r = 'n'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func tokenize(s string) []string {
	parts := strings.Fields(foldText(s))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) >= 2 {
			out = append(out, p)
		}
	}
	return out
}

// SearchKB ranks bilingual CraftDeck knowledge entries against query using deterministic token matching.
func SearchKB(query string, limit int) []KBMatch {
	if limit <= 0 {
		limit = 3
	}
	tokens := tokenize(query)
	if len(tokens) == 0 {
		return nil
	}
	qFold := foldText(query)

	matches := make([]KBMatch, 0, len(craftDeckKB))
	for _, entry := range craftDeckKB {
		score := 0
		titleFold := foldText(entry.TitleEs + " " + entry.TitleEn)
		for _, tok := range tokens {
			for _, kw := range entry.Keywords {
				kwFold := foldText(kw)
				if tok == kwFold {
					score += 4
				} else if len(tok) >= 4 && len(kwFold) >= 4 && (strings.HasPrefix(kwFold, tok) || strings.HasPrefix(tok, kwFold)) {
					score += 2
				}
			}
			if strings.Contains(titleFold, tok) {
				score += 2
			}
		}
		// Small boost for exact multi-word phrases
		if strings.Contains(qFold, "no premium") || strings.Contains(qFold, "online mode") {
			if entry.ID == "players_whitelist" {
				score += 6
			}
		}
		if strings.Contains(qFold, "invitar") && strings.Contains(qFold, "amigo") && entry.ID == "invite_friends" {
			score += 6
		}
		if score > 0 {
			matches = append(matches, KBMatch{Entry: entry, Score: score})
		}
	}

	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].Score > matches[j].Score
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

func isCrashQuery(q string) bool {
	folded := foldText(q)
	for _, kw := range []string{"error", "crash", "crashe", "fallo", "falla", "no arranca", "no inicia", "no abre", "fail", "broken", "fix", "arregl", "solucion", "log", "eula"} {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

func isPerformanceQuery(q string) bool {
	folded := foldText(q)
	for _, kw := range []string{"rendimiento", "performance", "lag", "tps", "cpu", "ram", "chunks", "view-distance", "view distance", "simulation-distance", "simulation distance", "aikar", "lento", "slow", "fps", "memoria", "memory"} {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

func buildPerformanceReport(lang string, snap RuntimeSnapshot) (string, []model.AssistantAction) {
	preset := snap.JvmPreset
	if preset == "" {
		preset = "default"
	}
	viewDist := strings.TrimSpace(snap.Properties["view-distance"])
	simDist := strings.TrimSpace(snap.Properties["simulation-distance"])
	viewNum, _ := strconv.Atoi(viewDist)
	simNum, _ := strconv.Atoi(simDist)

	var b strings.Builder
	fmt.Fprintf(&b, tr(
		lang,
		"### Análisis de rendimiento — %s\n\n",
		"### Performance report — %s\n\n",
		"### Análise de desempenho — %s\n\n",
		"### Analyse de performance — %s\n\n",
		"### Leistungsanalyse — %s\n\n",
	), snap.ServerName)

	stateStr := pick(
		snap.Running,
		tr(lang, "En línea", "Running", "Online", "En ligne", "Läuft"),
		tr(lang, "Detenido", "Stopped", "Parado", "Arrêté", "Gestoppt"),
	)
	fmt.Fprintf(&b, "- **%s:** %s (%s %s)\n", tr(lang, "Estado", "Status", "Estado", "Statut", "Status"), stateStr, ServerTypeDisplay(model.ServerType(snap.ServerType)), snap.MCVersion)
	if snap.Running {
		fmt.Fprintf(&b, "- **CPU:** %.1f%% (%d %s)\n", snap.CPUPercent, snap.CPUCores, tr(lang, "núcleos lógicos", "logical cores", "núcleos lógicos", "cœurs logiques", "logische Kerne"))
		fmt.Fprintf(&b, "- **RAM:** %d MB / %d MB %s\n", snap.MemoryUsedMB, snap.MemoryMB, tr(lang, "usados", "used", "usados", "utilisés", "belegt"))
		fmt.Fprintf(&b, "- **%s:** %d\n", tr(lang, "Jugadores activos", "Active players", "Jogadores ativos", "Joueurs actifs", "Aktive Spieler"), snap.PlayerCount)
	} else {
		fmt.Fprintf(&b, "- **RAM %s:** %d MB", tr(lang, "asignada", "allocated", "alocada", "allouée", "zugewiesen"), snap.MemoryMB)
		if snap.TotalRAMMB > 0 {
			fmt.Fprintf(&b, " (Host: %d MB total / %d MB %s)", snap.TotalRAMMB, snap.AvailRAMMB, tr(lang, "libres", "free", "livres", "libres", "frei"))
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "- **JVM Preset:** `%s`\n", preset)
	if viewDist != "" || simDist != "" {
		fmt.Fprintf(&b, "- **Chunks:** `view-distance=%s`, `simulation-distance=%s`\n", pick(viewDist != "", viewDist, "—"), pick(simDist != "", simDist, "—"))
	}
	if snap.ModCount > 0 || snap.PluginCount > 0 {
		fmt.Fprintf(&b, "- **Addons:** %d mods · %d plugins\n", snap.ModCount, snap.PluginCount)
	}

	var recs []string
	if preset != "aikar" {
		recs = append(recs, tr(lang,
			"Activa los **flags de Aikar** (`jvmPreset: aikar`) para suavizar las pausas del recolector de basura (GC).",
			"Enable **Aikar's flags** (`jvmPreset: aikar`) to smooth out garbage-collection pauses.",
			"Ative as **flags de Aikar** (`jvmPreset: aikar`) para reduzir pausas do GC.",
			"Activez les **flags d'Aikar** (`jvmPreset: aikar`) pour limiter les pauses du GC.",
			"Aktiviere **Aikar-Flags** (`jvmPreset: aikar`), um GC-Pausen zu glätten.",
		))
	}
	if viewNum > 10 || simNum > 8 {
		recs = append(recs, tr(lang,
			fmt.Sprintf("Reduce `view-distance` (actual `%d`) a `8` y `simulation-distance` (actual `%d`) a `6` para bajar carga de CPU y chunks.", viewNum, simNum),
			fmt.Sprintf("Lower `view-distance` (now `%d`) to `8` and `simulation-distance` (now `%d`) to `6` to ease CPU/chunk load.", viewNum, simNum),
			fmt.Sprintf("Reduza `view-distance` (atual `%d`) para `8` e `simulation-distance` (atual `%d`) para `6`.", viewNum, simNum),
			fmt.Sprintf("Réduisez `view-distance` (actuel `%d`) à `8` et `simulation-distance` (actuel `%d`) à `6`.", viewNum, simNum),
			fmt.Sprintf("Senke `view-distance` (aktuell `%d`) auf `8` und `simulation-distance` (aktuell `%d`) auf `6`.", viewNum, simNum),
		))
	}
	if snap.RecommendedMaxMB > 0 && snap.MemoryMB > snap.RecommendedMaxMB {
		recs = append(recs, tr(lang,
			fmt.Sprintf("La RAM asignada (**%d MB**) supera el máximo recomendado (**%d MB**); bajarla evita swapping en Windows.", snap.MemoryMB, snap.RecommendedMaxMB),
			fmt.Sprintf("Allocated RAM (**%d MB**) exceeds the recommended max (**%d MB**); lowering it avoids OS swapping.", snap.MemoryMB, snap.RecommendedMaxMB),
			fmt.Sprintf("A RAM alocada (**%d MB**) passa do recomendado (**%d MB**); reduzir evita swapping.", snap.MemoryMB, snap.RecommendedMaxMB),
			fmt.Sprintf("La RAM allouée (**%d MB**) dépasse le maximum recommandé (**%d MB**).", snap.MemoryMB, snap.RecommendedMaxMB),
			fmt.Sprintf("Zugewiesener RAM (**%d MB**) liegt über dem empfohlenen Maximum (**%d MB**).", snap.MemoryMB, snap.RecommendedMaxMB),
		))
	}
	if snap.ModCount > 30 && snap.MemoryMB < 4096 {
		recs = append(recs, tr(lang,
			fmt.Sprintf("Tienes **%d mods** y solo **%d MB** de RAM; conviene subir a **4–6 GB**.", snap.ModCount, snap.MemoryMB),
			fmt.Sprintf("You have **%d mods** on only **%d MB** of RAM; consider raising it to **4–6 GB**.", snap.ModCount, snap.MemoryMB),
			fmt.Sprintf("Você tem **%d mods** com **%d MB** de RAM; considere subir para **4–6 GB**.", snap.ModCount, snap.MemoryMB),
			fmt.Sprintf("Vous avez **%d mods** pour seulement **%d MB** de RAM ; passez à **4–6 Go**.", snap.ModCount, snap.MemoryMB),
			fmt.Sprintf("Du hast **%d Mods** bei nur **%d MB** RAM; erhöhe auf **4–6 GB**.", snap.ModCount, snap.MemoryMB),
		))
	}
	if strings.EqualFold(snap.ServerType, string(model.TypeVanilla)) {
		recs = append(recs, tr(lang,
			"Si notas lag con Vanilla, considera **Paper** o **Purpur** para ganar TPS y poder usar plugins.",
			"If Vanilla feels laggy, consider **Paper** or **Purpur** for better TPS and plugin support.",
			"Se sentir lag no Vanilla, considere **Paper** ou **Purpur** para mais TPS.",
			"Si Vanilla lag, envisagez **Paper** ou **Purpur** pour améliorer les TPS.",
			"Wenn Vanilla laggt, teste **Paper** oder **Purpur** für bessere TPS.",
		))
	}
	if snap.Running && snap.MemoryMB > 0 && snap.MemoryUsedMB > (snap.MemoryMB*85)/100 {
		recs = append(recs, tr(lang,
			"El consumo de RAM está por encima del **85%**: reduce chunks o asigna un poco más de memoria.",
			"RAM usage is above **85%**: lower chunk distances or allocate a bit more memory.",
			"O uso de RAM está acima de **85%**: reduza chunks ou aloque mais memória.",
			"L'utilisation RAM dépasse **85 %** : réduisez les chunks ou allouez plus de mémoire.",
			"Die RAM-Auslastung liegt über **85 %**: Chunks senken oder etwas mehr RAM zuweisen.",
		))
	}

	b.WriteString(tr(lang, "\n**Recomendaciones:**\n", "\n**Recommendations:**\n", "\n**Recomendações:**\n", "\n**Recommandations :**\n", "\n**Empfehlungen:**\n"))
	if len(recs) == 0 {
		b.WriteString(tr(lang,
			"- Tu configuración actual se ve equilibrada. Puedes pedirme *«Optimiza mi servidor»* cuando quieras ajustar flags o chunks.\n",
			"- Your current setup looks balanced. You can ask *\"Optimize my server\"* anytime to tune flags or chunks.\n",
			"- Sua configuração atual está equilibrada. Você pode pedir *\"Otimize meu servidor\"* quando quiser.\n",
			"- Votre configuration actuelle semble équilibrée. Demandez *\"Optimise mon serveur\"* si besoin.\n",
			"- Deine aktuelle Konfiguration wirkt ausgewogen. Frag jederzeit *\"Optimiere meinen Server\"*.\n",
		))
	} else {
		for _, r := range recs {
			fmt.Fprintf(&b, "- %s\n", r)
		}
		b.WriteString(tr(lang,
			"\nSi quieres que lo aplique por ti, escríbeme **«Optimiza mi servidor»**.",
			"\nWant me to apply these tweaks? Say **\"Optimize my server\"**.",
			"\nQuer que eu aplique? Diga **\"Otimize meu servidor\"**.",
			"\nVoulez-vous que je les applique ? Dites **\"Optimise mon serveur\"**.",
			"\nSoll ich das anwenden? Schreib **\"Optimiere meinen Server\"**.",
		))
	}

	return strings.TrimSpace(b.String()), []model.AssistantAction{
		{Type: "navigate_tab", Label: tr(lang, "Ir a Configuración", "Open Config", "Ir para Configuração", "Ouvrir Configuration", "Konfiguration öffnen"), Target: "config"},
	}
}

func localizeKBAction(a model.AssistantAction, lang string) model.AssistantAction {
	switch a.Type {
	case "open_wizard":
		if strings.Contains(strings.ToLower(a.Label), "wizard") || strings.Contains(strings.ToLower(a.Label), "asistente") {
			a.Label = tr(lang, "Abrir asistente de creación", "Open creation wizard", "Abrir assistente de criação", "Ouvrir l'assistant de création", "Erstellungsassistent öffnen")
		} else {
			a.Label = tr(lang, "Crear nuevo servidor", "Create new server", "Criar novo servidor", "Créer un serveur", "Neuen Server erstellen")
		}
	case "navigate_tab":
		switch a.Target {
		case "network":
			a.Label = tr(lang, "Ir a Red y túneles", "Open Network & tunnels", "Ir para Rede e túneis", "Ouvrir Réseau et tunnels", "Netzwerk & Tunnel öffnen")
		case "addons":
			a.Label = tr(lang, "Ir a Addons", "Open Addons", "Ir para Addons", "Ouvrir Addons", "Addons öffnen")
		case "worlds":
			if strings.Contains(strings.ToLower(a.Label), "datapack") {
				a.Label = tr(lang, "Ir a Mundos / Datapacks", "Open Worlds / Datapacks", "Ir para Mundos / Datapacks", "Ouvrir Mondes / Datapacks", "Welten / Datapacks öffnen")
			} else {
				a.Label = tr(lang, "Ir a Mundos y archivos", "Open Worlds & files", "Ir para Mundos e arquivos", "Ouvrir Mondes et fichiers", "Welten & Dateien öffnen")
			}
		case "config":
			a.Label = tr(lang, "Ir a Configuración", "Open Config", "Ir para Configuração", "Ouvrir Configuration", "Konfiguration öffnen")
		case "console":
			a.Label = tr(lang, "Ver Consola", "Open Console", "Abrir Console", "Ouvrir Console", "Konsole öffnen")
		case "players":
			a.Label = tr(lang, "Ir a Jugadores", "Open Players", "Ir para Jogadores", "Ouvrir Joueurs", "Spieler öffnen")
		}
	case "open_settings":
		switch a.Target {
		case "java":
			a.Label = tr(lang, "Abrir Ajustes > Java", "Open Settings > Java", "Abrir Configurações > Java", "Ouvrir Paramètres > Java", "Einstellungen > Java öffnen")
		case "assistant":
			a.Label = tr(lang, "Abrir Ajustes > Asistente IA", "Open Settings > AI Assistant", "Abrir Configurações > Assistente IA", "Ouvrir Paramètres > Assistant IA", "Einstellungen > KI-Assistent öffnen")
		}
	case "run_diagnostics":
		a.Label = tr(lang, "Analizar errores ahora", "Run diagnostics now", "Analisar erros agora", "Analyser les erreurs", "Fehler jetzt analysieren")
	}
	return a
}

// ActionsForQuery returns safe CraftDeck UI action buttons matching a user query and current diagnostics.
func ActionsForQuery(query, lang string, snap RuntimeSnapshot) []model.AssistantAction {
	seen := make(map[string]bool)
	out := make([]model.AssistantAction, 0, 4)
	add := func(a model.AssistantAction) {
		key := a.Type + ":" + a.Target + ":" + a.Value
		if seen[key] || len(out) >= 4 {
			return
		}
		seen[key] = true
		out = append(out, a)
	}

	if snap.ServerSelected && len(snap.Diagnostics) > 0 && isCrashQuery(query) {
		for _, iss := range snap.Diagnostics {
			for _, a := range diagnosticIssueToActions(iss, lang) {
				add(a)
			}
		}
	}

	for _, m := range SearchKB(query, 2) {
		list := m.Entry.ActionsEs
		if lang == "en" {
			list = m.Entry.ActionsEn
		}
		for _, a := range list {
			add(localizeKBAction(a, lang))
		}
	}
	return out
}

func diagnosticIssueToActions(iss model.DiagnosticIssue, lang string) []model.AssistantAction {
	switch iss.ActionType {
	case "install_java":
		label := tr(
			lang,
			fmt.Sprintf("Instalar Java %s", iss.ActionValue),
			fmt.Sprintf("Install Java %s", iss.ActionValue),
			fmt.Sprintf("Instalar Java %s", iss.ActionValue),
			fmt.Sprintf("Installer Java %s", iss.ActionValue),
			fmt.Sprintf("Java %s installieren", iss.ActionValue),
		)
		return []model.AssistantAction{{Type: "install_java", Label: label, Value: iss.ActionValue}}
	case "change_port", "increase_ram":
		label := tr(lang, "Ir a Configuración", "Open Config", "Abrir Configuração", "Ouvrir Configuration", "Konfiguration öffnen")
		return []model.AssistantAction{{Type: "navigate_tab", Label: label, Target: "config"}}
	case "accept_eula":
		label := tr(lang, "Ver Consola (aceptar EULA)", "Open Console (accept EULA)", "Abrir Console (aceitar EULA)", "Ouvrir Console (accepter EULA)", "Konsole öffnen (EULA akzeptieren)")
		return []model.AssistantAction{{Type: "navigate_tab", Label: label, Target: "console"}}
	default:
		label := tr(lang, "Ver Consola", "Open Console", "Abrir Console", "Ouvrir Console", "Konsole öffnen")
		return []model.AssistantAction{{Type: "navigate_tab", Label: label, Target: "console"}}
	}
}

// AnswerInstant generates a zero-RAM guided answer in es, en, pt, fr, or de using CraftDeck's KB and live diagnostics.
func AnswerInstant(query, lang string, snap RuntimeSnapshot) (string, []model.AssistantAction) {
	if snap.ServerSelected && len(snap.Diagnostics) > 0 && isCrashQuery(query) {
		var b strings.Builder
		fmt.Fprintf(&b, tr(
			lang,
			"Detecté **%d problema(s)** en **%s**:\n\n",
			"I detected **%d issue(s)** on **%s**:\n\n",
			"Detectei **%d problema(s)** em **%s**:\n\n",
			"J'ai détecté **%d problème(s)** sur **%s** :\n\n",
			"Ich habe **%d Problem(e)** auf **%s** erkannt:\n\n",
		), len(snap.Diagnostics), snap.ServerName)
		for i, iss := range snap.Diagnostics {
			if i >= 4 {
				break
			}
			fmt.Fprintf(&b, "%d. **%s** — %s\n", i+1, iss.Title, iss.Explanation)
		}
		b.WriteString(tr(
			lang,
			"\nUsa el botón rápido de abajo para ir directo a la solución.",
			"\nUse the quick action button below to jump straight to the fix.",
			"\nUse o botão rápido abaixo para ir direto à solução.",
			"\nUtilisez le bouton rapide ci-dessous pour accéder à la solution.",
			"\nNutze den Schnellbutton unten, um direkt zur Lösung zu springen.",
		))
		return b.String(), ActionsForQuery(query, lang, snap)
	}

	if snap.ServerSelected && isPerformanceQuery(query) {
		return buildPerformanceReport(lang, snap)
	}

	matches := SearchKB(query, 2)
	if len(matches) == 0 {
		switch lang {
		case "en":
			return "I can guide you step by step inside CraftDeck! Try asking about:\n" +
					"- **Creating your first server** (or picking Paper, Fabric, Forge, Arclight)\n" +
					"- **Inviting friends** without port forwarding (Pinggy, playit.gg, Tailscale)\n" +
					"- **Java versions** (8, 17, 21, 25 portable)\n" +
					"- **Mods, plugins, modpacks & RAM**\n" +
					"- **Fixing crashes or console errors**\n\n" +
					"Want open-ended answers? You can switch **Cloudflare AI** models in **Settings → AI Assistant**.",
				[]model.AssistantAction{
					{Type: "open_wizard", Label: "Create new server"},
					{Type: "open_settings", Label: "Choose AI model", Target: "assistant"},
				}
		case "pt":
			return "Posso guiar você passo a passo no CraftDeck! Pergunte sobre:\n" +
					"- **Criar seu primeiro servidor** (ou escolher Paper, Fabric, Forge, Arclight)\n" +
					"- **Convidar amigos** sem abrir portas (Pinggy, playit.gg, Tailscale)\n" +
					"- **Versões do Java** (8, 17, 21, 25 portátil)\n" +
					"- **Mods, plugins, modpacks e RAM**\n" +
					"- **Corrigir crashes ou erros do console**\n\n" +
					"Quer respostas completas? Use **Cloudflare AI** no seletor acima ou em **Configurações → Assistente IA**.",
				[]model.AssistantAction{
					{Type: "open_wizard", Label: "Criar novo servidor"},
					{Type: "open_settings", Label: "Escolher modelo IA", Target: "assistant"},
				}
		case "fr":
			return "Je peux vous guider étape par étape dans CraftDeck ! Posez une question sur :\n" +
					"- **Créer votre premier serveur** (ou choisir Paper, Fabric, Forge, Arclight)\n" +
					"- **Inviter des amis** sans redirection de ports (Pinggy, playit.gg, Tailscale)\n" +
					"- **Versions de Java** (8, 17, 21, 25 portable)\n" +
					"- **Mods, plugins, modpacks et RAM**\n" +
					"- **Corriger les crashs ou erreurs de console**\n\n" +
					"Besoin de réponses libres ? Choisissez un modèle **Cloudflare AI** dans **Paramètres → Assistant IA**.",
				[]model.AssistantAction{
					{Type: "open_wizard", Label: "Créer un serveur"},
					{Type: "open_settings", Label: "Choisir un modèle IA", Target: "assistant"},
				}
		case "de":
			return "Ich führe dich Schritt für Schritt durch CraftDeck! Frag mich zu:\n" +
					"- **Ersten Server erstellen** (oder Paper, Fabric, Forge, Arclight wählen)\n" +
					"- **Freunde einladen** ohne Portweiterleitung (Pinggy, playit.gg, Tailscale)\n" +
					"- **Java-Versionen** (8, 17, 21, 25 portabel)\n" +
					"- **Mods, Plugins, Modpacks & RAM**\n" +
					"- **Crashes oder Konsolenfehler beheben**\n\n" +
					"Für freie Antworten kannst du **Cloudflare AI** unter **Einstellungen → KI-Assistent** wählen.",
				[]model.AssistantAction{
					{Type: "open_wizard", Label: "Neuen Server erstellen"},
					{Type: "open_settings", Label: "KI-Modell wählen", Target: "assistant"},
				}
		default:
			return "¡Puedo guiarte paso a paso dentro de CraftDeck! Pregúntame sobre:\n" +
					"- **Crear tu primer servidor** (o elegir Paper, Fabric, Forge, Arclight)\n" +
					"- **Invitar amigos** sin abrir puertos (Pinggy, playit.gg, Tailscale)\n" +
					"- **Versiones de Java** (8, 17, 21, 25 portable)\n" +
					"- **Mods, plugins, modpacks y cuánta RAM asignar**\n" +
					"- **Arreglar errores o crashes de la consola**\n\n" +
					"También puedes usar **Cloudflare AI** (0 MB RAM, sin API key) desde el selector superior o en **Ajustes → Asistente IA**.",
				[]model.AssistantAction{
					{Type: "open_wizard", Label: "Crear nuevo servidor"},
					{Type: "open_settings", Label: "Elegir modelo IA", Target: "assistant"},
				}
		}
	}

	primary := matches[0].Entry
	var b strings.Builder
	if lang == "es" {
		fmt.Fprintf(&b, "**%s**\n\n%s", primary.TitleEs, primary.BodyEs)
		if len(matches) > 1 && matches[1].Score >= 4 {
			sec := matches[1].Entry
			fmt.Fprintf(&b, "\n\n---\n**Relacionado — %s**\n%s", sec.TitleEs, sec.SummaryEs)
		}
	} else {
		fmt.Fprintf(&b, "**%s**\n\n%s", primary.TitleEn, primary.BodyEn)
		if len(matches) > 1 && matches[1].Score >= 4 {
			sec := matches[1].Entry
			fmt.Fprintf(&b, "\n\n---\n**Related — %s**\n%s", sec.TitleEn, sec.SummaryEn)
		}
	}

	return b.String(), ActionsForQuery(query, lang, snap)
}

// BuildRAGSnippet formats the top 3 matching CraftDeck guides for local LLM system prompt injection.
func BuildRAGSnippet(query, lang string) string {
	matches := SearchKB(query, 3)
	if len(matches) == 0 {
		// Fallback to core overview so small models never hallucinate non-existent menus.
		matches = []KBMatch{
			{Entry: craftDeckKB[0]},
			{Entry: craftDeckKB[2]},
			{Entry: craftDeckKB[6]},
		}
	}
	var b strings.Builder
	for _, m := range matches {
		if lang == "es" {
			fmt.Fprintf(&b, "### %s\n%s\n\n", m.Entry.TitleEs, m.Entry.BodyEs)
		} else {
			fmt.Fprintf(&b, "### %s\n%s\n\n", m.Entry.TitleEn, m.Entry.BodyEn)
		}
	}
	return strings.TrimSpace(b.String())
}
