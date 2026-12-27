; Caston · Per-user installer for Windows x64. Pair through the existing Go setup flow.
Unicode true
RequestExecutionLevel user
SetCompressor /SOLID lzma
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinMessages.nsh"
!define APP "Codex Feishu Bridge"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\CodexFeishuBridge"
Name "${APP}"
OutFile "dist/release/codex-feishu-bridge-windows-x64.exe"
InstallDir "$LOCALAPPDATA\CodexFeishuBridge"
BrandingText "Caston"
!define MUI_ICON "dist/bridge.ico"
!define MUI_UNICON "dist/bridge.ico"
!define MUI_WELCOMEPAGE_TEXT "请先安装并登录 Codex CLI。$\r$\n$\r$\n首次安装时，请使用飞书扫描弹出的二维码，确认创建机器人。已有的配对将保留。$\r$\n$\r$\n安装程序将为当前用户配置 Codex 钩子和登录自启动。"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "如跳过扫码，请重新打开终端并运行 codex-feishu-bridge setup。配对后请在 Codex CLI 中输入 /hooks，核对并信任 Bridge 的钩子。$\r$\n$\r$\n在目标会话发一条消息，再用飞书私聊机器人发送 /status。"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Function .onInit
    ${IfNot} ${IsNativeAMD64}
        MessageBox MB_ICONSTOP "本安装包仅支持 Windows x64。" /SD IDOK
        Abort
    ${EndIf}
FunctionEnd

; Caston · Keep the local script policy scoped to this process. Machine policy remains in effect.
!macro RunSetup args
    ${DisableX64FSRedirection}
    nsExec::ExecToStack '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy RemoteSigned -File "$PLUGINSDIR\install.ps1" ${args}'
    ${EnableX64FSRedirection}
    Pop $0
    Pop $1
    ${If} $0 != 0
        DetailPrint "$1"
        MessageBox MB_ICONSTOP "操作未完成。请检查 Codex CLI 和飞书配对，然后重试。$\r$\n$1" /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}
!macroend

Section "Bridge"
    InitPluginsDir
    SetOutPath "$PLUGINSDIR"
    File "scripts\install.ps1"
    SetOutPath "$PLUGINSDIR\windows"
    File "packaging\windows\Launcher.cs"
    SetOutPath "$PLUGINSDIR\dist\windows-amd64"
    File "dist\windows-amd64\codex-feishu-bridge.exe"
    DetailPrint "首次安装请用飞书扫码。完成配对后将启动后台服务。"
    !insertmacro RunSetup "-DeferPairing"
    WriteUninstaller "$INSTDIR\Uninstall.exe"
    SetRegView 64
    WriteRegStr HKCU "${KEY}" "DisplayName" "${APP}"
    WriteRegStr HKCU "${KEY}" "Publisher" "Caston"
    WriteRegStr HKCU "${KEY}" "DisplayVersion" "0.1.2"
    WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\Uninstall.exe"
    WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
    WriteRegDWORD HKCU "${KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=3000
    IfFileExists "$PROFILE\.config\codex-feishu-bridge\config.json" done
    MessageBox MB_YESNO "现在用飞书扫码配对？选择“否”后，可在新终端运行 codex-feishu-bridge setup。" /SD IDNO IDNO done
    nsExec::ExecToStack '"$INSTDIR\codex-feishu-bridge.exe" setup'
    Pop $0
    Pop $1
    ${If} $0 != 0
        MessageBox MB_ICONEXCLAMATION "命令已安装。未配对时请在新终端运行 codex-feishu-bridge setup。已配对但服务启动失败时，请重新运行安装向导。$\r$\n$1" /SD IDOK
    ${EndIf}
    done:
SectionEnd

Section "Uninstall"
    InitPluginsDir
    SetOutPath "$PLUGINSDIR"
    File "scripts\install.ps1"
    !insertmacro RunSetup "-Uninstall"
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=3000
    SetRegView 64
    DeleteRegKey HKCU "${KEY}"
    Delete "$INSTDIR\Uninstall.exe"
    RMDir "$INSTDIR"
SectionEnd
