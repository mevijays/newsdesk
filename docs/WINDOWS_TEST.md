# Windows test checklist

Nothing has run on Windows yet: the programs are built and checked on a Mac only. Run this once on a real PC before the first release, and again when Windows-specific code changes (`internal/desktop/*_windows.go`, `packaging/windows/`). Use a Windows account without administrator rights if you can, and a test WordPress site, not a client's.

Write down the Windows version (Settings > System > About) and whether the PC is x64 or ARM.

## Install

- [ ] Download `NewsDesk-<version>-windows-setup.exe` with a browser. SmartScreen: **More info > Run anyway** works (unsigned builds).
- [ ] The installer shows the NewsDesk icon and does not ask for an administrator password.
- [ ] After **Finish** with *Open NewsDesk now* ticked, the default browser opens NewsDesk within a few seconds.
- [ ] No black console window appears at any point.
- [ ] Start menu and desktop have **NewsDesk** with its icon. Both open NewsDesk; opening it again while it runs opens a new browser tab, not a second copy (Task Manager shows one `NewsDesk.exe` in the background).
- [ ] Settings > Apps > Installed apps lists NewsDesk with its version.
- [ ] `%USERPROFILE%\.newsdesk` exists and is hidden.

## Work

- [ ] Connect a profile with an application password (the paste path, and the automatic one on WordPress 7.0 or later).
- [ ] Credential Manager > Windows Credentials has a *NewsDesk* entry.
- [ ] Write a story in Hindi with the Windows Hindi keyboard (Devanagari and phonetic) and in Hinglish; save, close the browser, open NewsDesk again: the text is intact.
- [ ] Add a picture by choosing a file and by dragging one from File Explorer.
- [ ] Publish one story and schedule one.
- [ ] Turn off Wi-Fi: NewsDesk says it is offline, edits still save; turn it on: queued work is sent.
- [ ] Turn on *Start NewsDesk when I log in*, sign out and in: NewsDesk runs (Task Manager) without opening the browser. Turn it off again.
- [ ] **Quit NewsDesk**: the background `NewsDesk.exe` disappears from Task Manager.

## Update and remove

- [ ] With NewsDesk open, run the installer of a newer build: it closes NewsDesk, replaces it without an error about a file in use, and the stories are still there.
- [ ] Uninstall from Settings > Apps: the message says the `.newsdesk` folder is kept; Start menu and desktop entries are gone; the login entry is gone (Task Manager > Startup apps).
- [ ] Reinstall: the old stories are back and profiles still connect without a new password.

## Portable program

- [ ] `NewsDesk-<version>-windows-x64-portable.exe` from a normal folder opens the browser and finds the same stories as the installed one.
- [ ] On an ARM PC, the installer installs the ARM64 program (Task Manager > Details > Architecture column shows ARM64).

Report anything that fails with the Windows version, what you did, what you saw, and the files in `%USERPROFILE%\.newsdesk\logs`.
