; CraftDeck Windows Per-User NSIS Installer (MUI2 Unicode, ES/EN/PT/FR/DE)
Unicode True
ManifestDPIAware true

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"

!ifndef PRODUCT_VERSION
  !define PRODUCT_VERSION "4.2.1"
!endif
!ifndef PRODUCT_VERSION_FOUR
  !define PRODUCT_VERSION_FOUR "${PRODUCT_VERSION}.0"
!endif
!ifndef SOURCE_EXE
  !define SOURCE_EXE "..\..\bin\CraftDeck.exe"
!endif
!ifndef OUT_FILE
  !define OUT_FILE "..\..\bin\CraftDeck-Setup-v${PRODUCT_VERSION}.exe"
!endif
!ifndef ICON_FILE
  !define ICON_FILE "..\icon.ico"
!endif
!ifndef LICENSE_FILE
  !define LICENSE_FILE "..\..\..\LICENSE"
!endif

!define PRODUCT_NAME "CraftDeck"
!define PRODUCT_PUBLISHER "Manuel Guia (Th3Monarch)"
!define PRODUCT_WEB_SITE "https://craftdeck.space"
!define UNINSTALL_REG_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\CraftDeck"
!define APP_REG_KEY "Software\CraftDeck"
!define WEBVIEW2_REG_PATH "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define WEBVIEW2_WOW64_PATH "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
!define WEBVIEW2_DL_URL "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
!define TRAY_WINDOW_CLASS "CraftDeckTrayWindowClass"
!define WM_CRAFTDECK_QUIT 0x8002

Name "${PRODUCT_NAME} ${PRODUCT_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$LOCALAPPDATA\Programs\CraftDeck"
InstallDirRegKey HKCU "${APP_REG_KEY}" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ShowInstDetails show
ShowUnInstDetails show

; File Version Information
VIProductVersion "${PRODUCT_VERSION_FOUR}"
VIAddVersionKey "ProductName" "${PRODUCT_NAME}"
VIAddVersionKey "CompanyName" "${PRODUCT_PUBLISHER}"
VIAddVersionKey "LegalCopyright" "Copyright (C) 2026 ${PRODUCT_PUBLISHER}"
VIAddVersionKey "FileDescription" "CraftDeck Installer (${PRODUCT_VERSION})"
VIAddVersionKey "FileVersion" "${PRODUCT_VERSION_FOUR}"
VIAddVersionKey "ProductVersion" "${PRODUCT_VERSION}"

; Modern UI Settings
!define MUI_ABORTWARNING
!define MUI_ICON "${ICON_FILE}"
!define MUI_UNICON "${ICON_FILE}"
!define MUI_LANGDLL_ALWAYSSHOW
!define MUI_LANGDLL_REGISTRY_ROOT "HKCU"
!define MUI_LANGDLL_REGISTRY_KEY "${APP_REG_KEY}"
!define MUI_LANGDLL_REGISTRY_VALUENAME "InstallerLanguage"

; Finish Page Settings
!define MUI_FINISHPAGE_RUN "$INSTDIR\CraftDeck.exe"
!define MUI_FINISHPAGE_RUN_TEXT "$(LAUNCH_APP_TEXT)"
!define MUI_FINISHPAGE_LINK "${PRODUCT_WEB_SITE}"
!define MUI_FINISHPAGE_LINK_LOCATION "${PRODUCT_WEB_SITE}"

; Installer Pages
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${LICENSE_FILE}"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

; Uninstaller Pages
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

; Supported Languages
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "PortugueseBR"
!insertmacro MUI_LANGUAGE "Portuguese"
!insertmacro MUI_LANGUAGE "French"
!insertmacro MUI_LANGUAGE "German"

LangString SEC_CORE_NAME ${LANG_SPANISH} "Aplicación principal de CraftDeck"
LangString SEC_CORE_NAME ${LANG_ENGLISH} "CraftDeck Core Application"
LangString SEC_CORE_NAME ${LANG_PORTUGUESEBR} "Aplicativo principal do CraftDeck"
LangString SEC_CORE_NAME ${LANG_PORTUGUESE} "Aplicação principal do CraftDeck"
LangString SEC_CORE_NAME ${LANG_FRENCH} "Application principale CraftDeck"
LangString SEC_CORE_NAME ${LANG_GERMAN} "CraftDeck Hauptanwendung"

LangString SEC_SHORTCUTS_NAME ${LANG_SPANISH} "Accesos directos (Menú Inicio y Escritorio)"
LangString SEC_SHORTCUTS_NAME ${LANG_ENGLISH} "Shortcuts (Start Menu & Desktop)"
LangString SEC_SHORTCUTS_NAME ${LANG_PORTUGUESEBR} "Atalhos (Menu Iniciar e Área de Trabalho)"
LangString SEC_SHORTCUTS_NAME ${LANG_PORTUGUESE} "Atalhos (Menu Iniciar e Ambiente de Trabalho)"
LangString SEC_SHORTCUTS_NAME ${LANG_FRENCH} "Raccourcis (Menu Démarrer et Bureau)"
LangString SEC_SHORTCUTS_NAME ${LANG_GERMAN} "Verknüpfungen (Startmenü & Desktop)"

LangString LAUNCH_APP_TEXT ${LANG_SPANISH} "Iniciar CraftDeck ahora"
LangString LAUNCH_APP_TEXT ${LANG_ENGLISH} "Launch CraftDeck now"
LangString LAUNCH_APP_TEXT ${LANG_PORTUGUESEBR} "Iniciar CraftDeck agora"
LangString LAUNCH_APP_TEXT ${LANG_PORTUGUESE} "Iniciar CraftDeck agora"
LangString LAUNCH_APP_TEXT ${LANG_FRENCH} "Lancer CraftDeck maintenant"
LangString LAUNCH_APP_TEXT ${LANG_GERMAN} "CraftDeck jetzt starten"

LangString UNINSTALL_SHORTCUT_NAME ${LANG_SPANISH} "Desinstalar CraftDeck"
LangString UNINSTALL_SHORTCUT_NAME ${LANG_ENGLISH} "Uninstall CraftDeck"
LangString UNINSTALL_SHORTCUT_NAME ${LANG_PORTUGUESEBR} "Desinstalar CraftDeck"
LangString UNINSTALL_SHORTCUT_NAME ${LANG_PORTUGUESE} "Desinstalar CraftDeck"
LangString UNINSTALL_SHORTCUT_NAME ${LANG_FRENCH} "Désinstaller CraftDeck"
LangString UNINSTALL_SHORTCUT_NAME ${LANG_GERMAN} "CraftDeck deinstallieren"

LangString WV2_MISSING_MSG ${LANG_SPANISH} "CraftDeck requiere Microsoft Edge WebView2 Runtime para mostrar la interfaz.$\r$\nNo se detectó en el sistema.$\r$\n$\r$\n¿Deseas abrir la página oficial de descarga de Microsoft ahora?"
LangString WV2_MISSING_MSG ${LANG_ENGLISH} "CraftDeck requires Microsoft Edge WebView2 Runtime to display its UI.$\r$\nIt was not detected on this PC.$\r$\n$\r$\nDo you want to open Microsoft's official download page now?"
LangString WV2_MISSING_MSG ${LANG_PORTUGUESEBR} "O CraftDeck requer o Microsoft Edge WebView2 Runtime para exibir a interface.$\r$\nNão foi detectado neste PC.$\r$\n$\r$\nDeseja abrir a página oficial de download da Microsoft agora?"
LangString WV2_MISSING_MSG ${LANG_PORTUGUESE} "O CraftDeck requer o Microsoft Edge WebView2 Runtime para apresentar a interface.$\r$\nNão foi detetado neste PC.$\r$\n$\r$\nDeseja abrir a página oficial de transferência da Microsoft agora?"
LangString WV2_MISSING_MSG ${LANG_FRENCH} "CraftDeck nécessite Microsoft Edge WebView2 Runtime pour afficher son interface.$\r$\nIl n'a pas été détecté sur ce PC.$\r$\n$\r$\nSouhaitez-vous ouvrir la page officielle de téléchargement de Microsoft ?"
LangString WV2_MISSING_MSG ${LANG_GERMAN} "CraftDeck benötigt Microsoft Edge WebView2 Runtime zur Anzeige der Oberfläche.$\r$\nEs wurde auf diesem PC nicht gefunden.$\r$\n$\r$\nMöchtest du jetzt die offizielle Microsoft-Downloadseite öffnen?"

LangString APP_RUNNING_MSG ${LANG_SPANISH} "CraftDeck sigue abierto en segundo plano y bloquea la actualización del archivo.$\r$\nCierra CraftDeck desde la bandeja del sistema y haz clic en Reintentar."
LangString APP_RUNNING_MSG ${LANG_ENGLISH} "CraftDeck is still running in the background and locks the executable.$\r$\nClose CraftDeck from the system tray and click Retry."
LangString APP_RUNNING_MSG ${LANG_PORTUGUESEBR} "O CraftDeck ainda está aberto em segundo plano e bloqueando o arquivo.$\r$\nFeche o CraftDeck na bandeja do sistema e clique em Tentar novamente."
LangString APP_RUNNING_MSG ${LANG_PORTUGUESE} "O CraftDeck ainda está em execução em segundo plano e bloqueia o ficheiro.$\r$\nFeche o CraftDeck na área de notificação e clique em Tentar novamente."
LangString APP_RUNNING_MSG ${LANG_FRENCH} "CraftDeck est toujours ouvert en arrière-plan et verrouille le fichier.$\r$\nFermez CraftDeck depuis la zone de notification puis cliquez sur Réessayer."
LangString APP_RUNNING_MSG ${LANG_GERMAN} "CraftDeck läuft noch im Hintergrund und blockiert die Datei.$\r$\nSchließe CraftDeck im Infobereich und klicke auf Wiederholen."

Var ShouldRelaunch

!macro CloseRunningCraftDeck LABEL_PREFIX
  ${If} ${FileExists} "$INSTDIR\CraftDeck.exe"
    ClearErrors
    Delete "$INSTDIR\CraftDeck.exe"
    ${IfNot} ${FileExists} "$INSTDIR\CraftDeck.exe"
      Goto ${LABEL_PREFIX}_done
    ${EndIf}

    ; Request graceful shutdown via tray window even when CraftDeck is hidden in the system tray
    FindWindow $R1 "${TRAY_WINDOW_CLASS}" ""
    ${If} $R1 != 0
      SendMessage $R1 ${WM_CRAFTDECK_QUIT} 0 0 /TIMEOUT=2000
    ${EndIf}

    StrCpy $R0 0
    ${LABEL_PREFIX}_retry_delete:
      ClearErrors
      Delete "$INSTDIR\CraftDeck.exe"
      ${IfNot} ${FileExists} "$INSTDIR\CraftDeck.exe"
        Goto ${LABEL_PREFIX}_done
      ${EndIf}
      IntOp $R0 $R0 + 1
      ${If} $R0 == 10
      ${OrIf} $R0 == 20
      ${OrIf} $R0 == 30
      ${OrIf} $R0 == 40
      ${OrIf} $R0 == 50
        FindWindow $R1 "${TRAY_WINDOW_CLASS}" ""
        ${If} $R1 != 0
          SendMessage $R1 ${WM_CRAFTDECK_QUIT} 0 0 /TIMEOUT=2000
        ${EndIf}
      ${EndIf}
      ${If} $R0 < 60
        Sleep 500
        Goto ${LABEL_PREFIX}_retry_delete
      ${EndIf}
      ${IfNot} ${Silent}
        MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(APP_RUNNING_MSG)" IDRETRY ${LABEL_PREFIX}_retry_reset
        Abort
${LABEL_PREFIX}_retry_reset:
        FindWindow $R1 "${TRAY_WINDOW_CLASS}" ""
        ${If} $R1 != 0
          SendMessage $R1 ${WM_CRAFTDECK_QUIT} 0 0 /TIMEOUT=2000
        ${EndIf}
        StrCpy $R0 0
        Goto ${LABEL_PREFIX}_retry_delete
      ${Else}
        SetErrorLevel 1
        Abort
      ${EndIf}
    ${LABEL_PREFIX}_done:
  ${EndIf}
!macroend

Function CheckWebView2Runtime
  Push $0
  Push $1
  StrCpy $1 ""

  SetRegView 64
  ReadRegStr $0 HKLM "${WEBVIEW2_REG_PATH}" "pv"
  ${If} $0 != ""
    StrCpy $1 $0
    Goto done_wv2
  ${EndIf}
  ReadRegStr $0 HKCU "${WEBVIEW2_REG_PATH}" "pv"
  ${If} $0 != ""
    StrCpy $1 $0
    Goto done_wv2
  ${EndIf}

  SetRegView 32
  ReadRegStr $0 HKLM "${WEBVIEW2_WOW64_PATH}" "pv"
  ${If} $0 != ""
    StrCpy $1 $0
    Goto done_wv2
  ${EndIf}
  ReadRegStr $0 HKLM "${WEBVIEW2_REG_PATH}" "pv"
  ${If} $0 != ""
    StrCpy $1 $0
    Goto done_wv2
  ${EndIf}
  ReadRegStr $0 HKCU "${WEBVIEW2_REG_PATH}" "pv"
  ${If} $0 != ""
    StrCpy $1 $0
  ${EndIf}

done_wv2:
  SetRegView lastused
  ${If} $1 == ""
    ${IfNot} ${Silent}
      MessageBox MB_YESNO|MB_ICONINFORMATION "$(WV2_MISSING_MSG)" IDYES open_wv2
      Goto end_wv2
open_wv2:
      ExecShell "open" "${WEBVIEW2_DL_URL}"
    ${EndIf}
  ${EndIf}
end_wv2:
  Pop $1
  Pop $0
FunctionEnd

Function .onInit
  SetShellVarContext current
  StrCpy $ShouldRelaunch "0"

  Push $0
  Push $1
  ${GetParameters} $0
  ${GetOptions} $0 "/RELAUNCH" $1
  IfErrors +2 0
  StrCpy $ShouldRelaunch "1"
  Pop $1
  Pop $0

  ${IfNot} ${Silent}
    !insertmacro MUI_LANGDLL_DISPLAY
  ${EndIf}

  Call CheckWebView2Runtime
FunctionEnd

Function un.onInit
  SetShellVarContext current
  ${IfNot} ${Silent}
    !insertmacro MUI_UNGETLANGUAGE
  ${EndIf}
FunctionEnd

Section "$(SEC_CORE_NAME)" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"

  ; Ask any running instance (including hidden in tray) to quit cleanly and release its lock
  !insertmacro CloseRunningCraftDeck "inst"

  File "/oname=CraftDeck.exe" "${SOURCE_EXE}"

  ; Persist install metadata & register Add/Remove Programs in HKCU (zero UAC)
  WriteRegStr HKCU "${APP_REG_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${APP_REG_KEY}" "Version" "${PRODUCT_VERSION}"

  ; Register .craftdeck file association (double-click to import & CraftDeck icon, zero UAC)
  WriteRegStr HKCU "Software\Classes\.craftdeck" "" "CraftDeck.ServerPackage"
  WriteRegStr HKCU "Software\Classes\.craftdeck" "Content Type" "application/x-craftdeck-server"
  WriteRegStr HKCU "Software\Classes\CraftDeck.ServerPackage" "" "CraftDeck Server Package"
  WriteRegStr HKCU "Software\Classes\CraftDeck.ServerPackage\DefaultIcon" "" "$INSTDIR\CraftDeck.exe,0"
  WriteRegStr HKCU "Software\Classes\CraftDeck.ServerPackage\shell\open\command" "" '"$INSTDIR\CraftDeck.exe" "%1"'
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayName" "${PRODUCT_NAME}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayVersion" "${PRODUCT_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "Publisher" "${PRODUCT_PUBLISHER}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "URLInfoAbout" "${PRODUCT_WEB_SITE}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayIcon" "$INSTDIR\CraftDeck.exe,0"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "NoRepair" 1

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "EstimatedSize" "$0"
SectionEnd

Section "$(SEC_SHORTCUTS_NAME)" SecShortcuts
  CreateDirectory "$SMPROGRAMS\CraftDeck"
  CreateShortCut "$SMPROGRAMS\CraftDeck\CraftDeck.lnk" "$INSTDIR\CraftDeck.exe" "" "$INSTDIR\CraftDeck.exe" 0
  CreateShortCut "$SMPROGRAMS\CraftDeck\$(UNINSTALL_SHORTCUT_NAME).lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\Uninstall.exe" 0
  CreateShortCut "$DESKTOP\CraftDeck.lnk" "$INSTDIR\CraftDeck.exe" "" "$INSTDIR\CraftDeck.exe" 0
SectionEnd

Function .onInstSuccess
  ${If} $ShouldRelaunch == "1"
    Sleep 600
    Exec '"$INSTDIR\CraftDeck.exe"'
  ${EndIf}
FunctionEnd

Section "Uninstall"
  ; Note: User Minecraft servers and %APPDATA%\MinecraftServerManager data are strictly preserved.
  Delete "$SMPROGRAMS\CraftDeck\CraftDeck.lnk"
  Delete "$SMPROGRAMS\CraftDeck\Desinstalar CraftDeck.lnk"
  Delete "$SMPROGRAMS\CraftDeck\Uninstall CraftDeck.lnk"
  Delete "$SMPROGRAMS\CraftDeck\Désinstaller CraftDeck.lnk"
  Delete "$SMPROGRAMS\CraftDeck\CraftDeck deinstallieren.lnk"
  RMDir "$SMPROGRAMS\CraftDeck"
  Delete "$DESKTOP\CraftDeck.lnk"

  !insertmacro CloseRunningCraftDeck "uninst"

  Delete "$INSTDIR\CraftDeck.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKCU "Software\Classes\.craftdeck"
  DeleteRegKey HKCU "Software\Classes\CraftDeck.ServerPackage"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'

  DeleteRegKey HKCU "${UNINSTALL_REG_KEY}"
  DeleteRegKey HKCU "${APP_REG_KEY}"
SectionEnd
