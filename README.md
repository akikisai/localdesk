## LocalDesk

同じ Wi-Fi にいる Mac、Windows、iPhone で、1 つのフォルダを共有するアプリである。
PC では「LocalDesk」という普通のフォルダの中身が自動で揃い、iPhone はブラウザーからその中身を出し入れする。
クラウドは通らない。

## PC に入れる

Mac は、ターミナルで次のコマンドを流す。
Intel と Apple シリコンの両方に対応し、macOS 12 以降で動く。

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows は、PowerShell かコマンドプロンプトで次のコマンドを流す。

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

どちらもアプリを入れて起動するところまで進み、同じコマンドをもう一度流すと最新版に更新される。
置き場所は、Mac が「アプリケーション」、Windows が `%LocalAppData%\Programs\LocalDesk` である。

1. 起動したら、PC の名前と保存するフォルダを決める
    - 初期値は、書類（Windows はドキュメント）の中の `LocalDesk`
    - 書類が iCloud や OneDrive と同期しているときは、ホームの直下の `LocalDesk`
2. 受信接続やローカルネットワークの許可を求められたら許可する

Apple と Microsoft に開発者の登録をしていないので、[Releases](https://github.com/akikisai/localdesk/releases) の zip をブラウザーで落として開くと警告が出る。

- Mac: 「システム設定」の「プライバシーとセキュリティ」で「このまま開く」を押す
- Windows: 「詳細情報」を押し、「実行」を選ぶ

会社の PC では、私物のアプリを入れてよいかを先に確かめる。

## PC どうしをつなぐ

1. 両方の PC でアプリを起動する
2. どちらかの PC で「デバイスを追加」の「PC」を開き、相手の「接続」を押す
3. 両方の画面の番号が同じことを確かめ、両方で一致を確認するボタンを押す

3 台目は、どれか 1 台とつなぐだけで全体に加わる。
両方の PC に登録済みの端末があるとつなげないので、残さない方の設定で「接続をリセット」を押す。

## iPhone をつなぐ

iPhone の証明書は、つないだ PC すべてで共通に使える。

1. PC で「デバイスを追加」を開き、QR コードを iPhone のカメラで読み、Safari で開く
    - Chrome などでは証明書を入れられない
2. 出てくる手順どおりに証明書を入れ、信頼する設定にする
3. LocalDesk を開き、PC に出ている番号を入力する
4. 開いたページをブックマークかホーム画面に追加する

次からは `https://localdesk.local` を開くだけでよい。
起動している PC のどれかが自動で応答する。

同じ iPhone の Safari と Chrome は、どちらで登録しても 1 台にまとまる。
iOS は端末名をブラウザーに教えないので、初めての登録では「iPhone」が入る。
名前は PC の設定の「登録済みのデバイス」から変えられる。

## PC での操作

Finder と同じ感覚で使える。

| したいこと | 操作 |
|---|---|
| 選ぶ | クリック |
| まとめて選ぶ | 余白からドラッグ、または Shift や ⌘（Windows は Ctrl）を押しながらクリック |
| 開く | ダブルクリック |
| プレビュー | 選んで Space |
| 名前を変える | 選んで return（Windows は F2） |
| フォルダ、txt、md を作る | 余白を右クリック |
| フォルダに移す | フォルダの上までドラッグ |
| デスクトップやほかのアプリに渡す | そのまま外へドラッグ（元のファイルは残る） |
| コピーと貼り付け | ⌘C と ⌘V（Windows は Ctrl）。Finder やエクスプローラーとの間でも使える |
| 前の場所に戻る | ⌘[（Windows は Alt + ←） |
| 削除する | 選んで ⌘ + delete（Windows は Delete） |

Windows で複数のファイルをまとめて外へドラッグすると、zip になる。
ばらばらのまま渡したいときは、コピーして貼り付ける。

## 文章の編集

txt や md などの文章は、タブで開いてその場で編集できる。
入力をやめると自動で保存され、ほかのデバイスにも届く。

- タブの横の「+」で、新しいメモがすぐ開く
- md は「編集」と「プレビュー」を切り替えられる
- 「全文をコピー」で、ほかのアプリに貼り付けられる
- 2 台で同時に編集したときは上書きせず、最新の内容を読み込むか、別名で保存するかを選べる
- 古い Windows の形式（Shift_JIS）の文章は、閲覧だけできる

## 書類のプレビュー

PDF、Word、Excel、PowerPoint、Pages、Numbers、Keynote は、iPhone でも PC でも、開くとその場で中身が見える。
2 本の指か、右下の「+」と「−」で拡大できる。

- PC がページの画像や HTML に変えて送るので、iPhone にアプリは要らない
- PDF は Mac と Windows のどちらの PC でも変換する
- PDF のほかは Mac だけが変換できるので、同じファイルを持つ Mac の起動が必要
- パスワード付きの PDF は表示できない

## ゴミ箱

ゴミ箱は LocalDesk 専用で、Mac や Windows のゴミ箱とは別にある。
一覧は全デバイスで共通で、7 日以内ならどのデバイスからでも復元できる。

## 知っておくこと

- 閉じ方: Mac は窓を閉じても動き続け、終了すると止まる。Windows は窓を閉じると止まる
- 削除: すべての PC から消え、7 日間はゴミ箱に残る
    - Finder や Explorer で直接消したときは、その PC では OS のゴミ箱に入る
- 同期: 両方の PC が起動している間だけ進む
- 別々に変えたファイル: 片方を「（PC の名前）の版」という名前で残す
- 共有しないもの: 名前がドットで始まるファイルと、ダウンロード途中のファイル
- iPhone からの送信: 送り終わるまで Safari を開いたままにする

## つながらないとき

- 同じ Wi-Fi にいるかを確かめる。来客用の Wi-Fi は端末どうしの通信を止めていることがある
- ファイアウォールで LocalDesk の受信を許可しているかを確かめる
- PC が一覧に出ないときは、相手のアドレスを入力する
- `localdesk.local` が開けないときは、QR コードから開く

## 作り直す

[mise](https://mise.jdx.dev/) と Xcode のコマンドラインツールを使う。

```bash
./build.sh
```

テストは次のコマンドで流す。

```bash
mise exec go@1.27.3 -- go test -race ./...
```

新しい版を公開するときは、commit したあとで版を指定して流す。

```bash
./release.sh 1.0.1
```

設定とログの場所は次のとおり。

- Mac: `~/Library/Application Support/LocalDesk`
- Windows: `%AppData%\LocalDesk`
