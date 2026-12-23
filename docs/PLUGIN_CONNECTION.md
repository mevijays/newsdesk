# Connecting through the NewsDesk plugin

NewsDesk can reach a site in two ways:

| | Through the plugin | Without the plugin |
|---|---|---|
| Address | `https://site/?newsdesk-gateway=1` | `https://site/wp-json/...` |
| Signs in with | a key made on this computer | an application password |
| Needs from the site | the NewsDesk Companion plugin, 1.2 or later | REST API, application passwords and the `Authorization` header all working |

The plugin is the preferred way. The other one stays as a fallback for sites that cannot install it.

## Why

Many sites block parts of what the application password way needs: a security plugin switches `/wp-json/` off, a firewall blocks addresses with `/users/` in them or links that contain `127.0.0.1`, the host drops the `Authorization` header, or application passwords are off. The plugin has one address of its own and needs none of these.

What it cannot change: a firewall in front of WordPress that refuses the request before WordPress sees it (blocked IP address, blocked POST requests, rules against HTML in a request). NewsDesk's connection test says which kind of request does not arrive. The site's admin then has one address to allow. NewsDesk does not disguise its requests to get past a firewall.

## Pairing

1. The user opens **NewsDesk** in wp-admin, signed in as usual (including two-factor sign-in), and chooses **Create a connection code**.
2. The plugin shows `newsdesk1.<site address>.<secret>`; both parts are base64url and the secret is 128 random bits. It stores only the SHA-256 of the secret, with the user and an end time 10 minutes later. A new code replaces the user's old one.
3. The user pastes the code in NewsDesk. NewsDesk makes a new Ed25519 key pair and sends the public key with the code, signed with the new key.
4. The plugin deletes the code, stores the public key with the user and answers with an ID for the computer.

The private key is stored like an application password: encrypted, with the encryption key in the Keychain or Credential Manager. It is never sent anywhere. Every profile has its own key.

## Requests

`POST https://site/?newsdesk-gateway=1`. The address never changes; everything else is in the body, so that no server has to pass on special headers.

JSON body: `{"envelope": "<text>", "signature": "<base64>"}`. The signature covers `"newsdesk-gateway-1\n"` followed by the exact bytes of the envelope text. The envelope is JSON:

| Field | Meaning |
|---|---|
| `op` | `request`, `me`, `info`, `echo`, `disconnect` or `pair` |
| `device` | ID from pairing (not with `pair`) |
| `time` | Unix time; the site accepts 5 minutes of difference |
| `nonce` | random; the site accepts each one once |
| `method`, `route`, `query`, `body` | with `request`: the WordPress REST request to run; `body` is JSON text |
| `file` | with an upload: `name`, `type`, `sha256` |
| `code`, `key`, `name` | with `pair`: the secret, the public key and the computer's name |

An upload is `multipart/form-data` with the parts `file`, `envelope`, `signature`, in this order: the hash is only known once the file has been read.

The answer is always HTTP 200 with `{"newsdesk": 1, "status": ..., "headers": {...}, "body": ...}`, which holds WordPress's own answer, or `{"newsdesk": 1, "error": "<code>", "message": "...", "time": ...}` when the plugin refused the request. Anything else came from something in front of the plugin. That is how NewsDesk tells "WordPress says no" from "a firewall says no".

| Error | Meaning |
|---|---|
| `clock` | `time` is too far off; NewsDesk corrects itself with the site's time and asks again |
| `unknown_device` | the computer was disconnected, or its user deleted |
| `not_allowed` | the account may not write, or its role is not allowed to use NewsDesk |
| `bad_signature` | the request was changed on the way |
| `replayed` | this nonce was already used |
| `bad_code` | the connection code is wrong, used or too old |
| `route` | not on the list of actions |
| `too_many` | the account already has 20 connected computers |
| `internal` | the site could not store or answer something |
| `invalid` | not a NewsDesk request |

`GET` on the same address answers without a sign-in: that the plugin is there, the site's name and address, and where the NewsDesk page in wp-admin is.

## What a paired computer may do

The plugin runs the request inside WordPress as the paired user, so WordPress applies that user's own permissions. On top of that, only the actions NewsDesk needs are let through (`NewsDesk_Companion_Gateway::ROUTES`): stories, images, tags and categories, revisions, names of authors, and reading versions and statistics. A paired administrator's computer cannot create users, install plugins, change settings or delete a story for good. An application password can do all of that.

The plugin does not apply `rest_authentication_errors`, the filter with which security plugins close `/wp-json/` to outsiders. That is intended: an admin installed the plugin to let NewsDesk in, and the gateway has its own sign-in.

## Control

- **Who may connect:** admins choose the roles under **NewsDesk** in wp-admin. At first it is every account that may write stories.
- **Disconnect:** users see and disconnect their own computers; admins see all. It takes effect with the next request.
- Deleting the user removes the computers, deleting the plugin removes everything.

## Which site it is

A site can claim any address as its own. NewsDesk takes the home address a site reports only when it is on the host that answered, and updates an existing profile only from that profile's own server. Otherwise a site could give a user a code, claim to be their newspaper and receive its unsent stories. A code for another site than the one being connected is refused before it is used.

## Limits

- The plugin does not close `/wp-json/` or application passwords. A site that wants only NewsDesk to come in can now close them itself.
- Whoever has a connection code within its 10 minutes can connect as that user. The page in wp-admin says so.
- Changing the WordPress password does not disconnect computers, as with application passwords. Disconnect them on the NewsDesk page.
