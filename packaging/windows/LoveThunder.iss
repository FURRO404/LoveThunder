; Inno Setup script. Build dist\LoveThunder.exe first (scripts/build.sh), then:
;   iscc /DAppVersion=0.1.0 packaging\windows\LoveThunder.iss
#ifndef AppVersion
  #define AppVersion "0.1.0"
#endif

[Setup]
AppId={{6F1C8E52-3B7A-4C51-9E0D-5A2B7F4C9D11}
AppName=Love Thunder
AppVersion={#AppVersion}
AppPublisher=Love Thunder contributors
AppPublisherURL=https://github.com/FURRO404/LoveThunder
AppSupportURL=https://github.com/FURRO404/LoveThunder/issues
AppUpdatesURL=https://github.com/FURRO404/LoveThunder/releases
DefaultDirName={autopf}\Love Thunder
DefaultGroupName=Love Thunder
PrivilegesRequired=lowest
OutputDir=..\..\dist
OutputBaseFilename=LoveThunder-Setup-{#AppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
SetupIconFile=LoveThunder.ico
UninstallDisplayIcon={app}\LoveThunder.ico
DisableProgramGroupPage=yes

[Tasks]
Name: "autostart"; Description: "Start Love Thunder in the background when I log in"; GroupDescription: "Startup:"
Name: "desktopicon"; Description: "Desktop shortcut"; GroupDescription: "Shortcuts:"; Flags: unchecked

[Files]
Source: "..\..\dist\LoveThunder.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\dist\LoveThunder-console.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "LoveThunder.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\README.md"; DestDir: "{app}"

[Icons]
; LoveThunder.exe is a GUI build (no console window). It starts the tray app; when one
; already runs, it opens that copy's panel.
Name: "{group}\Love Thunder"; Filename: "{app}\LoveThunder.exe"; Parameters: "-open"; IconFilename: "{app}\LoveThunder.ico"; Comment: "War Thunder events to Lovense toys"
Name: "{group}\Love Thunder (console, for debugging)"; Filename: "{app}\LoveThunder-console.exe"; Parameters: "-open"; IconFilename: "{app}\LoveThunder.ico"
Name: "{group}\Uninstall Love Thunder"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Love Thunder"; Filename: "{app}\LoveThunder.exe"; Parameters: "-open"; IconFilename: "{app}\LoveThunder.ico"; Tasks: desktopicon

[Registry]
; same HKCU Run value the in-app "Start at login" toggle uses
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "LoveThunder"; ValueData: """{app}\LoveThunder.exe"""; Flags: uninsdeletevalue; Tasks: autostart
; remove the value on uninstall even when it was turned on from the app
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "LoveThunder"; Flags: uninsdeletevalue dontcreatekey

[Run]
Filename: "{app}\LoveThunder.exe"; Parameters: "-open"; Description: "Start Love Thunder now"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; ask the running copy to stop the toy and exit (POST /api/quit with the panel's header check)
Filename: "{app}\LoveThunder-console.exe"; Parameters: "-quit"; Flags: runhidden waituntilterminated; RunOnceId: "QuitLT"
; fallback: anything still running after that is ended hard
Filename: "taskkill"; Parameters: "/IM LoveThunder.exe /F"; Flags: runhidden waituntilterminated; RunOnceId: "KillLT"
Filename: "taskkill"; Parameters: "/IM LoveThunder-console.exe /F"; Flags: runhidden waituntilterminated; RunOnceId: "KillLTConsole"
