#!/bin/bash
# LocalDesk を Mac から削除する。共有フォルダの中のファイルは残す。
#   curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.sh | bash
set -euo pipefail

main() {
  [ "$(uname)" = Darwin ] || { echo "このコマンドは Mac 用です。Windows では uninstall.ps1 を使ってください。" >&2; exit 1; }
  local lib="$HOME/Library" id=local.localdesk.app found= app folder p
  local home="$lib/Application Support/LocalDesk"
  # 残したフォルダの場所を伝えるため、設定を消す前に読んでおく。
  folder=$(plutil -extract workspace raw -o - "$home/config.json" 2>/dev/null || true)

  for app in "${LOCALDESK_DIR:-/Applications}/LocalDesk.app" "$HOME/Applications/LocalDesk.app"; do
    [ -d "$app" ] || continue
    found=1
    if pkill -f "$app/Contents/MacOS/window"; then
      for _ in $(seq 20); do pgrep -f "$app/Contents/MacOS/" >/dev/null || break; sleep 0.3; done
    fi
    rm -rf "$app"
  done
  for p in "$home" "$lib/WebKit/$id" "$lib/Caches/$id" "$lib/HTTPStorages/$id" "$lib/Saved Application State/$id.savedState" "$lib/Preferences/$id.plist"; do
    [ -e "$p" ] || continue
    found=1
    rm -rf "$p"
  done

  [ -n "$found" ] || { echo "LocalDesk は入っていません"; return; }
  echo "LocalDesk を削除しました"
  if [ -n "$folder" ] && [ -d "$folder" ]; then echo "共有フォルダは残しています: $folder"; fi
}

# 途中で切れたスクリプトを実行しないよう、最後まで読んでから始める。
main "$@"
