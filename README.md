<div align="center">

<img src="assets/icon.png" width="128" alt="LocalDesk">

<h1>LocalDesk</h1>

<p><b>照片和文件，iPhone 和电脑轻松共享</b></p>

<p>同一个 Wi-Fi 下的 Mac、Windows 和 iPhone 直接互传，不用数据线和云盘，也不用注册账号</p>

<p>
<a href="https://github.com/akikisai/localdesk/releases/latest"><img src="https://img.shields.io/badge/release-v1.3.3-2f5fa8" alt="release"></a>
<img src="https://img.shields.io/badge/macOS-12%2B-2c3a55" alt="macOS 12+">
<img src="https://img.shields.io/badge/Windows-10%2B-2c3a55" alt="Windows 10+">
<img src="https://img.shields.io/badge/iPhone-Safari%20%7C%20Chrome-2c3a55" alt="iPhone: Safari, Chrome">
<img src="https://img.shields.io/badge/Go-1.27-4f86d9" alt="Go 1.27">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-4f86d9" alt="MIT License"></a>
</p>

<p><b>简体中文</b> | <a href="README.en.md">English</a> | <a href="README.ja.md">日本語</a></p>

</div>

![电脑和 iPhone 共享同一个空间的 LocalDesk 界面](docs/images/hero-zh.webp)

## 能做什么

- 照片和视频：在 iPhone 上多选后一次发送，也能把电脑里的照片批量保存到 iPhone 相册
- 电脑之间同步：文件放进一台电脑的文件夹，其他电脑会自动收到
- 查看文档：在 iPhone 上直接打开 PDF、Word、Excel 等文件
- 编辑笔记：用标签页打开 txt 和 md，写完后其他设备也会更新
- 和电脑自带的文件管理器一样操作：支持拖动、右键、复制粘贴，也能直接拖到桌面

<table>
<tr>
<td align="center" width="33%"><img src="docs/images/phone-select-zh.webp" width="250" alt="一次保存多张"></td>
<td align="center" width="33%"><img src="docs/images/phone-pdf-zh.webp" width="250" alt="直接查看文档"></td>
<td align="center" width="33%"><img src="docs/images/phone-home-zh.webp" width="250" alt="知道文件从哪来"></td>
</tr>
<tr>
<td align="center" valign="top"><b>一次保存多张</b><br>把选中的照片保存到手机相册</td>
<td align="center" valign="top"><b>直接查看文档</b><br>直接打开 PDF 和 Excel</td>
<td align="center" valign="top"><b>知道文件从哪来</b><br>每个文件都显示是哪台设备添加的</td>
</tr>
</table>

![用标签页打开笔记的界面](docs/images/editor-zh.webp)

## 安装

Mac 在“终端”里运行：

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows 在 PowerShell 或命令提示符里运行：

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

运行后会自动安装并启动。
iPhone 不需要安装 App，用相机扫描电脑上显示的二维码，再添加用于加密通信的证书即可。

1. 在电脑上设置名称和保存文件夹
2. 第一台电脑选择“新建 Desk”，之后的电脑选择“加入已有的 Desk”
3. 确认两边屏幕上的数字相同，然后在两边都点击“数字相同”
4. iPhone 通过“添加设备”显示的二维码加入

Desk 是已连接的设备共享的空间。没有主电脑之分，从哪一台操作都可以。
首次启动时会显示新手引导，之后也可以从“使用指南”再次查看。

详细步骤请看[使用说明](docs/guide.zh-CN.md)。

## 更新

有新版本时，窗口上方会出现提示，点击“更新”即可。
LocalDesk 会在几秒后重新打开，文件和已连接的设备都会保留。也可以在“设置”里点击“检查更新”。

1.1.0 及以前的版本没有这个按钮，请用命令更新。按钮更新失败时，也可以用同样的命令。

Mac 在“终端”里运行：

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows 在 PowerShell 或命令提示符里运行：

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

每台电脑需要分别更新，iPhone 不需要任何操作。

## 卸载

Mac 在“终端”里运行：

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.sh | bash
```

Windows 在 PowerShell 或命令提示符里运行：

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.ps1 | iex"
```

会删除应用、设置和已添加设备的信息，共享文件夹里的文件会保留。
如果在 iPhone 上安装过证书，请在“设置”→“通用”→“VPN 与设备管理”中删除“LocalDesk”。

## 工作方式

电脑上安装应用，iPhone 用浏览器打开 `https://localdesk.local`。
文件就放在每台电脑的普通文件夹里，删除应用后文件仍然保留。

![iPhone、Mac、Windows 在同一个 Wi-Fi 内连接的示意图](docs/images/flow-zh.webp)

## 规格

![添加文件、两台电脑分别修改、删除文件时的处理方式](docs/images/rules-zh.webp)

| 项目 | 内容 |
|---|---|
| 电脑 | macOS 12 及以上（Intel、Apple 芯片），Windows 10 及以上 |
| 手机 | iPhone（首次用 Safari 添加，之后也可以用 Chrome） |
| 保存位置 | “文稿”（Windows 为“文档”）里的 `LocalDesk`，可以改成其他文件夹 |
| 通信 | 只在同一个 Wi-Fi 内进行，用 HTTPS 加密 |
| 检查更新 | 向 GitHub 查询最新版本，不发送文件或设备的信息，可以在设置中关闭 |
| 访问权限 | 只有输入了电脑上所显示验证码的设备才能使用 |
| 文档预览 | PDF 需要 Mac 或 Windows 正在运行；Word、Excel、PowerPoint、Pages、Numbers、Keynote 需要 Mac 正在运行 |
| 同步时间 | 两台电脑都开着的时候 |
| 回收站 | 7 天内可以在任何设备上恢复 |
| 同名文件 | 可选择保留两者、替换或跳过，被替换的文件也会留在回收站 |
| 界面语言 | 日语、英语、简体中文，默认跟随设备语言，也可以在设置中更改 |

Windows 版仍在实机测试中。

## 注意事项

- 应用没有在 Apple 和 Microsoft 注册开发者，用浏览器从 [Releases](https://github.com/akikisai/localdesk/releases) 下载 zip 再打开时会出现警告
    - Mac：在“系统设置”的“隐私与安全性”里点击“仍要打开”
    - Windows：点击“更多信息”，再选择“仍要运行”
- 在公司电脑上安装前，请先确认是否允许安装个人应用

## 开发

主体用 Go 标准库编写，Mac 的窗口部分用 Swift。
需要 [mise](https://mise.jdx.dev/) 和 Xcode 命令行工具，运行下面的命令后，安装包会生成在 `dist/`。

```bash
./scripts/build.sh
```

目录结构如下。

```text
cmd/localdesk/      程序的启动
internal/           文件名的整理、二维码、证书、各系统的差异等，按功能划分的包
    store/          共享文件夹的内容与记录、合并、回收站
    server/         电脑之间的同步，以及提供给界面和 iPhone 的 HTTP
web/                网页界面（HTML、CSS、JavaScript）与三种语言的文字
packaging/mac/      Mac 窗口（Swift）和应用信息
assets/             应用图标
scripts/            生成发布文件、发布新版本
docs/               使用说明和图片
```

运行测试：

```bash
mise exec go@1.27.3 -- go test -race ./...
```

提交后，指定版本号发布新版：

```bash
./scripts/release.sh 1.2.0
```

## 许可证

本项目采用 [MIT 许可证](LICENSE)。
只要保留版权声明和许可证原文，任何人都可以自由使用、修改和分发。
