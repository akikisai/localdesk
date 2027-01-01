## LocalDesk guide

[日本語](guide.md) | **English** | [简体中文](guide.zh-CN.md)

The app is in Japanese. Button names are given in Japanese with the meaning next to them.

## Link two PCs

1. Start the app on both PCs
2. On either PC, open "デバイスを追加" (Add device), choose "PC", and click "接続" (Connect) next to the other PC
3. Check that both screens show the same number, then confirm on both

For a third PC, link it to any one of the others and it joins the whole group.
Two PCs that both already have registered devices cannot be linked. On the one you do not want to keep, open "設定" (Settings) and click "接続をリセット" (Reset connection).

## Link an iPhone

One certificate on the iPhone works for every linked PC.

1. On a PC, open "デバイスを追加" (Add device), scan the QR code with the iPhone camera, and open it in Safari
    - Chrome and other browsers cannot install the certificate
2. Follow the steps on screen to install the certificate and trust it
3. Open LocalDesk and enter the number shown on the PC
4. Add the page to your bookmarks or Home Screen

After that, just open `https://localdesk.local`.
Whichever PC is running will answer.

Safari and Chrome on the same iPhone count as one device, no matter which you register first.
iOS does not tell browsers the name of the device, so it starts out as "iPhone".
You can rename it on the PC under "設定" (Settings), "登録済みのデバイス" (Registered devices).

## Using it on a PC

It works much like Finder.

| To do this | Do this |
|---|---|
| Select | Click |
| Select several | Drag from an empty area, or click while holding Shift or ⌘ (Ctrl on Windows) |
| Open | Double-click |
| Preview | Select, then press Space |
| Rename | Select, then press return (F2 on Windows) |
| Create a folder, txt or md | Right-click an empty area |
| Move into a folder | Drag onto the folder |
| Pass to the desktop or another app | Drag it out of the window (the original stays) |
| Copy and paste | ⌘C and ⌘V (Ctrl on Windows). Also works with Finder and Explorer |
| Go back | ⌘[ (Alt + ← on Windows) |
| Delete | Select, then press ⌘ + delete (Delete on Windows) |

On Windows, dragging several files out at once makes a zip.
To keep them separate, copy and paste them instead.

## Editing text

Text files such as txt and md open in tabs, where you can edit them.
Changes are saved when you stop typing and sent to your other devices.

- The "+" next to the tabs opens a new note right away
- For md files, switch between "編集" (Edit) and "プレビュー" (Preview)
- "全文をコピー" (Copy all) lets you paste the text into another app
- If two devices edit the same file, nothing is overwritten. You choose whether to load the latest version or save yours under another name
- Text in the old Windows format (Shift_JIS) is read-only

## Document preview

PDF, Word, Excel, PowerPoint, Pages, Numbers and Keynote files open in place on both the iPhone and PCs.
Pinch, or use "+" and "−" at the bottom right, to zoom.

- A PC turns the pages into images or HTML, so the iPhone needs no extra app
- PDF files can be converted by a Mac or a Windows PC
- Other formats can be converted only by a Mac, so a Mac that has the same file must be running
- PDF files with a password cannot be shown

## Trash

LocalDesk has its own trash, separate from the Mac and Windows ones.
All devices share the same list, and you can restore a file from any of them within 7 days.

## Good to know

- Closing: on the Mac, the app keeps running after you close the window and stops when you quit. On Windows, it stops when you close the window
- Deleting: the file is removed from every PC and stays in the trash for 7 days
    - If you delete it directly in Finder or Explorer, that PC puts it in its own trash
- Sync: runs only while both PCs are on
- Files changed on two PCs: one version is kept under a name with "（PC name）の版" added
- Not shared: files whose names start with a dot, and unfinished downloads
- Sending from the iPhone: keep the browser open until it finishes

## If devices cannot connect

- Check that they are on the same Wi-Fi. Guest networks often block devices from reaching each other
- Check that your firewall allows incoming connections for LocalDesk
- If a PC is missing from the list, enter its address by hand
- If `localdesk.local` does not open, use the QR code

## Settings and logs

- Mac: `~/Library/Application Support/LocalDesk`
- Windows: `%AppData%\LocalDesk`
