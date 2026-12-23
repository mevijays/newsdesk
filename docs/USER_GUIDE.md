# NewsDesk user guide

NewsDesk is an app for writing news stories and sending them to a WordPress site.
You write on your own computer. NewsDesk keeps your work safe, also without internet.
When the site can be reached, NewsDesk sends your stories to it.

This guide uses short sentences and plain words, so that it is easy to translate.

**Contents**

1. [Install and first start](#1-install-and-first-start)
2. [Connect a site](#2-connect-a-site)
3. [Write a story, also offline](#3-write-a-story-also-offline)
4. [Images](#4-images)
5. [Hindi and Hinglish](#5-hindi-and-hinglish)
6. [AI helper: setup](#6-ai-helper-setup)
7. [AI helper: spelling and rewriting](#7-ai-helper-spelling-and-rewriting)
8. [Templates](#8-templates)
9. [The checklist before you publish](#9-the-checklist-before-you-publish)
10. [Publish, schedule and the outbox](#10-publish-schedule-and-the-outbox)
11. [Review and approval](#11-review-and-approval)
12. [Dashboard and site health](#12-dashboard-and-site-health)
13. [What the messages mean](#13-what-the-messages-mean)
14. [Keyboard shortcuts](#14-keyboard-shortcuts)
15. [Where your data is kept, and backups](#15-where-your-data-is-kept-and-backups)

---

## 1. Install and first start

1. Install NewsDesk like any other app.
   - On a Mac: open the DMG file and drag NewsDesk to the Applications folder.
   - On Windows: run the installer, or use the portable version.
2. Start NewsDesk. It opens in your web browser.
   NewsDesk runs only on your computer. Other people cannot open it.
3. The first screen asks where you work today. Choose **Create profile** to connect your first site.

NewsDesk keeps running in the background, so it can send stories while the browser is closed.
To stop it, open the menu under your name (top right) and choose **Quit NewsDesk**.
In **Settings > This computer** you can choose **Start NewsDesk when I log in**.

> Screenshot: the first screen, "Where are you working today?"

### New versions

When a newer version of NewsDesk is ready, a short notice appears at the top of the page.
It says which version is new and when it came out.

- **Download from GitHub** opens the download page in a new tab. Install the new version like the first one.
  Your stories and settings stay as they are.
- **Not now** hides the notice for this version. It comes back only when an even newer version is ready.

NewsDesk never downloads or installs anything by itself.

To look for a new version, NewsDesk asks GitHub once a day. GitHub sees your computer's internet address
and the NewsDesk version number. It learns nothing about you, your sites or your stories.
To stop this, open **Settings > This computer** and turn off **Check for new versions of NewsDesk**.
**Check now** there asks at once, at most once a minute.
If GitHub cannot be reached, NewsDesk says nothing and tries again the next day.

## 2. Connect a site

A **profile** is one WordPress site and your account on it.
You can have several profiles, for example one per newspaper.

### What you need

- The address of the site, for example `harbourpost.example`.
- Your WordPress user name and normal password. You use them once, in WordPress itself.
- A role on the site that can write: Contributor, Author, Editor or Administrator.

NewsDesk never asks for your normal WordPress password.

There are two ways to connect. NewsDesk sees which ones the site offers:

- **With the NewsDesk plugin (recommended).** Your site gives you a connection code. This also works on sites that block other apps.
- **Without the plugin.** WordPress makes an **application password**, a special password only for NewsDesk.

### With the NewsDesk plugin

1. Choose **Create profile**, type the site address and choose **Check site**.
2. Choose **Get a connection code**. The NewsDesk page of your site opens in a new browser tab. Sign in as usual.
3. Choose **Create a connection code**, then **Copy**.
4. Go back to NewsDesk, paste the code and choose **Finish connecting**.
5. NewsDesk tests the connection. If a firewall blocks part of it, NewsDesk says which part and what your admin can do.
6. Give the profile a name and a colour. You are ready.

If you already have a code, you can paste it in place of the site address.

A code works once, for 10 minutes. Do not send it to anyone: whoever has it can connect as you.

To disconnect a computer, for example a lost one, open **NewsDesk** in the WordPress menu and choose **Disconnect** next to it.
Admins see every connected computer there and choose which roles may connect.

### Without the plugin

1. Choose **Create profile**, type the site address and choose **Check site**.
2. NewsDesk checks the site. If something is wrong, it says what, and what to ask your admin.
3. Choose **Connect**, or **Connect without the plugin**. A new browser tab opens on your site.
4. In the new tab, sign in to your site as usual.
5. Choose **Yes, I approve of this connection**.
6. Go back to NewsDesk. It continues by itself.
   If your site shows a password instead, copy it, come back and paste it.
   If your site shows an error such as **403 Forbidden**, open **Did your site show an error or a password instead?** in NewsDesk and use the approval page without the return.
7. Give the profile a name and a colour. You are ready.

Some sites have security settings that block the approval page when it is set to return to NewsDesk. NewsDesk notices this before it opens the tab and asks you to paste the password instead; it says so on the screen.

You or your admin can remove the password at any time in WordPress, under **Users > Profile > Application Passwords**.

To change an existing profile to the plugin, install the plugin, then choose **Settings > Reconnect**. Your stories stay, and the old password is removed from the site.

> Screenshot: the "Paste the connection code from your site" step

### What to ask your site admin

Send your admin this list if the connection does not work:

- The site must use **https**.
- Install the **NewsDesk plugin** (see below). It needs WordPress **6.0 or later**. If a firewall in front of the site still blocks NewsDesk, allow `/?newsdesk-gateway=1`, the only address it uses then.
- Without the plugin, WordPress must be version **5.6 or later**, **application passwords** must be allowed, and the **REST API** (addresses that start with `/wp-json/`) must not be blocked by a firewall or a security plugin.
- To upload images, your account needs the **Author** role or higher.

### The NewsDesk plugin

The NewsDesk Companion plugin is the recommended way to connect a site. Without it most of NewsDesk still works. It adds:

- a connection that also works on sites that block other apps,
- SEO title and description fields (with Yoast SEO, Rank Math and similar plugins),
- notes between writers and editors during review,
- the notice "someone is editing this",
- more detail on the dashboard and in site health,
- the "News Writer" role, for writers who may upload images.

You see whether the site has the plugin on the **Dashboard** and in **Settings**, in the card **NewsDesk plugin**.

To install it, an administrator of the site:

1. gets the plugin file from NewsDesk (**Save the plugin file**, in the profile's settings or where NewsDesk says that a site cannot be connected),
2. in WordPress, goes to **Plugins > Add New > Upload Plugin**,
3. uploads the file and chooses **Activate**.

## 3. Write a story, also offline

1. Choose **New story**, or press **Alt+N**.
2. Choose **Blank**, or a template (see [Templates](#8-templates)). Press **Enter** to start.
3. Type the headline. Press **Enter** to go to the story text.

NewsDesk saves on your computer about one second after you stop typing.
The top bar says **Saved on this computer** and the time.
You do not need to press a save button.

To keep a version you can go back to, press **Ctrl+S** (**⌘S** on a Mac), or choose **Save a version** in the story menu.
**History** in the same menu shows older versions.

### Without internet

You can write, edit and add images without internet.
The top bar says **Offline**. Your stories wait on your computer.
When the site can be reached again, NewsDesk sends them by itself.

Each story shows where it is:

| You see | It means |
|---|---|
| Only on this computer | The site does not have this story yet. |
| Changes not sent yet | You changed the story. It is not on the site yet. |
| Waiting to be sent | NewsDesk sends it as soon as the site answers. |
| On the site | The site has the same version as you. |
| Changed on both sides | Someone changed the story on the site while you changed it here. NewsDesk shows both versions. You choose. |
| Needs your attention | Sending failed. Open the story to see why and what to do. |

## 4. Images

- Add an image with the image button in the toolbar, or type **/** at the start of an empty line.
- You can also drag an image into the story, or paste it.
- Every image needs **alt text**: a short description for people who cannot see it. The checklist reminds you.
- The **featured image** is the main image of the story. Choose it in the side panel, under **Featured image**.
- **Media** in the menu on the left shows all images on this computer and on the site.

Images added offline are uploaded when the site can be reached.
If your account cannot upload images, NewsDesk tells you. Ask your admin for the Author role.

## 5. Hindi and Hinglish

NewsDesk works with English, Hindi (Devanagari) and Hinglish (Hindi in Latin letters).

- Type Hindi with the keyboard of your computer, as in any other app.
- In the side panel, **Story language** tells NewsDesk which language the story is in.
  **Find out from the text** works for most stories.
  Choose **Hinglish** for Hinglish stories: they are never treated as English.
- The language helps the spelling check and the headline length check.
- Hindi headlines should be at most **60 characters**. English and Hinglish headlines at most **70**.
  NewsDesk counts characters the way you see them, so a letter with a vowel sign counts as one.

## 6. AI helper: setup

The AI helper is optional. NewsDesk works the same without it.

NewsDesk works with any AI service that speaks the "OpenAI-compatible" protocol.
Examples: OpenAI, Groq, Together, OpenRouter, or Ollama on your own computer.

1. Open **Settings > AI helper**.
2. **Address**: the address of the service. It usually ends in `/v1`.
   For Ollama on this computer: `http://localhost:11434/v1`.
3. **Model**: the name of the model, from your AI service.
4. **Key**: the key from your AI service. Ollama needs no key.
5. Choose **Test connection** to check that it works, then **Save**.

### What is sent, and privacy

- Story text is sent to the AI service **only when you press an AI button** in a story.
- Only the part that is needed is sent: the story, or the paragraph you selected.
- Nothing is sent in the background. Nothing is changed without you accepting it.
- The key is kept encrypted on your computer. It is only sent to the address it was saved with.
- Read the privacy terms of your AI service. Some services keep what you send.
  For unpublished or sensitive stories, a service on your own computer (like Ollama) is safest.

### Cost

Most online AI services charge per use. They count in "tokens" (pieces of words).
**Settings > AI helper** shows how many tokens were sent and received, as the service counted them.
A spelling check of a normal story costs very little. Check the prices of your service.

## 7. AI helper: spelling and rewriting

In a story, choose **AI** in the top bar.

- **Check spelling and grammar**: the suggestions appear next to the story.
  Accept or reject each one. With the keyboard: **A** or **Enter** accepts, **R** rejects, the arrow keys move between them.
  Nothing changes until you accept.
- **Make shorter**, **Make longer**, **Make simpler**, **Make more formal**:
  select a paragraph first, or the whole story is used. You see the original and the new version side by side.
- **Suggest headlines**: gives several headline ideas. Choose one, or none.
- **Write a summary**: writes a short summary for the story's excerpt.

AI can make mistakes, also with names and facts. Always read the result before you accept it.

## 8. Templates

A template gives a new story a structure: headings, and short instructions in double brackets, like `[[this]]`.

Templates in this version:

| Template | Languages |
|---|---|
| Breaking news | English, Hindi, Hinglish |
| Match report | English, Hindi |
| Obituary | English, Hindi |
| Interview | English, Hindi |

To use a template:

1. Choose **New story** (or **Alt+N**).
2. Use the arrow keys to choose the kind of story, then **Tab** to the language. Press **Enter**.
   In an empty story you can also choose **Start from a template**.
3. Click an instruction. The whole instruction is selected. Type your text over it.

The template also sets the story language.
The checklist tells you if instructions are still in the story, so they are never published by mistake.

Your own templates are not possible yet. They are planned for a later version.

## 9. The checklist before you publish

Before a story goes out, NewsDesk checks it.
You see the list in the **Publish**, **Schedule** and **Submit for review** dialogs, under **Before you publish**.
The side panel of a story shows the same list under **Ready to publish?**, and it updates while you type.

The checklist looks for:

- a headline, and that it is not too long,
- story text,
- a featured image,
- alt text on every image,
- a category other than the site's default category,
- instructions left from a template,
- empty headings, and links without an address,
- broken links,
- a summary (a suggestion only),
- an SEO title and description, if the site has the NewsDesk plugin and an SEO plugin (a suggestion only).

**The checklist never stops you.** You can always publish. It only helps you to see problems in time.

Next to each problem there is a **Fix** button. It closes the dialog and takes you to the right place.

### Link checks

When your computer is online, NewsDesk checks each link in the story. You see "Checking links…", then "Links checked just now".

- A broken link shows the link text and the address, and why it does not work, for example "the page is not there".
- Some sites do not allow checks (for example pages behind a login or a paywall). They are listed quietly. They may still work.
- When this computer is offline, the checklist says that links were not checked.

NewsDesk checks at most 50 links at a time. It never sends your story to the linked sites, only a normal request for the page.

> Screenshot: the Publish dialog with "Before you publish"

## 10. Publish, schedule and the outbox

What you can do depends on your role on the site.

- **Publish**: the story goes live on the site.
- **Schedule**: choose a date and time. The site publishes the story then. Times are shown in the site's time zone.
- **Save as draft on the site**: the story goes to the site, but is not public.
- **Submit for review**: for writers who cannot publish. An editor checks the story first.

Each choice opens a dialog with a last look at the story and the checklist. Choose the button at the bottom to confirm.

### The outbox

**Outbox** in the menu on the left shows everything that waits to be sent.
When the site can be reached, NewsDesk sends it by itself, in order.
If something fails, the outbox says why and what you can do. You can try again or cancel.

## 11. Review and approval

Writers who cannot publish choose **Submit for review**. The story goes to the **Review queue**.

Editors open **Review queue** in the menu on the left. For each story they can:

- read it and see what changed since the last version,
- write notes to the writer (with the NewsDesk plugin),
- **Approve and publish**, or **Approve and schedule**,
- **Return to the writer**, with a note that says what to change.

Writers see their stories under **Sent for review**, and the notes from the editor.

## 12. Dashboard and site health

The **Dashboard** shows, for the open profile:

- stories that need your attention,
- your latest stories,
- the review queue, if you can review,
- what your account can do on the site,
- whether the site has the NewsDesk plugin.

**Site health** shows the WordPress version, plugin and theme updates, and who is signed in (with the NewsDesk plugin).
If the site cannot be reached, it shows what NewsDesk read earlier, with the time.

## 13. What the messages mean

NewsDesk explains each problem in the app, with what to do. The most common messages are:

| Message | What it means | What to do |
|---|---|---|
| The site did not answer | The site may be down, or this computer may be offline. | Open the site in your browser. If it opens there, try again in a minute. If not, tell your site admin or check your internet. |
| No website found at this address | The address is not known, or this computer is offline. | Check the spelling of the address and your internet connection. |
| This does not look like a WordPress site | The address works, but WordPress is not there. | Check the address. If WordPress is in a folder, include it, for example `example.com/news`. |
| The site is not secure (no HTTPS) | The site uses plain http. Your password could be read on the way. | Ask your admin to set up https. |
| The site's security certificate is not valid | Nobody can be sure it is the real site. | Check the address, and the date and time of your computer. Then ask your admin. |
| The site blocks the connection NewsDesk needs | A security plugin or firewall blocks the REST API. | Ask your admin to install the NewsDesk plugin, or to allow addresses that start with `/wp-json/`. |
| A firewall is blocking NewsDesk | The site has the plugin, but a firewall in front of it refuses the request. | Ask your admin to allow the address shown in the message. It ends with `?newsdesk-gateway=1`. |
| This connection code does not work | The code was used, is older than 10 minutes, or is not complete. | Create a new code on the NewsDesk page in WordPress and use its **Copy** button. |
| This computer is no longer connected to the site | Someone disconnected it on the NewsDesk page in WordPress. | Open the profile settings and choose **Reconnect**. |
| The approval page shows **403 Forbidden** | The site's firewall blocks links that contain a local address, such as NewsDesk's return address `127.0.0.1`. | Use the approval page without the return and paste the password. Your admin can also allow `/wp-admin/authorize-application.php`. |
| Application passwords are switched off | The site or a security plugin does not allow them. | Ask your admin to install the NewsDesk plugin, or to allow application passwords. |
| WordPress did not accept the sign-in | The application password is wrong or was removed. | Connect again (Settings > Reconnect). |
| Connect to this site again | NewsDesk cannot sign in with the password it has. | Open the profile settings and choose **Reconnect**. |
| The web server removes the sign-in details | The password is right, but the server drops it. | Ask your admin or hosting company to pass the "Authorization" header to WordPress. |
| WordPress on this site is too old | NewsDesk needs WordPress 5.6 or later. | Ask your admin to update WordPress. |
| Your account cannot upload images | Normal for the Contributor role. | Ask your admin for the Author role. |
| Your account cannot write stories | WordPress does not let this account write posts. | Ask your admin for the Contributor, Author or Editor role. |
| The site asked us to slow down | Too many requests in a short time. | Wait a few minutes and try again. |
| Changed on both sides | The story changed on the site and here. | Open the story and choose which version to keep. |
| A link does not work | The linked page is not there, or its site has a problem. | Choose **Fix** to go to the link. Correct or remove it. |

## 14. Keyboard shortcuts

Press **?** anywhere (but not while typing) to see this list in the app.
You can also find it in the menu under your name: **Keyboard shortcuts**.
On a Mac, use **⌘** where this list says **Ctrl**.

| Keys | What it does |
|---|---|
| ? | Show the shortcuts |
| Alt+N | New story |
| Tab / Shift+Tab | Next / previous button or field |
| Escape | Close a dialog or menu |
| Ctrl+S | Save a version in the history |
| Enter (in the headline) | Go to the story text |
| Ctrl+F | Find and replace |
| / (at the start of an empty line) | Add a block, such as an image or a table |
| Ctrl+B / Ctrl+I | Bold / italic |
| Ctrl+K | Add or change a link |
| Ctrl+Shift+X | Strikethrough |
| Ctrl+Alt+0 | Normal paragraph |
| Ctrl+Alt+2, 3, 4 | Heading, smaller heading |
| Ctrl+Shift+8 / Ctrl+Shift+7 | Bulleted list / numbered list |
| Ctrl+Shift+9 | Quote |
| Alt+Shift+↑ / ↓ | Move the block up / down |
| Shift+Enter | New line in the same paragraph |
| Ctrl+Z / Ctrl+Shift+Z | Undo / redo |

Every screen also works with the keyboard alone.
The first **Tab** on a page shows **Skip to content**, to jump past the menu.

## 15. Where your data is kept, and backups

NewsDesk keeps everything in one folder in your home folder:

- on a Mac: `/Users/<your name>/.newsdesk`
- on Windows: `C:\Users\<your name>\.newsdesk`

The folder is hidden. It contains:

| File or folder | What it holds |
|---|---|
| `newsdesk.db` | Your profiles, stories, versions and settings |
| `media/` | Your images |
| `logs/` | Technical logs for support. They never contain passwords or story text. |

Passwords and keys are not stored as plain text.
The key that protects them is kept in **Keychain** (Mac) or **Credential Manager** (Windows).

### Backups

- Before each update of NewsDesk changes the database, NewsDesk makes a backup of `newsdesk.db` in the same folder. It keeps the three newest.
- Stories that are on the site are also safe in WordPress.
- To make your own backup: choose **Quit NewsDesk**, then copy the whole `.newsdesk` folder to a safe place.
- To restore: quit NewsDesk, put the copied folder back, and start NewsDesk again.

A backup copied to another computer does not include the protected passwords.
After a restore on a new computer, connect each site again (**Settings > Reconnect**).

### If NewsDesk cannot open its database

NewsDesk never changes a database it cannot use. Each message says what happened:

- **"The database was written by a newer NewsDesk."** Someone opened this folder with a newer NewsDesk. Nothing was changed. Install the latest NewsDesk.
- **"The file is damaged or is not a NewsDesk database."** The file was cut short or replaced, for example by a copy that did not finish. Quit NewsDesk and move the file somewhere else. Then put a backup in its place, or start NewsDesk to begin with an empty database and connect your sites again. Open stories, drafts and recent published stories come back from the sites; stories that were only on this computer are lost.
- **NewsDesk stopped while it was updating.** Start it again. The database is either as it was or fully updated, never half done.

To go back to the copy NewsDesk made before an update:

1. Choose **Quit NewsDesk**.
2. In the `.newsdesk` folder, move `newsdesk.db`, and any files named `newsdesk.db-wal` or `newsdesk.db-shm`, to another folder.
3. Copy the newest file named like `newsdesk.db.<date>-v<number>.bak` and rename the copy to `newsdesk.db`.
4. Start NewsDesk.

Use the same version of NewsDesk that made the copy, or a newer one.
