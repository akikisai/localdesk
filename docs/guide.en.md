## LocalDesk guide

[简体中文](guide.zh-CN.md) | **English** | [日本語](guide.ja.md)

## Put your computers on the same Desk

A Desk is the space your connected devices share.
No computer is in charge, so you can start from any of them.

1. On the first computer, choose a name and a folder, then click "Create Desk"
2. On the second computer, choose a name and a folder, then click "Join" on the Desk shown under "Join an existing Desk"
3. Check that both screens show the same number, then click "Numbers match" on both

Files that were already on either computer are combined, and both computers get all of them.
For a third computer, connect it to any one of the others and it joins the same Desk.

If both computers are already in use, connect them from "Nearby Desks" on the left. Each frame is one Desk and lists the computers on it.
The button says "Join" when your Desk has no other devices, and "Invite" when it does.
Two Desks that both have other devices cannot be combined. On one of the computers, open "Settings" and click "Leave this Desk".

## Link an iPhone

One certificate on the iPhone works for every linked computer.

1. On a computer, open "Add device", choose "Add an iPhone", scan the QR code with the iPhone camera, and open it in Safari
    - Chrome and other browsers cannot install the certificate
2. Follow the steps on screen to install the certificate and trust it
3. Open LocalDesk and enter the code shown on the computer
4. Add the page to your bookmarks or Home Screen

After that, just open `https://localdesk.local`.
Whichever computer is running will answer.

Safari and Chrome on the same iPhone count as one device, no matter which you link first.
iOS does not tell browsers the name of the device, so it starts out as "iPhone".
You can rename it on the computer under "Settings", "Linked devices".

Every computer on the same Desk shows the same list of devices.
Rename a device, remove it or leave the Desk on one computer, and the others update too.
A computer that is turned off catches up the next time it starts.

## Using it on a computer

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
| Copy and paste | ⌘C and ⌘V (Ctrl on Windows). Also works with Finder and File Explorer |
| Go back | ⌘[ (Alt + ← on Windows) |
| Delete | Select, then press ⌘ + delete (Delete on Windows) |

On Windows, dragging several files out at once makes a zip.
To keep them separate, copy and paste them instead.

## When a name is already taken

If an item with the same name exists when you add, move or paste, the app asks what to do.
A file with exactly the same contents is kept as one, without asking.

| Choice | Result |
|---|---|
| Keep both | The new one gets a number such as " (2)" |
| Replace | The new one takes its place, and the old file stays in Trash for 7 days |
| Merge | The two folders become one. If names clash inside, you choose again |
| Skip | The item is not added |

## Editing text

Text files such as txt and md open in tabs, where you can edit them.
Changes are saved when you stop typing and sent to your other devices.

- The "+" next to the tabs creates a new note in Home and opens it right away
- Copy some text and paste it onto the file list to save it as a note
- For md files, switch between "Edit" and "Preview"
- "Copy all" lets you paste the text into another app
- If two devices edit the same file, nothing is overwritten. You choose whether to load the latest version or save yours under another name
- Text in the old Windows format (Shift_JIS) is read-only

## Document preview

PDF, Word, Excel, PowerPoint, Pages, Numbers and Keynote files open in place on both the iPhone and computers.
Pinch, or use "+" and "−" at the bottom right, to zoom.

- A computer turns the pages into images or HTML, so the iPhone needs no extra app
- PDF files can be converted by a Mac or a Windows PC
- Other formats can be converted only by a Mac, so a Mac that has the same file must be running
- PDF files with a password cannot be shown

## Trash

LocalDesk has its own trash, separate from the Mac and Windows ones.
All devices share the same list, and you can restore a file from any of them within 7 days.
If you reuse the name of a deleted file, the old one stays in the list with a number added.

## Display language

The app is available in Japanese, English and Simplified Chinese, and follows the language of each device at first.
Change it in "Settings" on a computer, or with "Language" in the menu on the iPhone. Each device remembers its own choice.

## The tour

The first time you open LocalDesk, a tour dims the screen and points out one part at a time.
Press Esc or "Skip" to end it, and open it again from "Help" on the left, or from "Show the tour again" in "Settings" on a computer.

## Updating

LocalDesk checks for a new version when it starts and every half day after that, and shows a notice at the top of the window when it finds one.
Click "Update" to download the new version, verify it, replace the app and reopen it. If anything fails, you keep using the version you have.

- "Later" hides the notice until the next version. To update before then, open "Version" in Settings
- Turn off "Check for new versions automatically" in Settings to stop contacting GitHub
- Update each computer separately. Syncing keeps working while the versions differ
- If you are asked to allow incoming connections after an update, click Allow

## Good to know

- Closing: on the Mac, the app keeps running after you close the window and stops when you quit. On Windows, it stops when you close the window
- Deleting: the file is removed from every computer and stays in the trash for 7 days
    - If you delete it directly in Finder or File Explorer, that computer puts it in its own trash
- Sync: runs only while both computers are on
- Files changed on two computers: one version is kept under a name such as "note (computer name).md"
- Not shared: files whose names start with a dot, and unfinished downloads
- Names Windows cannot use: a name with `:` or `?` given on a Mac does not reach Windows. Fix it from the notice in the app
- Free space: a computer without enough space stops receiving and resumes when there is room
- Sending from the iPhone: keep the browser open until it finishes

## If devices cannot connect

- Check that they are on the same Wi-Fi. Guest networks often block devices from reaching each other
- Check that your firewall allows incoming connections for LocalDesk
- If a computer is missing from the list, click "Scan the network". If it still does not appear, enter its address by hand
- If you use a VPN, turn it off for now
- If `localdesk.local` does not open, use the QR code

## Settings and logs

- Mac: `~/Library/Application Support/LocalDesk`
- Windows: `%AppData%\LocalDesk`
