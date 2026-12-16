# Política de Marca, Logotipos y Recursos Visuales (`TRADEMARK.md`)

**Última actualización:** 15 de diciembre de 2026  
**Titular de los derechos:** Manuel Guia (`Th3Monarch`) — [`craftdeckv4@gmail.com`](mailto:craftdeckv4@gmail.com)

---

## 1. Alcance de la licencia GNU GPLv3 vs. Marca y Assets

En **CraftDeck** separamos de forma clara la licencia del **código fuente** de la titularidad sobre la **identidad visual y la marca**:

1. **Código fuente (Go, TypeScript, HTML, CSS):**  
   Está licenciado bajo **GNU General Public License v3.0 o posterior (`GPL-3.0-or-later`)** (ver [`LICENSE`](LICENSE)).  
   *Nota:* De acuerdo con las Secciones 7(b) y 7(e) de la GNU GPLv3, la licencia sobre el código exige conservar los avisos legales/de autoría y **no concede derechos de marca comercial**.

2. **Marca y recursos visuales/audiovisuales (Todos los derechos reservados):**  
   Los siguientes elementos quedan **excluidos de GNU GPLv3** y pertenecen exclusivamente a Manuel Guia (`Th3Monarch`), con **todos los derechos reservados**:
   - El nombre **"CraftDeck"** y el identificador de proyecto asociado.
   - Los logotipos e iconos de la aplicación: `build/appicon.png`, `build/windows/icon.ico`.
   - Todos los iconos gráficos personalizados bajo `frontend/public/icons/`.
   - Todos los wallpapers personalizados bajo `frontend/public/wallpapers/`.
   - Todo el material promocional, flyers, portadas, videos, miniaturas y branding web oficial.

---

## 2. Reglas obligatorias para forks, lanzadores (launchers) e integraciones

Si deseas bifurcar (*fork*), modificar o **integrar código de CraftDeck dentro de otro launcher o aplicación**, debes cumplir obligatoriamente estas **4 condiciones**:

1. **Copyleft completo (GNU GPLv3):**  
   Toda la obra derivada o combinada (incluyendo el launcher o aplicación completa que incorpore código de CraftDeck) **debe distribuirse bajo GNU GPLv3**, poniendo a disposición pública su código fuente completo. Está prohibido integrar código de CraftDeck en software propietario o de código cerrado sin una licencia comercial escrita aparte.
2. **Atribución y avisos intactos:**  
   Debes mantener los archivos [`LICENSE`](LICENSE), [`NOTICE`](NOTICE), los encabezados de copyright en el código fuente y acreditar claramente a **Manuel Guia (`Th3Monarch`)** como autor original de CraftDeck.
3. **Nombre e identidad visual propios:**  
   Debes asignar un nombre distinto a tu proyecto y **eliminar o sustituir** los logotipos, iconos (`frontend/public/icons/`), wallpapers (`frontend/public/wallpapers/`) y referencias de marca de CraftDeck antes de distribuir tu versión, salvo permiso expreso por escrito.
4. **Sin respaldo oficial implícito:**  
   No puedes presentar un fork o integración de terceros como una versión oficial de CraftDeck ni sugerir respaldo o afiliación con CraftDeck, Mojang AB o Microsoft.

---

## 3. Permisos especiales o licencias comerciales

¿Quieres integrar componentes de CraftDeck en un proyecto incompatible con GPLv3 o solicitar autorización puntual para usar recursos gráficos?  
Escríbenos con los detalles del proyecto a **[craftdeckv4@gmail.com](mailto:craftdeckv4@gmail.com)** para evaluar una licencia o acuerdo específico por escrito.

---

## English Summary — Brand, Trademark & Assets Policy

- **Source code** (Go, TypeScript, HTML, CSS) is licensed under **GNU GPLv3 (`GPL-3.0-or-later`)** as detailed in [`LICENSE`](LICENSE).
- **Trademarks & Creative Assets** — including the **"CraftDeck"** name, application icons (`build/appicon.png`, `build/windows/icon.ico`), custom icons (`frontend/public/icons/`), custom wallpapers (`frontend/public/wallpapers/`), and all promotional media — are **All Rights Reserved** by **Manuel Guia (`Th3Monarch`)** and are **NOT** covered by GNU GPLv3 (pursuant to GPLv3 Sections 7(b) and 7(e)).
- Any fork or third-party launcher integrating CraftDeck code **must**:
  1. License and publish the entire combined/derived work under **GNU GPLv3**.
  2. Preserve [`LICENSE`](LICENSE), [`NOTICE`](NOTICE), and copyright credits to **Manuel Guia (`Th3Monarch`)**.
  3. Rebrand with a distinct project name and replace all reserved CraftDeck logos, icons, and wallpapers unless granted prior written permission (`craftdeckv4@gmail.com`).
  4. Never imply official endorsement by CraftDeck, Mojang AB, or Microsoft.
