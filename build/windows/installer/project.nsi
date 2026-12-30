; SigxorVpn（燧岚VPN）NSIS 安装脚本（NSIS 3.x，Unicode）
;
; 按用户安装（无需管理员）：默认装入 %LOCALAPPDATA%\Programs\SigxorVpn。
; 开始菜单目录为 $SMPROGRAMS\SigxorVpn，只创建「燧岚VPN.lnk」一个启动快捷方式，
; 不创建卸载快捷方式；桌面快捷方式为可选组件（Section /o）且默认不勾选（BRAND-05）。
; 安装与卸载清理旧标识 SigxorQuickTrubo、更早的 quicktrubo、旧显示名「燧岚远程组网」
; 与英文搜索别名「Sigxor Quick Trubo」遗留入口，保留用户数据（BRAND-08、DATA-06）。
;
; 本文件必须保存为 UTF-8 with BOM，否则 makensis 按 ANSI 解析中文会乱码。

Unicode true
ManifestDPIAware true

; wails build -nsis 会生成 wails_tools.nsh 并提供 INFO_PRODUCTVERSION / ARG_WAILS_*_BINARY；
; 这里的常量覆盖 Wails 默认值，确保显示名与标识符合品牌规范。
!define INFO_PROJECTNAME    "SigxorVpn"
!define INFO_COMPANYNAME    "FNSoftware"
!define INFO_PRODUCTNAME    "燧岚VPN"
!define INFO_COPYRIGHT      "Copyright (c) 2026 pengcunfu"
!define PRODUCT_EXECUTABLE  "SigxorVpn.exe"
!define UNINST_KEY_NAME     "SigxorVpn"
!define REQUEST_EXECUTION_LEVEL "user"

!include "wails_tools.nsh"
!include "MUI2.nsh"

!define APP_NAME "SigxorVpn"
!define APP_DISPLAY_NAME "燧岚VPN"
!define APP_EXE "SigxorVpn.exe"

; 旧标识与旧入口（BRAND-08）：SigxorQuickTrubo 是本次改名前的标识，quicktrubo 是更早的标识。
!define LEGACY_NAME_1 "SigxorQuickTrubo"
!define LEGACY_NAME_2 "quicktrubo"
!define LEGACY_EXE_1 "SigxorQuickTrubo.exe"
!define LEGACY_EXE_2 "quicktrubo.exe"
!define LEGACY_DISPLAY_NAME "燧岚远程组网"
!define LEGACY_ALIAS "Sigxor Quick Trubo"
!define LEGACY_UNINST_KEY_1 "Software\Microsoft\Windows\CurrentVersion\Uninstall\SigxorQuickTrubo"
!define LEGACY_UNINST_KEY_2 "Software\Microsoft\Windows\CurrentVersion\Uninstall\quicktrubo"
!define LEGACY_UNINST_KEY_3 "Software\Microsoft\Windows\CurrentVersion\Uninstall\quicktruboquicktrubo"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define UNINST_EXE "uninstall.exe"
!define SHORTCUT_DESC "SigxorVpn（燧岚VPN）：通过 SSH 把 WireGuard 隧道下发到多台服务器与 Windows 主机的组网控制台"

; 版本号四段式（来自 wails.json 的 info.productVersion）
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${APP_DISPLAY_NAME} 安装程序"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${APP_NAME}"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING

!define MUI_WELCOMEPAGE_TITLE "安装 ${APP_DISPLAY_NAME} ${INFO_PRODUCTVERSION}"
!define MUI_WELCOMEPAGE_TEXT "${APP_DISPLAY_NAME}（${APP_NAME}）是 Windows 桌面组网控制台：通过 SSH 把 WireGuard 隧道下发到多台 Linux 服务器与 Windows 主机。$\r$\n$\r$\n安装到当前用户目录，无需管理员权限；配置与数据保存在「文档\FNSoftware\SigxorVpn」。$\r$\n$\r$\n点击「下一步」继续。"
!define MUI_FINISHPAGE_TITLE "${APP_DISPLAY_NAME} 安装完成"
!define MUI_FINISHPAGE_TEXT "${APP_DISPLAY_NAME} ${INFO_PRODUCTVERSION} 已安装到你的电脑。$\r$\n$\r$\n首次启动会自动导入旧版本（SigxorQuickTrubo / quicktrubo）的数据目录，旧数据不会被修改或删除。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即运行 ${APP_DISPLAY_NAME}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

Name "${APP_DISPLAY_NAME}"
OutFile "..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
InstallDir "$LOCALAPPDATA\Programs\${APP_NAME}"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
ShowInstDetails show
ShowUninstDetails show

LangString DESC_SecMain ${LANG_SIMPCHINESE} "主程序、开始菜单快捷方式与卸载程序。"
LangString DESC_SecDesktop ${LANG_SIMPCHINESE} "在桌面创建 ${APP_DISPLAY_NAME} 快捷方式（默认不创建）。"

; 清理旧标识 SigxorQuickTrubo、更早的 quicktrubo、旧显示名与英文搜索别名遗留入口（BRAND-08），
; 保留用户数据目录。
!macro CleanupLegacy
  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${LEGACY_EXE_1} /F'
  Pop $0
  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${LEGACY_EXE_2} /F'
  Pop $0
  Sleep 300

  ; 旧开始菜单目录与快捷方式（含旧显示名、英文搜索别名与旧根级快捷方式）
  Delete "$SMPROGRAMS\${LEGACY_NAME_1}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_NAME_1}\*.lnk"
  RMDir "$SMPROGRAMS\${LEGACY_NAME_1}"
  Delete "$SMPROGRAMS\${LEGACY_NAME_2}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_NAME_2}\*.lnk"
  RMDir "$SMPROGRAMS\${LEGACY_NAME_2}"
  Delete "$SMPROGRAMS\${LEGACY_DISPLAY_NAME}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_ALIAS}.lnk"
  Delete "$SMPROGRAMS\${APP_DISPLAY_NAME}.lnk"

  ; 旧桌面快捷方式（含历史版本创建过的旧显示名、英文别名与旧标识快捷方式）
  Delete "$DESKTOP\${LEGACY_NAME_1}.lnk"
  Delete "$DESKTOP\${LEGACY_NAME_2}.lnk"
  Delete "$DESKTOP\${LEGACY_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${LEGACY_ALIAS}.lnk"
  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"

  ; 旧自启值与卸载项
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_NAME_1}"
  DeleteRegValue HKCU "${RUN_KEY}" "${LEGACY_NAME_2}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY_1}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY_1}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY_2}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY_2}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY_3}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY_3}"

  ; 旧按用户安装目录
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}\${LEGACY_EXE_1}.bak"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}\${LEGACY_EXE_1}.rollback"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}\${LEGACY_EXE_1}"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}\NOTICE"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}\${UNINST_EXE}"
  RMDir "$LOCALAPPDATA\Programs\${LEGACY_NAME_1}"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}\${LEGACY_EXE_2}.bak"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}\${LEGACY_EXE_2}.rollback"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}\${LEGACY_EXE_2}"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}\NOTICE"
  Delete "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}\${UNINST_EXE}"
  RMDir "$LOCALAPPDATA\Programs\${LEGACY_NAME_2}"

  ; 旧 Wails 模板默认的 Program Files 安装目录（无权限删除时静默跳过）
  Delete "$PROGRAMFILES64\${LEGACY_NAME_1}\${LEGACY_NAME_1}\${LEGACY_EXE_1}.bak"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_1}\${LEGACY_NAME_1}\${LEGACY_EXE_1}"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_1}\${LEGACY_NAME_1}\NOTICE"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_1}\${LEGACY_NAME_1}\${UNINST_EXE}"
  RMDir "$PROGRAMFILES64\${LEGACY_NAME_1}\${LEGACY_NAME_1}"
  RMDir "$PROGRAMFILES64\${LEGACY_NAME_1}"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_2}\${LEGACY_NAME_2}\${LEGACY_EXE_2}.bak"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_2}\${LEGACY_NAME_2}\${LEGACY_EXE_2}"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_2}\${LEGACY_NAME_2}\NOTICE"
  Delete "$PROGRAMFILES64\${LEGACY_NAME_2}\${LEGACY_NAME_2}\${UNINST_EXE}"
  RMDir "$PROGRAMFILES64\${LEGACY_NAME_2}\${LEGACY_NAME_2}"
  RMDir "$PROGRAMFILES64\${LEGACY_NAME_2}"
!macroend

Function .onInit
  !insertmacro wails.checkArchitecture
FunctionEnd

Section "主程序" SecMain
  SectionIn RO
  !insertmacro wails.setShellContext

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  Sleep 500

  SetOutPath "$INSTDIR"
  !insertmacro wails.files
  File "/oname=NOTICE" "..\..\..\NOTICE"
  WriteUninstaller "$INSTDIR\${UNINST_EXE}"

  !insertmacro wails.webview2runtime
  !insertmacro CleanupLegacy

  ; 开始菜单目录统一为 SigxorVpn（无空格）；目录内只放中文显示名一个启动快捷方式，
  ; 不创建英文搜索别名与卸载快捷方式（卸载走 Windows「设置 > 应用」，BRAND-05）。
  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"

  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP_DISPLAY_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${INFO_PRODUCTVERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "燧岚 (FNSoftware)"
  WriteRegStr HKCU "${UNINST_KEY}" "Comments" "${SHORTCUT_DESC}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\${UNINST_EXE}"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\${UNINST_EXE}" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

; /o：桌面快捷方式为可选组件，默认不勾选
Section /o "桌面快捷方式" SecDesktop
  SetShellVarContext current
  CreateShortcut "$DESKTOP\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} $(DESC_SecMain)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} $(DESC_SecDesktop)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  !insertmacro wails.setShellContext

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  Sleep 500

  Delete "$INSTDIR\${APP_EXE}.bak"
  Delete "$INSTDIR\${APP_EXE}.rollback"
  Delete "$INSTDIR\.update_ok"
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\NOTICE"

  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_DISPLAY_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  !insertmacro CleanupLegacy

  DeleteRegValue HKCU "${RUN_KEY}" "${APP_NAME}"
  DeleteRegKey HKCU "${UNINST_KEY}"

  Delete "$INSTDIR\${UNINST_EXE}"
  RMDir "$INSTDIR"

  ; 卸载保留用户数据目录（DATA-06）：不删除 文档\FNSoftware\SigxorVpn。
SectionEnd
