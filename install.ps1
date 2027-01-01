# LocalDesk を Windows に入れる。もう一度流すと最新版に更新する。
#   powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  $url = if ($env:LOCALDESK_URL) { $env:LOCALDESK_URL } else { 'https://github.com/akikisai/localdesk/releases/latest/download' }
  $dir = Join-Path $env:LOCALAPPDATA 'Programs\LocalDesk'
  $exe = Join-Path $dir 'LocalDesk.exe'
  $zip = 'LocalDesk-windows.zip'
  $work = Join-Path ([IO.Path]::GetTempPath()) ('localdesk-' + [Guid]::NewGuid())
  New-Item -ItemType Directory -Path $work | Out-Null
  try {
    Write-Host 'LocalDesk をダウンロードしています'
    Invoke-WebRequest -UseBasicParsing "$url/$zip" -OutFile "$work\$zip"
    Invoke-WebRequest -UseBasicParsing "$url/SHA256SUMS" -OutFile "$work\SHA256SUMS"
    $want = (Get-Content "$work\SHA256SUMS" | Where-Object { $_ -like "*$zip" }) -split '\s+' | Select-Object -First 1
    if (-not $want -or (Get-FileHash "$work\$zip" -Algorithm SHA256).Hash -ne $want) {
      throw 'ダウンロードしたファイルが壊れています。もう一度お試しください。'
    }
    Expand-Archive "$work\$zip" "$work\app"

    # 起動中なら終了してから入れ替える。
    Get-Process LocalDesk -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } | ForEach-Object { $_.Kill(); $_.WaitForExit() }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    Copy-Item "$work\app\LocalDesk.exe" $exe -Force

    $shell = New-Object -ComObject WScript.Shell
    foreach ($place in 'Programs', 'Desktop') {
      $link = $shell.CreateShortcut((Join-Path ([Environment]::GetFolderPath($place)) 'LocalDesk.lnk'))
      $link.TargetPath = $exe
      $link.WorkingDirectory = $dir
      $link.Save()
    }
    Start-Process $exe
    Write-Host "LocalDesk を $dir に入れて起動しました"
    Write-Host 'ネットワークの許可を求められたら、「アクセスを許可する」を押してください'
  } finally {
    Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
  }
}
