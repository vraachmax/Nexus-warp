Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
Name "NEXUS Native Preview"
OutFile "NEXUS-Native-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\NEXUS Native"
RequestExecutionLevel admin
!ifdef NEXUS_SIGN
  !uninstfinalize 'cmd.exe /d /c nexus-sign.cmd "%1"' = 0
  !finalize 'cmd.exe /d /c nexus-sign.cmd "%1"' = 0
!endif
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Russian"
Function .onInit
  StrCpy $INSTDIR "$PROGRAMFILES64\NEXUS Native"
FunctionEnd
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
  ExecWait '"$SYSDIR\sc.exe" failure NexusNativeController reset= 86400 actions= restart/5000/restart/15000/none/0' $0
  StrCmp $0 0 recoveryflag
  Abort "Не удалось настроить восстановление службы."
  recoveryflag:
  ExecWait '"$SYSDIR\sc.exe" failureflag NexusNativeController 1' $0
  StrCmp $0 0 recoverydone
  Abort "Не удалось настроить обработку ошибок службы."
  recoverydone:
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
  ClearErrors
  ExecWait '"$INSTDIR\native\NexusWfpGuard.exe" clear' $0
  IfErrors cleanupfailed
  StrCmp $0 0 cleanupdone
  cleanupfailed:
  SetErrorLevel 1
  Abort "Не удалось удалить фильтры WFP NEXUS. Повторите удаление."
  cleanupdone:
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
