Unicode true

; Per-user Windows x64 installer, adapted from the NSIS template of Wails 3.1.0.
; `task windows:package` builds it and passes:
;   -DINFO_PRODUCTVERSION=X.Y.Z    from VERSION
;   -DARG_WAILS_AMD64_BINARY=path  bounty-runner.exe
;   -DARG_ENGINE_DIR=path          the frozen engine (bounty-run.exe and _internal\)
; Relative paths are resolved against this script's folder.

!ifndef INFO_PRODUCTVERSION
    !error "pass -DINFO_PRODUCTVERSION"
!endif
!ifndef ARG_WAILS_AMD64_BINARY
    !error "pass -DARG_WAILS_AMD64_BINARY"
!endif
!ifndef ARG_ENGINE_DIR
    !error "pass -DARG_ENGINE_DIR"
!endif

!define INFO_PROJECTNAME "bounty-runner"
!define INFO_COMPANYNAME "busconductors"
!define INFO_PRODUCTNAME "Bounty Runner"
!define INFO_COPYRIGHT "Copyright (c) 2026 busconductors"
!define PRODUCT_EXECUTABLE "${INFO_PROJECTNAME}.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
!define WEBVIEW2_KEY "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

RequestExecutionLevel user

!include "x64.nsh"
!include "WinVer.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "MUI.nsh"

# The version information for these two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_FINISHPAGE_NOAUTOCLOSE
!define MUI_ABORTWARNING

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

## Releases are unsigned. To sign the installer and uninstaller:
#!uninstfinalize 'signtool --file "%1"'
#!finalize 'signtool --file "%1"'

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\..\bin\${INFO_PROJECTNAME}-amd64-installer.exe"
InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
# An upgrade defaults to the folder chosen last time.
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
ShowInstDetails show

# A running executable cannot be opened for writing. The engine outlives the
# app, so a scan may still hold it after the window is closed. Silent runs
# cancel instead of retrying. $0 is the file to check.
!macro defineRequireUnlocked UN
Function ${UN}requireUnlocked
    ${DoWhile} ${FileExists} "$0"
        ClearErrors
        FileOpen $1 "$0" a
        ${IfNot} ${Errors}
            FileClose $1
            ${ExitDo}
        ${EndIf}
        ${If} ${Cmd} `MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$0 is in use.$\r$\n$\r$\nWait for running scans to finish, or stop them in ${INFO_PRODUCTNAME}, then close the app and retry." /SD IDCANCEL IDCANCEL`
            SetErrorLevel 2
            Abort "Cancelled: $0 is in use."
        ${EndIf}
    ${Loop}
FunctionEnd
!macroend
!insertmacro defineRequireUnlocked ""
!insertmacro defineRequireUnlocked "un."

!macro requireNotRunning UN
    StrCpy $0 "$INSTDIR\engine\bounty-run.exe"
    Call ${UN}requireUnlocked
    StrCpy $0 "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Call ${UN}requireUnlocked
!macroend

# Install WebView2 by launching the bootstrapper, unless a runtime is present.
# https://docs.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution#online-only-deployment
!macro webview2runtime
    SetRegView 64
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\${WEBVIEW2_KEY}" "pv"
    ${If} $0 == ""
        ReadRegStr $0 HKCU "Software\${WEBVIEW2_KEY}" "pv"
    ${EndIf}
    ${If} $0 == ""
        SetDetailsPrint both
        DetailPrint "Installing: WebView2 Runtime"
        SetDetailsPrint listonly

        InitPluginsDir
        CreateDirectory "$pluginsdir\webview2bootstrapper"
        SetOutPath "$pluginsdir\webview2bootstrapper"
        File "MicrosoftEdgeWebview2Setup.exe"
        ExecWait '"$pluginsdir\webview2bootstrapper\MicrosoftEdgeWebview2Setup.exe" /silent /install'

        SetDetailsPrint both
    ${EndIf}
!macroend

Function .onInit
    ${IfNot} ${AtLeastWin10}
    ${OrIfNot} ${IsNativeAMD64}
        MessageBox MB_OK "This product requires 64-bit (x64) Windows 10 or later." /SD IDOK
        SetErrorLevel 65
        Abort
    ${EndIf}
FunctionEnd

Section
    SetShellVarContext current
    !insertmacro requireNotRunning ""
    !insertmacro webview2runtime

    # Upgrade: drop the old engine's libraries so none linger beside the new
    # ones. Only where our engine already is, to leave a chosen folder's own
    # files alone.
    ${If} ${FileExists} "$INSTDIR\engine\bounty-run.exe"
        RMDir /r "$INSTDIR\engine\_internal"
    ${EndIf}
    SetOutPath "$INSTDIR\engine"
    File "${ARG_ENGINE_DIR}\bounty-run.exe"
    File /r "${ARG_ENGINE_DIR}\_internal"

    SetOutPath $INSTDIR
    File "/oname=${PRODUCT_EXECUTABLE}" "${ARG_WAILS_AMD64_BINARY}"

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    WriteUninstaller "$INSTDIR\uninstall.exe"

    SetRegView 64
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${INFO_COMPANYNAME}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${INFO_PRODUCTNAME}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${INFO_PRODUCTVERSION}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" "$\"$INSTDIR\uninstall.exe$\""
    WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" "$\"$INSTDIR\uninstall.exe$\" /S"

    ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
    IntFmt $0 "0x%08X" $0
    WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" "$0"
SectionEnd

Section "uninstall"
    SetShellVarContext current
    !insertmacro requireNotRunning "un."

    # The WebView2 browser cache only. User data stays: settings
    # (%APPDATA%\bounty-run-desktop), runs (%LOCALAPPDATA%\bounty-run) and the
    # API keys in Credential Manager.
    RMDir /r "$AppData\${PRODUCT_EXECUTABLE}"

    # Remove only what the installer wrote: the user may have chosen a folder
    # that holds other files, so $INSTDIR is removed only when empty.
    Delete "$INSTDIR\engine\bounty-run.exe"
    RMDir /r "$INSTDIR\engine\_internal"
    RMDir "$INSTDIR\engine"
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\uninstall.exe"
    RMDir "$INSTDIR"

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    SetRegView 64
    DeleteRegKey HKCU "${UNINST_KEY}"
SectionEnd
