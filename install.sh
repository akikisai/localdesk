#!/bin/bash
# LocalDesk を Mac に入れる。もう一度流すと最新版に更新する。
#   curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
set -euo pipefail

main() {
  local url=${LOCALDESK_URL:-https://github.com/akikisai/localdesk/releases/latest/download}
  local dir=${LOCALDESK_DIR:-/Applications} zip=LocalDesk-mac.zip

  [ "$(uname)" = Darwin ] || { echo "このコマンドは Mac 用です。Windows では install.ps1 を使ってください。" >&2; exit 1; }
  # 管理者でない利用者でも入れられるようにする。
  [ -w "$dir" ] || dir="$HOME/Applications"
  mkdir -p "$dir"

  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  echo "LocalDesk をダウンロードしています"
  curl -fsSL --retry 3 -o "$work/$zip" "$url/$zip"
  curl -fsSL --retry 3 -o "$work/SHA256SUMS" "$url/SHA256SUMS"
  (cd "$work" && grep " $zip\$" SHA256SUMS | shasum -a 256 -c - >/dev/null) || { echo "ダウンロードしたファイルが壊れています。もう一度お試しください。" >&2; exit 1; }
  ditto -x -k "$work/$zip" "$work"
  codesign --verify --deep "$work/LocalDesk.app"

  # 起動中なら終了してから入れ替える。
  if pkill -f '/LocalDesk\.app/Contents/MacOS/window'; then
    for _ in $(seq 20); do pgrep -f '/LocalDesk\.app/Contents/MacOS/' >/dev/null || break; sleep 0.3; done
  fi
  rm -rf "$dir/LocalDesk.app"
  ditto "$work/LocalDesk.app" "$dir/LocalDesk.app"
  open "$dir/LocalDesk.app"
  echo "LocalDesk を $dir に入れて起動しました"
  echo "受信接続の許可を求められたら、「許可」を押してください"
}

# 途中で切れたスクリプトを実行しないよう、最後まで読んでから始める。
main "$@"
