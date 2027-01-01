# LocalDesk を Windows から削除する。共有フォルダの中のファイルは残す。
#   powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.ps1 | iex"
& {
  $ErrorActionPreference = 'Stop'
  $dir = Join-Path $env:LOCALAPPDATA 'Programs\LocalDesk'
  $exe = Join-Path $dir 'LocalDesk.exe'
  $settings = Join-Path $env:APPDATA 'LocalDesk'
  $window = Join-Path $env:LOCALAPPDATA 'LocalDesk'
  # 残したフォルダの場所を伝えるため、設定を消す前に読んでおく。
  $folder = $null
  try { $folder = (Get-Content (Join-Path $settings 'config.json') -Raw -Encoding UTF8 | ConvertFrom-Json).workspace } catch { }

  Get-Process LocalDesk -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } | ForEach-Object { $_.Kill(); $_.WaitForExit() }
  # 窓だけが残らないよう、LocalDesk の画面を映している Edge と WebView2 も閉じる。普段の Edge は閉じない。
  Get-CimInstance Win32_Process -Filter "Name='msedge.exe' OR Name='msedgewebview2.exe'" | Where-Object { $_.CommandLine -and ($_.CommandLine.Contains("$window\window") -or $_.CommandLine.Contains("$window\webview")) } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
  Start-Sleep -Milliseconds 500

  $links = 'Programs', 'Desktop' | ForEach-Object { Join-Path ([Environment]::GetFolderPath($_)) 'LocalDesk.lnk' }
  $targets = @(@($dir, $settings, $window) + $links | Where-Object { Test-Path -LiteralPath $_ })
  if (-not $targets) { Write-Host 'LocalDesk は入っていません'; return }
  $targets | ForEach-Object { Remove-Item -LiteralPath $_ -Recurse -Force }
  Write-Host 'LocalDesk を削除しました'
  if ($folder -and (Test-Path -LiteralPath $folder)) { Write-Host "共有フォルダは残しています: $folder" }
}
