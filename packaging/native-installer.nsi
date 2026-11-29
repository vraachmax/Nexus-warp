Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
Name "NEXUS Native Preview"
OutFile "NEXUS-Native-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\NEXUS Native"
RequestExecutionLevel admin
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Russian"
Section
  SetShellVarContext all
  SetRegView 64
  IfFileExists "$INSTDIR\native\NEXUS-Connect.exe" 0 copyfiles
  ExecWait '"$INSTDIR\native\NEXUS-Connect.exe" -service-action=stop' $0
  StrCmp $0 0 copyfiles
  Abort "Не удалось остановить службу NEXUS."
  copyfiles:
  SetOutPath "$INSTDIR"
  File /r "bundle\*"
  ExecWait '"$INSTDIR\native\NEXUS-Connect.exe" -service-action=install' $0
  StrCmp $0 0 installed
  Abort "Не удалось запустить службу NEXUS."
  installed:
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\NEXUS Native"
  CreateShortcut "$SMPROGRAMS\NEXUS Native\NEXUS.lnk" "$INSTDIR\native\NEXUS-Desktop.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative" "DisplayName" "NEXUS Native Preview"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
  SetShellVarContext all
  SetRegView 64
  ExecWait '"$INSTDIR\native\NEXUS-Connect.exe" -service-action=remove' $0
  StrCmp $0 0 removed
  Abort "Не удалось удалить службу NEXUS."
  removed:
  Delete "$SMPROGRAMS\NEXUS Native\NEXUS.lnk"
  RMDir "$SMPROGRAMS\NEXUS Native"
  RMDir /r "$INSTDIR\native"
  RMDir /r "$INSTDIR\licenses"
  Delete "$INSTDIR\README_RU.md"
  Delete "$INSTDIR\README_NATIVE.md"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative"
SectionEnd
