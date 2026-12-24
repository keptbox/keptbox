; The installer for Windows (ADR 0086): for one person, without an administrator, into their own programs folder.
Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
Name "KeptBox"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\KeptBox"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ManifestDPIAware true
VIProductVersion "${NUMBERS}"
VIAddVersionKey "ProductName" "KeptBox"
VIAddVersionKey "FileDescription" "KeptBox Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "AGPL-3.0"
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\KeptBox"
!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\KeptBox.exe"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
; The first is for every language not here.
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Turkish"
!insertmacro MUI_LANGUAGE "German"
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "French"
!insertmacro MUI_LANGUAGE "Italian"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "PortugueseBR"
!insertmacro MUI_LANGUAGE "Russian"
!insertmacro MUI_LANGUAGE "SimpChinese"

Section
  SetOutPath "$INSTDIR"
  ; The new one ends the one that runs, from wherever it was started, then takes its place.
  File "/oname=KeptBox.new.exe" "${PROGRAM}"
  ExecWait '"$INSTDIR\KeptBox.new.exe" quit' $0
  ClearErrors
  Delete "$INSTDIR\KeptBox.exe"
  Rename "$INSTDIR\KeptBox.new.exe" "$INSTDIR\KeptBox.exe"
  ${If} ${Errors}
    Delete "$INSTDIR\KeptBox.new.exe"
    SetErrorLevel 2
    Abort
  ${EndIf}
  File "/oname=LICENSE.txt" "${LICENSE}"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\KeptBox.lnk" "$INSTDIR\KeptBox.exe"
  CreateShortcut "$SENDTO\KeptBox.lnk" "$INSTDIR\KeptBox.exe" "send" ; Explorer's Send to, with all the files chosen (ADR 0098)
  WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "KeptBox"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\KeptBox.exe"
  WriteRegStr HKCU "${UNINSTALL}" "Publisher" "KeptBox"
  WriteRegStr HKCU "${UNINSTALL}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL}" "EstimatedSize" $0
SectionEnd

; The person's files and settings stay: only what the installer brought goes, each by its name.
Section "Uninstall"
  ExecWait '"$INSTDIR\KeptBox.exe" quit' $0
  ExecWait '"$INSTDIR\KeptBox.exe" leave' $0 ; its places and signs in File Explorer
  Delete "$INSTDIR\KeptBox.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\KeptBox.lnk"
  Delete "$SENDTO\KeptBox.lnk"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "KeptBox"
  DeleteRegKey HKCU "${UNINSTALL}"
SectionEnd
