#!/bin/bash
# 新しい版を GitHub の Releases に公開する。例: ./scripts/release.sh 1.0.1
set -euo pipefail
cd "$(dirname "$0")/.."
v=${1:-}
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "版を 1.0.1 のように指定する" >&2; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "commit していない変更がある" >&2; exit 1; }
# 別のアカウントで公開しないよう、リポジトリの持ち主と、いまの gh の利用者を比べる。
owner=$(git remote get-url origin | sed -E 's#.*github\.com[:/]([^/]+)/.*#\1#')
me=$(gh api user --jq .login)
[ "$owner" = "$me" ] || { echo "gh の利用者が $me で、リポジトリの持ち主 $owner と違う" >&2; exit 1; }

mise exec go@1.27.3 -- go test ./...
# 版を問い合わせて描く札は、公開のあともしばらく古い絵が残るので、README に版を直接書く。
sed -i '' -E "s#badge/release-v[0-9.]+-#badge/release-v$v-#" README*.md
git diff --quiet || git commit -qam "docs: README の版を $v にする"
VERSION=$v ./scripts/build.sh
(cd dist && shasum -a 256 LocalDesk-mac.zip LocalDesk-windows.zip > SHA256SUMS)
git push origin HEAD:main
gh release create "v$v" dist/LocalDesk-mac.zip dist/LocalDesk-windows.zip dist/SHA256SUMS --target "$(git rev-parse HEAD)" --title "LocalDesk $v" --generate-notes
