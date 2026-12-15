=== NewsDesk Companion ===
Tags: newsroom, editorial, seo, review, roles
Requires at least: 6.0
Tested up to: 7.2
Requires PHP: 7.4
Stable tag: 1.1.0
License: GPLv2 or later
License URI: https://www.gnu.org/licenses/gpl-2.0.html

Edit locks, signed-in users, updates, SEO fields, review notes and a News Writer role for the NewsDesk desktop app.

== Description ==

NewsDesk is a desktop app for writing and publishing news stories offline. It talks to WordPress through the REST API. This plugin is optional: NewsDesk works without it and hides what needs it.

With the plugin, NewsDesk can:

* show when someone else is editing a story in WordPress, and show WordPress's editor when a NewsDesk writer has the story open;
* show which accounts are signed in, for accounts that may list users;
* show WordPress, PHP, plugin and theme versions and the updates WordPress already knows about, for accounts that may activate plugins;
* read and write the SEO title, description and focus keyword of Yoast SEO or Rank Math;
* keep review notes between writers and editors;
* offer the News Writer role: like Contributor, but allowed to upload images.

= Privacy =

The plugin sends nothing to other servers and never checks for updates itself. It records, for each account, the time of its last signed-in request, at most once every five minutes. E-mail addresses, IP addresses and browser details are never given out.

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
3. In NewsDesk, open the site's profile and choose Refresh.

To give a writer the News Writer role, open Users, edit the account and choose News Writer as its role.

== Frequently Asked Questions ==

= What happens when I delete the plugin? =

Review notes, last-seen times and the plugin's setting are removed. NewsDesk keeps its own copy of the notes. The News Writer role is removed only when no account has it. SEO fields belong to the SEO plugin and stay.

= Does deactivating the plugin remove anything? =

No. Accounts with the News Writer role keep it.

== Changelog ==

= 1.1.0 =
* Review notes are listed page by page, in the order of their newest note, so NewsDesk sees every note on sites with many stories. Older NewsDesk versions keep working.
* Site health tells for each plugin and theme whether WordPress has checked it for updates.

= 1.0.0 =
* First release.
