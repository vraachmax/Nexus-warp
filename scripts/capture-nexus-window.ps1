#Requires -Version 5.1
<#
Capture actual on-screen NEXUS desktop window, six sections, one by one.
Requires an interactive Windows session with NEXUS-Connect.exe already open.
Screenshots are real screen captures, NOT synthetic mockups.
WARNING: Hide VPN links, tokens, IP addresses, project names and keys first.
#>
[CmdletBinding()]
param([string]$OutputDirectory = '')
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
Add-Type -AssemblyName System.Drawing
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class NexusWindowCapture {
  [StructLayout(LayoutKind.Sequential)]
  public struct Rect { public int Left,Top,Right,Bottom; }
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hwnd,out Rect rect);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hwnd);
}
'@
if(-not $OutputDirectory){
  $repo=(Resolve-Path (Join-Path $PSScriptRoot '..')).Path
  $OutputDirectory=Join-Path $repo 'release\ui-screenshots'
}
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$pages=@(
  @{name='01-home';view='Главная'},
  @{name='02-vpn';view='VPN'},
  @{name='03-ai';view='AI-пространство'},
  @{name='04-shield';view='Shield'},
  @{name='05-diagnostics';view='Диагностика'},
  @{name='06-settings';view='Настройки'}
)
foreach($page in $pages){
  $windows=@(Get-Process -Name 'NEXUS-Connect' -ErrorAction SilentlyContinue |
    Where-Object { $_.MainWindowHandle -ne [IntPtr]::Zero })
  if($windows.Count -eq 0){throw 'NEXUS window not found. Launch NEXUS-Connect.exe first.'}
  $win=$windows[0]
  Write-Host ("Open tab: "+$page.view) -ForegroundColor Cyan
  Write-Warning 'Before capture hide sensitive VPN links, credentials and real IP addresses.'
  Read-Host 'Switch to that tab in NEXUS, then press ENTER'
  [void][NexusWindowCapture]::SetForegroundWindow($win.MainWindowHandle)
  Start-Sleep -Milliseconds 650
  $r=New-Object NexusWindowCapture+Rect
  if(-not [NexusWindowCapture]::GetWindowRect($win.MainWindowHandle,[ref]$r)){
    throw 'Cannot read NEXUS window bounds'
  }
  $width=$r.Right-$r.Left; $height=$r.Bottom-$r.Top
  if($width -lt 600 -or $height -lt 350){throw 'NEXUS window is minimized or too small'}
  $bitmap=[System.Drawing.Bitmap]::new($width,$height)
  $graphics=[System.Drawing.Graphics]::FromImage($bitmap)
  try {
    $graphics.CopyFromScreen($r.Left,$r.Top,0,0,$bitmap.Size)
    $dest=Join-Path $OutputDirectory ($page.name+'.png')
    $bitmap.Save($dest,[System.Drawing.Imaging.ImageFormat]::Png)
    Write-Host "Saved: $dest" -ForegroundColor Green
  } finally {
    $graphics.Dispose()
    $bitmap.Dispose()
  }
}
Write-Host 'Six images captured. Review every image before publishing; this tool does not redact sensitive data.' -ForegroundColor Yellow
