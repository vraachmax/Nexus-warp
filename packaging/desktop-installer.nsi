Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
Name "NEXUS Desktop"
OutFile "NEXUS-Desktop-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\Nexus Desktop"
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
  SetOutPath "$INSTDIR"
  SetOverwrite on
  File /r "bundle\*"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\Nexus Desktop"
  FileOpen $0 "$INSTDIR\Open.cmd" w
  FileWrite $0 '@set "NEXUS_APP=%~dp0NEXUS-Connect.exe"$\r$\n'
  FileWrite $0 '@powershell.exe -NoProfile -WindowStyle Hidden -Command "Start-Process -Verb RunAs -FilePath $$env:NEXUS_APP"$\r$\n'
  FileClose $0
  CreateShortcut "$SMPROGRAMS\Nexus Desktop\Nexus Desktop.lnk" "$INSTDIR\Open.cmd" "" "$INSTDIR\NEXUS-Connect.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusDesktop" "DisplayName" "NEXUS Desktop"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusDesktop" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
  SetShellVarContext all
  Delete "$SMPROGRAMS\Nexus Desktop\Nexus Desktop.lnk"
  RMDir "$SMPROGRAMS\Nexus Desktop"
  Delete "$INSTDIR\NEXUS-Connect.exe"
  Delete "$INSTDIR\Open.cmd"
  Delete "$INSTDIR\mihomo.exe"
  Delete "$INSTDIR\NexusSetup.iso"
  Delete "$INSTDIR\README_RU.md"
  Delete "$INSTDIR\licenses\mihomo-source.zip"
  Delete "$INSTDIR\licenses\mihomo-LICENSE"
  Delete "$INSTDIR\licenses\WebView2-LICENSE.txt"
  Delete "$INSTDIR\licenses\THIRD_PARTY_NOTICES.txt"
  RMDir "$INSTDIR\licenses"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusDesktop"
SectionEnd
