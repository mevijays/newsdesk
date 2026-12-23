=== NewsDesk Companion ===
Tags: newsroom, editorial, seo, review, roles
Requires at least: 6.0
Tested up to: 7.2
Requires PHP: 7.4
Stable tag: 1.2.0
License: GPLv2 or later
License URI: https://www.gnu.org/licenses/gpl-2.0.html

Connects the NewsDesk desktop app, and adds edit locks, updates, SEO fields, review notes and a News Writer role.

== Description ==

NewsDesk is a desktop app for writing and publishing news stories offline. This plugin is the preferred way to connect it to a site. NewsDesk can also connect without it, through the REST API and an application password, and then hides what needs the plugin.

= Connecting =

Open NewsDesk in the WordPress menu, choose "Create a connection code" and paste the code in NewsDesk. No password leaves the site, and the REST API, application passwords and the Authorization header are not needed. The app signs every request with a key that stays on the computer; the site keeps only the public key.

A connected computer acts as the account that connected it, within that account's permissions, and only for what NewsDesk needs: stories, images, tags, revisions, and reading versions and statistics. It can never create accounts, install plugins, change settings or delete a story for good.

Admins choose which roles may connect, see every connected computer and can disconnect it.

If a firewall in front of the site blocks NewsDesk, allow requests to /?newsdesk-gateway=1. That is the only address NewsDesk uses.

With the plugin, NewsDesk can:

* show when someone else is editing a story in WordPress, and show WordPress's editor when a NewsDesk writer has the story open;
* show which accounts are signed in, for accounts that may list users;
* show WordPress, PHP, plugin and theme versions and the updates WordPress already knows about, for accounts that may activate plugins;
* read and write the SEO title, description and focus keyword of Yoast SEO or Rank Math;
* keep review notes between writers and editors;
* offer the News Writer role: like Contributor, but allowed to upload images.

= Privacy =

The plugin sends nothing to other servers and never checks for updates itself. It records, for each account, the time of its last signed-in request, at most once every five minutes. For each connected computer it stores its name, its public key, and when it was connected and last used. E-mail addresses, IP addresses and browser details are never given out.

= Who may see what =

* Plugin version and features: accounts that may write posts (edit_posts).
* Signed-in accounts: accounts that may list users (list_users).
* Versions and available updates: accounts that may activate plugins (activate_plugins), as for WordPress's own plugins endpoint.
* Edit lock of a post, and adding notes: accounts that may edit that post.
* Reading notes: accounts that may edit the post, and its author, also after it is published.
* Only accounts that may publish and edit others' posts can return or approve a story.
* SEO fields of a post: accounts that may edit that post.

== Installation ==

1. Upload the folder newsdesk-companion to wp-content/plugins, or upload the zip file under Plugins > Add New.
2. Activate the plugin.
3. Open NewsDesk in the WordPress menu to connect a computer. For a site that is already connected, open its profile in NewsDesk and choose Reconnect.

To give a writer the News Writer role, open Users, edit the account and choose News Writer as its role.

== Frequently Asked Questions ==

= What happens when I delete the plugin? =

Connected computers are disconnected. Review notes, last-seen times and the plugin's settings are removed. NewsDesk keeps its own copy of the notes. The News Writer role is removed only when no account has it. SEO fields belong to the SEO plugin and stay.

= Does deactivating the plugin remove anything? =

No. Accounts with the News Writer role keep it, and connected computers work again when the plugin is activated.

== Changelog ==

= 1.2.0 =
* Connect NewsDesk with a connection code, without the REST API or an application password. New NewsDesk page in the WordPress menu.

= 1.1.0 =
* Review notes are listed page by page, in the order of their newest note, so NewsDesk sees every note on sites with many stories. Older NewsDesk versions keep working.
* Site health tells for each plugin and theme whether WordPress has checked it for updates.

= 1.0.0 =
* First release.
