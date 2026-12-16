# Installing NewsDesk

NewsDesk runs on your computer and opens in your web browser. It needs:

- a Mac with macOS 13 (Ventura) or later, Apple silicon or Intel, or
- a PC with 64-bit Windows 10 or 11.

Download the file for your computer from the release page your publisher sends you.

| Computer | File |
|---|---|
| Mac | `NewsDesk-<version>-mac.dmg` |
| Windows, to install | `NewsDesk-<version>-windows-setup.exe` |
| Windows, without installing | `NewsDesk-<version>-windows-x64-portable.exe` (or `arm64` for ARM PCs) |

## Mac

1. Open the downloaded `.dmg` file.
2. Drag **NewsDesk** onto the **Applications** folder in the same window.
3. Eject the NewsDesk disk in Finder's sidebar.
4. Open your **Applications** folder and double-click **NewsDesk**. Your browser opens it.

NewsDesk does not run from the disk image itself; if you try, it asks you to drag it to Applications first.

### "Apple could not verify NewsDesk"

Until NewsDesk is signed by Apple, macOS asks once before the first start.

- **macOS 15 and later:** click **Done**. Open **System Settings > Privacy & Security**, scroll to *"NewsDesk" was blocked*, click **Open Anyway**, then enter your Mac password and click **Open**.
- **macOS 13 and 14:** in Applications, Control-click **NewsDesk**, choose **Open**, then click **Open**.

You do this only once. The disk image contains the same steps in *How to open NewsDesk.txt*.

### Updating on a Mac

Quit NewsDesk (the **Quit NewsDesk** button at the bottom of any page), then drag the new version into Applications and choose **Replace**. Your stories and settings are kept.

### Removing it from a Mac

Quit NewsDesk and drag it from Applications to the Bin. If you turned on *Start NewsDesk when I log in*, turn it off first in Settings. Your stories and settings stay in the hidden `.newsdesk` folder in your home folder; delete that folder too if you no longer need them.

## Windows

### With the installer

1. Double-click `NewsDesk-<version>-windows-setup.exe`.
2. Until NewsDesk is signed, Windows may say *Windows protected your PC*. Click **More info**, then **Run anyway**.
3. Click **Install**. No administrator password is needed; NewsDesk is installed for your Windows account only.
4. Leave **Open NewsDesk now** ticked and click **Finish**.

NewsDesk appears in the Start menu and on the desktop.

**Updating:** run the installer of the new version. It closes NewsDesk first and keeps your stories and settings.

**Removing:** Settings > Apps > Installed apps > NewsDesk > Uninstall. Your stories and settings stay in the `.newsdesk` folder in your user folder; delete it if you no longer need them.

### Without installing

Put `NewsDesk-<version>-windows-x64-portable.exe` in a folder of your choice and double-click it. It keeps your stories in the same `.newsdesk` folder as the installed version. Do not keep the file in Downloads if you turn on *Start NewsDesk when I log in*: the login entry points at the file where it is.

## Where your work is kept

All stories, pictures and settings are in the `.newsdesk` folder in your home folder (on Windows, your user folder). Site passwords in it are encrypted; the key is kept in the Mac Keychain or the Windows Credential Manager under the name *NewsDesk*. Copying the folder to another computer does not copy the key, so profiles need to be connected again there.
