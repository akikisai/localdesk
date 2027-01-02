<div align="center">

<img src="assets/icon.png" width="128" alt="LocalDesk">

<h1>LocalDesk</h1>

<p><b>Share photos and files across your iPhone, Mac and Windows PC</b></p>

<p>Works over your own Wi-Fi, with no cable, no cloud and no account</p>

<p>
<a href="https://github.com/akikisai/localdesk/releases/latest"><img src="https://img.shields.io/badge/release-v1.3.2-2f5fa8" alt="release"></a>
<img src="https://img.shields.io/badge/macOS-12%2B-2c3a55" alt="macOS 12+">
<img src="https://img.shields.io/badge/Windows-10%2B-2c3a55" alt="Windows 10+">
<img src="https://img.shields.io/badge/iPhone-Safari%20%7C%20Chrome-2c3a55" alt="iPhone: Safari, Chrome">
<img src="https://img.shields.io/badge/Go-1.27-4f86d9" alt="Go 1.27">
<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-4f86d9" alt="MIT License"></a>
</p>

<p><a href="README.md">简体中文</a> | <b>English</b> | <a href="README.ja.md">日本語</a></p>

</div>

![LocalDesk on a computer and an iPhone sharing one space](docs/images/hero-en.webp)

## What you can do

- Photos and videos: send a batch from your iPhone, or save a batch from your computer into the iPhone Photos app
- Sync between computers: drop a file into the folder on one computer and it shows up on the others
- Documents: open PDF, Word, Excel and more right on the iPhone
- Notes: edit txt and md files in tabs, and the changes reach your other devices
- Works like Finder: drag, right-click, copy and paste, or drag a file out to the desktop

<table>
<tr>
<td align="center" width="33%"><img src="docs/images/phone-select-en.webp" width="250" alt="Save in one go"></td>
<td align="center" width="33%"><img src="docs/images/phone-pdf-en.webp" width="250" alt="Read documents"></td>
<td align="center" width="33%"><img src="docs/images/phone-home-en.webp" width="250" alt="See where it came from"></td>
</tr>
<tr>
<td align="center" valign="top"><b>Save in one go</b><br>Put the selected photos into the Photos app</td>
<td align="center" valign="top"><b>Read documents</b><br>Open PDF or Excel files without another app</td>
<td align="center" valign="top"><b>See where it came from</b><br>Every file shows the device that added it</td>
</tr>
</table>

![A note open in a tab](docs/images/editor-en.webp)

## Install

Mac, in Terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows, in PowerShell or Command Prompt:

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

This installs the app and starts it.
The iPhone needs no app. Scan the QR code shown on your computer and add the certificate that encrypts the connection.

1. On the computer, choose a name and a folder
2. On the first computer, choose "Create a new Desk". On the next ones, choose "Join an existing Desk"
3. Check that both screens show the same number, then click "Numbers match" on both
4. For an iPhone, click "Add device" and scan the QR code

A Desk is the space your connected devices share. No computer is in charge, so you can start from any of them.
A short tour points out each part of the screen the first time. Open it again from "Help".

See the [guide](docs/guide.en.md) for the full steps.

## Update

When a new version is out, a notice appears at the top of the window. Click "Update".
LocalDesk reopens in a few seconds and keeps your files and linked devices. You can also use "Check for updates" in Settings.

Versions up to 1.1.0 do not have this button, so update them with the command. Use the same command if the button does not work.

Mac, in Terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/install.sh | bash
```

Windows, in PowerShell or Command Prompt:

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/install.ps1 | iex"
```

Update each computer separately. There is nothing to do on the iPhone.

## Uninstall

Mac, in Terminal:

```bash
curl -fsSL https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.sh | bash
```

Windows, in PowerShell or Command Prompt:

```powershell
powershell -c "irm https://raw.githubusercontent.com/akikisai/localdesk/main/uninstall.ps1 | iex"
```

This removes the app, its settings and the list of linked devices. The files in your shared folder stay.
If you added the certificate to an iPhone, remove "LocalDesk" under Settings, General, VPN & Device Management.

## How it works

Computers run the app. The iPhone opens `https://localdesk.local` in a browser.
Your files live in a normal folder on each computer and stay there even if you remove the app.

![iPhone, Mac and Windows linked inside the same Wi-Fi](docs/images/flow-en.webp)

## Specifications

![What happens when a file is added, changed on two computers, or deleted](docs/images/rules-en.webp)

| Item | Details |
|---|---|
| Computers | macOS 12 or later (Intel and Apple silicon), Windows 10 or later |
| Phones | iPhone (link it in Safari, then use Safari or Chrome) |
| Folder | `LocalDesk` inside Documents. You can pick another folder |
| Network | Stays inside your Wi-Fi, encrypted with HTTPS |
| Update check | Asks GitHub for the latest version. Sends nothing about your files or devices, and can be turned off in Settings |
| Access | Only devices that entered the code shown on your computer |
| Document preview | PDF needs a Mac or Windows PC running. Word, Excel, PowerPoint, Pages, Numbers and Keynote need a Mac running |
| Sync | Runs while both computers are on |
| Trash | Files can be restored from any device for 7 days |
| Same file name | Choose to keep both, replace or skip. A replaced file stays in Trash |
| App language | Japanese, English, Simplified Chinese. Follows the device, and can be changed in Settings |

The Windows version is still being tested on real hardware.

## Good to know

- The app is not registered with Apple or Microsoft, so you will see a warning if you download the zip from [Releases](https://github.com/akikisai/localdesk/releases) in a browser
    - Mac: open System Settings, go to Privacy & Security, and click Open Anyway
    - Windows: click More info, then Run anyway
- On a work computer, check first that you are allowed to install personal apps

## Development

LocalDesk is written in Go with the standard library only, plus a small Swift window on the Mac.
You need [mise](https://mise.jdx.dev/) and the Xcode command line tools. This builds everything into `dist/`:

```bash
./scripts/build.sh
```

The repository is laid out like this:

```text
cmd/localdesk/      starts the app
internal/           one package per job: file names, QR codes, certificates, OS differences and so on
    store/          contents and records of the shared folder, merging, Trash
    server/         sync between computers, and the HTTP served to the screen and the iPhone
web/                the screens (HTML, CSS, JavaScript) in three languages
packaging/mac/      the Mac window (Swift) and app details
assets/             app icon
scripts/            build and release
docs/               guides and pictures
```

Run the tests:

```bash
mise exec go@1.27.3 -- go test -race ./...
```

Publish a new version after committing:

```bash
./scripts/release.sh 1.2.0
```

## License

LocalDesk is released under the [MIT License](LICENSE).
Anyone may use, modify and share it, as long as the copyright notice and the license text are kept.
