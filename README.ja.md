<div align="center">

<img src="assets/icon.png" width="128" alt="LocalDesk">

<h1>LocalDesk</h1>

<p><b>写真もファイルも、iPhone と PC ですぐ共有</b></p>

<p>同じ Wi-Fi の Mac、Windows、iPhone で直接やり取りし、ケーブルもクラウドもアカウントも不要</p>

<p>
<a href="https://github.com/akikisai/localdesk/releases/latest"><img src="https://img.shields.io/badge/release-v1.3.2-2f5fa8" alt="release"></a>
<img src="https://img.shields.io/badge/macOS-12%2B-2c3a55" alt="macOS 12+">
<img src="https://img.shields.io/badge/Windows-10%2B-2c3a55" alt="Windows 10+">
<img src="https://img.shields.io/badge/iPhone-Safari%20%7C%20Chrome-2c3a55" alt="iPhone: Safari, Chrome">
<img src="https://img.shields.io/badge/Go-1.27-4f86d9" alt="Go 1.27">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-4f86d9" alt="MIT License"></a>
</p>

<p><a href="README.md">简体中文</a> | <a href="README.en.md">English</a> | <b>日本語</b></p>

</div>

![PC と iPhone で同じ場所を共有している LocalDesk の画面](docs/images/hero-ja.webp)

## できること

- 写真と動画: iPhone で選んでまとめて送り、PC の写真も iPhone の「写真」にまとめて保存する
- PC どうしの同期: 1 台のフォルダに入れたファイルが、ほかの PC にも自動で届く
- 書類の閲覧: PDF、Word、Excel などを、iPhone でもその場で開く
- メモの編集: txt と md をタブで開いて書くと、ほかのデバイスにも届く
- Finder と同じ操作: ドラッグ、右クリック、⌘C と ⌘V、デスクトップへのドラッグが使える

<table>
<tr>
<td align="center" width="33%"><img src="docs/images/phone-select-ja.webp" width="250" alt="まとめて保存"></td>
<td align="center" width="33%"><img src="docs/images/phone-pdf-ja.webp" width="250" alt="書類をその場で見る"></td>
<td align="center" width="33%"><img src="docs/images/phone-home-ja.webp" width="250" alt="どこから来たかが分かる"></td>
</tr>
<tr>
<td align="center" valign="top"><b>まとめて保存</b><br>選んだ写真を「写真」に入れる</td>
<td align="center" valign="top"><b>書類をその場で見る</b><br>PDF や Excel もすぐ開く</td>
<td align="center" valign="top"><b>どこから来たかが分かる</b><br>追加したデバイスの名前が出る</td>
</tr>
</table>

![メモをタブで開いた画面](docs/images/editor-ja.webp)

## インストール

Mac のターミナルで実行する。

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows の PowerShell かコマンドプロンプトで実行する。

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

アプリがインストールされ、起動する。
iPhone にアプリは不要だ。PC の画面に出る QR コードをカメラで読み、通信を暗号化するための証明書だけをインストールする。

1. 起動した PC で、名前と保存するフォルダを決める
2. 1 台目の PC では「新しい Desk を作る」、2 台目からは「すでにある Desk に参加する」を選ぶ
3. 両方の画面に同じ番号が出ることを確かめ、両方で「番号は同じです」を押す
4. iPhone は「デバイスを追加」に出る QR コードから加わる

Desk は、つないだデバイスで共有する場所を指す。親になる PC は無く、どの PC から操作しても同じ結果になる。
初めて開いたときは吹き出しの案内が出て、あとから「使い方」でもう一度見られる。

手順の詳細は [使い方](docs/guide.ja.md) にある。

## 更新

新しいバージョンが出ると画面の上に通知が出るので、「更新」を押す。
LocalDesk が数秒で開き直し、ファイルとデバイスの登録はそのまま残る。「設定」の「更新を確認」からも更新できる。

1.1.0 までのバージョンにはこのボタンが無いので、コマンドで更新する。ボタンで更新できなかったときも、同じコマンドを使う。

Mac のターミナルで実行する。

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows の PowerShell かコマンドプロンプトで実行する。

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

更新は PC ごとに行う。iPhone での操作は不要だ。

## アンインストール

Mac のターミナルで実行する。

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.sh | bash
```

Windows の PowerShell かコマンドプロンプトで実行する。

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.ps1 | iex"
```

アプリ、設定、デバイスの登録を消し、共有フォルダの中のファイルは残す。
iPhone に証明書をインストールしていた場合は、「設定」の「一般」から「VPN とデバイス管理」を開き、「LocalDesk」を削除する。

## 仕組み

PC にはアプリをインストールし、iPhone はブラウザーで `https://localdesk.local` を開く。
ファイルの実体は各 PC の普通のフォルダにあり、アプリを消しても残る。

![iPhone、Mac、Windows が同じ Wi-Fi の中でつながる図](docs/images/flow-ja.webp)

## 仕様

![ファイルを入れたとき、別々に変えたとき、削除したときの扱い](docs/images/rules-ja.webp)

| 項目 | 内容 |
|---|---|
| PC | macOS 12 以降（Intel、Apple シリコン）、Windows 10 以降 |
| スマホ | iPhone（登録は Safari、そのあとは Chrome でも使える） |
| 保存先 | 書類の中の `LocalDesk`。別のフォルダにも変えられる |
| 通信 | 同じ Wi-Fi の中だけで、HTTPS で暗号化する |
| 更新の確認 | GitHub に最新のバージョンを問い合わせる。ファイルやデバイスの情報は送らず、設定で止められる |
| 登録 | PC に出る確認コードを入力したデバイスだけが使える |
| 閲覧できる書類 | PDF は Mac か Windows、Word、Excel、PowerPoint、Pages、Numbers、Keynote は Mac が起動しているときに開ける |
| 同期する時間 | 両方の PC が起動している間 |
| ゴミ箱 | 7 日間、どのデバイスからでも復元できる |
| 同じ名前のファイル | 両方残す、置き換える、スキップから選ぶ。置き換えた元のファイルもゴミ箱に残る |
| 画面の言語 | 日本語、英語、中国語（簡体字）。デバイスの言語に合わせ、設定でも変えられる |

Windows 版は、実機での動作を確認している途中である。

## 知っておくこと

- 開発者の登録をしていないので、[Releases](https://github.com/akikisai/localdesk/releases) の zip をブラウザーでダウンロードして開くと警告が出る
    - Mac は「システム設定」の「プライバシーとセキュリティ」で「このまま開く」を押す
    - Windows は「詳細情報」から「実行」を選ぶ
- 会社の PC では、個人のアプリをインストールしてよいかを先に確かめる

## 開発

Go の標準ライブラリと、Mac のウインドウだけ Swift で作っている。
[mise](https://mise.jdx.dev/) と Xcode のコマンドラインツールを使い、次のコマンドで `dist/` に配布物ができる。

```bash
./scripts/build.sh
```

フォルダの構成は次のとおり。

```text
cmd/localdesk/      本体の起動
internal/           ファイル名、QR コード、証明書、OS ごとの違いなど、役割ごとのパッケージ
    store/          共有フォルダの中身と記録、結合、ゴミ箱
    server/         PC どうしの同期と、画面や iPhone に見せる HTTP
web/                画面（HTML、CSS、JavaScript）と 3 言語の文
packaging/mac/      Mac のウインドウ（Swift）とアプリの情報
assets/             アプリのアイコン
scripts/            組み立てと公開
docs/               使い方と画像
```

テストは次のコマンドで実行する。

```bash
mise exec go@1.27.3 -- go test -race ./...
```

新しいバージョンは、commit したあとで番号を指定して公開する。

```bash
./scripts/release.sh 1.2.0
```

## ライセンス

[MIT ライセンス](LICENSE)で公開している。
著作権の表示とライセンスの文を残せば、誰でも自由に使い、直し、配れる。
