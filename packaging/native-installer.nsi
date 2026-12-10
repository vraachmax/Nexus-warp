Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
Name "NEXUS Native Preview"
Caption "Установка NEXUS"
UninstallCaption "Удаление NEXUS"
BrandingText "NEXUS Connect · Windows x64"
ManifestDPIAware true
SetFont "Segoe UI" 9
OutFile "NEXUS-Native-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\NEXUS Native"
RequestExecutionLevel admin
!ifdef NEXUS_SIGN
  !uninstfinalize 'cmd.exe /d /c nexus-sign.cmd "%1"' = 0
  !finalize 'cmd.exe /d /c nexus-sign.cmd "%1"' = 0
!endif
Var InstallComplete
!define MUI_ABORTWARNING
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "native-brand\header.bmp"
!define MUI_WELCOMEFINISHPAGE_BITMAP "native-brand\rail.bmp"
!define MUI_WELCOMEPAGE_TITLE "Установка NEXUS"
!define MUI_WELCOMEPAGE_TEXT "Мастер установит NEXUS для Windows x64.$\r$\n$\r$\nДля установки системной службы нужны права администратора."
!insertmacro MUI_PAGE_WELCOME
!define MUI_PAGE_HEADER_TEXT "Установка NEXUS"
!define MUI_PAGE_HEADER_SUBTEXT "Копирование файлов и настройка службы Windows."
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "NEXUS установлен"
!define MUI_FINISHPAGE_TEXT "NEXUS готов к запуску. Приложение также доступно в меню «Пуск» в папке NEXUS Native."
!define MUI_FINISHPAGE_BUTTON "&Готово"
!define MUI_FINISHPAGE_RUN "$INSTDIR\native\NEXUS-Desktop.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Запустить NEXUS"
!define MUI_FINISHPAGE_RUN_FUNCTION LaunchInstalledNexus
!define MUI_PAGE_CUSTOMFUNCTION_PRE RequireSuccessfulInstall
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Russian"

Function RequireSuccessfulInstall
  StrCmp $InstallComplete 1 ready
  Abort
  ready:
FunctionEnd

Function LaunchInstalledNexus
  IfSilent done
  StrCmp $InstallComplete 1 0 done
  StrCpy $InstallComplete 0
  ClearErrors
  SetOutPath "$INSTDIR"
  IfErrors unavailable
  File /oname=NexusInstallerLaunch.exe "NexusInstallerLaunch.exe"
  IfErrors remove_failed
  ClearErrors
  ExecWait '"$INSTDIR\NexusInstallerLaunch.exe"' $0
  IfErrors remove_failed
  Delete "$INSTDIR\NexusInstallerLaunch.exe"
  StrCmp $0 0 done unavailable
  remove_failed:
  Delete "$INSTDIR\NexusInstallerLaunch.exe"
  unavailable:
  MessageBox MB_OK|MB_ICONINFORMATION "Откройте NEXUS через меню «Пуск» → NEXUS Native → NEXUS."
  done:
FunctionEnd
Function .onInit
  StrCpy $INSTDIR "$PROGRAMFILES64\NEXUS Native"
FunctionEnd
Section
  SetErrorLevel 1
  SetShellVarContext all
  SetRegView 64
  IfFileExists "$INSTDIR\native\NEXUS-Connect.exe" 0 copyfiles
  StrCpy $0 1
  ExecWait '"$INSTDIR\native\NEXUS-Connect.exe" -service-action=stop' $0
  StrCmp $0 0 copyfiles
  Abort "Не удалось остановить службу NEXUS."
  copyfiles:
  ClearErrors
  CreateDirectory "$INSTDIR"
  IfErrors filesfailed
  SetOutPath "$INSTDIR"
  IfErrors filesfailed
  File /r "bundle\*"
  IfErrors filesfailed
  StrCpy $0 1
  ExecWait '"$INSTDIR\native\NEXUS-Connect.exe" -service-action=install' $0
  StrCmp $0 0 installed
  Abort "Не удалось запустить службу NEXUS."
  installed:
  StrCpy $0 1
  ExecWait '"$SYSDIR\sc.exe" failure NexusNativeController reset= 86400 actions= restart/5000/restart/15000/none/0' $0
  StrCmp $0 0 recoveryflag
  Abort "Не удалось настроить восстановление службы."
  recoveryflag:
  StrCpy $0 1
  ExecWait '"$SYSDIR\sc.exe" failureflag NexusNativeController 1' $0
  StrCmp $0 0 recoverydone
  Abort "Не удалось настроить обработку ошибок службы."
  recoverydone:
  ClearErrors
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\NEXUS Native"
  CreateShortcut "$SMPROGRAMS\NEXUS Native\NEXUS.lnk" "$INSTDIR\native\NEXUS-Desktop.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative" "DisplayName" "NEXUS Native Preview"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  IfErrors filesfailed
  StrCpy $InstallComplete 1
  SetErrorLevel 0
  Goto completed
  filesfailed:
  Abort "Не удалось записать файлы или ярлыки NEXUS."
  completed:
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
  Delete "$INSTDIR\NexusInstallerLaunch.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative"
SectionEnd
