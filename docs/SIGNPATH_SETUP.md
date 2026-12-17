# Firma Digital Gratuita (Open Source) con SignPath Foundation — Adiós SmartScreen

Un instalador NSIS sin firma digital sigue mostrando la pantalla azul **"Windows protegió su PC" (SmartScreen)** hasta que acumula reputación o se firma con un certificado **Authenticode**. Como **CraftDeck** tiene licencia libre **GNU GPLv3**, califica para firma digital gratuita a través de **SignPath Foundation**.

El workflow [.github/workflows/release.yml](../.github/workflows/release.yml) ya incluye el paso opcional listo para activarse cuando tengas tu cuenta aprobada.

---

## 1. Requisitos previos
- Repositorio público en GitHub bajo licencia OSI aprobada (`GNU GPLv3` — ya presente en `LICENSE`).
- Política de código abierto y privacidad documentada (disponible en el repo / web oficial).
- Build reproducible desde GitHub Actions sin compilación manual local (ya automatizado con tags `v*`).

## 2. Solicitud en SignPath Foundation
1. Entra a [https://signpath.io/foundation](https://signpath.io/foundation) y solicita acceso al programa **SignPath Foundation** para proyectos Open Source.
2. Vincula tu repositorio `Th3Monarch/CraftDeck-V4` (App de GitHub de SignPath).
3. Dentro del panel de SignPath, crea:
   - Un **Project** (por ejemplo, `craftdeck`).
   - Una **Signing Policy** vinculada al workflow `release.yml`.
   - Una **Artifact Configuration** que firme `CraftDeck-Setup-v*.exe` y `CraftDeck-Portable-v*.exe` (nota: el NSIS Setup envuelve a `CraftDeck.exe`; puedes firmar ambos `.exe` en el paquete).
4. Genera un **CI User API Token** en SignPath.

## 3. Activar la firma automática en GitHub (`Th3Monarch/CraftDeck-V4`)
Ve a **Settings → Secrets and variables → Actions** en tu repositorio de GitHub:

1. En **Secrets**, crea:
   - `SIGNPATH_API_TOKEN` → el token CI de SignPath.
2. En **Variables**, crea:
   - `SIGNPATH_ENABLED` → `true`
   - `SIGNPATH_ORG_ID` → ID de tu organización en SignPath
   - `SIGNPATH_PROJECT_SLUG` → slug del proyecto (ej. `craftdeck`)
   - `SIGNPATH_SIGNING_POLICY` → slug de tu política de firma
   - `SIGNPATH_ARTIFACT_CONF` → slug de tu configuración de artefacto

## 4. Cómo funciona al subir un nuevo tag
Cada vez que hagas:
```bash
git tag v4.0.4
git push origin v4.0.4
```
GitHub Actions compilará automáticamente `CraftDeck-Setup-v4.0.4.exe` y `CraftDeck-Portable-v4.0.4.exe`, los enviará a SignPath si `SIGNPATH_ENABLED == 'true'`, recalculará `SHA256SUMS.txt` con los binarios firmados y publicará el Release completo en GitHub.
