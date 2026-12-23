package wp

import (
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"newsdesk/internal/core"
)

func errorIssue(code, title, detail, fix string) core.Issue {
	return core.Issue{Code: code, Severity: "error", Title: title, Detail: detail, Fix: fix}
}

func issueNotAnAddress() core.Issue {
	return errorIssue(core.IssueUnreachable, "That is not a web address",
		"The text could not be read as the address of a website.",
		"Type the address as it appears in your browser, for example example.com.")
}

func issueUnreachable(err error) core.Issue {
	if d, ok := errors.AsType[*net.DNSError](err); ok && d.IsNotFound {
		return errorIssue(core.IssueUnreachable, "No website found at this address",
			"The internet does not know the name \""+d.Name+"\", or this computer is offline.",
			"Check the spelling of the address and your internet connection, then try again.")
	}
	return errorIssue(core.IssueUnreachable, "The site did not answer",
		"The connection failed or took too long. The site may be down, or this computer may be offline.",
		"Open the site in your browser. If it opens there, try again in a minute. If it does not, tell your site admin or check your internet connection.")
}

func issueBusy(status int) core.Issue {
	if status == 429 {
		return errorIssue(core.IssueUnreachable, "The site asked us to slow down",
			"The site or its host received too many requests in a short time.",
			"Wait a few minutes and try again. If it keeps happening, ask your site admin to relax the rate limit for the REST API.")
	}
	return errorIssue(core.IssueUnreachable, "The site is not available right now",
		"The web server answered, but WordPress behind it did not. It may be under maintenance, updating or overloaded.",
		"Try again in a few minutes. If it continues, tell your site admin.")
}

func issueNotWordPress() core.Issue {
	return errorIssue(core.IssueNotWordPress, "This does not look like a WordPress site",
		"The address works, but no WordPress was found there.",
		"Check the address. If WordPress is in a folder, include it, for example example.com/news. The address you use to log in to WordPress also works.")
}

func issueInsecure(host string) core.Issue {
	if host == "" {
		host = "The site"
	}
	return errorIssue(core.IssueInsecure, "The site is not secure (no HTTPS)",
		host+" sends visitors over plain http. Your password and unpublished stories could be read on the way, so NewsDesk does not connect.",
		"Ask your site admin or hosting company to turn on an SSL certificate (usually free) and to change both addresses under Settings > General to https://.")
}

func issueTLS(err error) core.Issue {
	detail := "The site has a problem with its security certificate, so nobody can be sure it is the real site."
	if e, ok := errors.AsType[x509.CertificateInvalidError](err); ok && e.Reason == x509.Expired {
		detail = "The site's security certificate is out of date, or the clock of this computer is wrong."
	} else if _, ok := errors.AsType[x509.HostnameError](err); ok {
		detail = "The site's security certificate belongs to a different address."
	} else if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		detail = "The site's security certificate was not issued by a trusted authority, or it is incomplete."
	}
	return errorIssue(core.IssueTLS, "The site's security certificate is not valid", detail,
		"Check the address, and the date and time of this computer. If both are right, ask your site admin or hosting company to renew or repair the SSL certificate.")
}

func issueMoved(resp *response) core.Issue {
	to := "another address"
	if loc, err := url.Parse(resp.header.Get("Location")); err == nil && resp.url != nil {
		to = resp.url.ResolveReference(loc).Host
		if loc.Scheme == "http" && resp.url.Scheme == "https" {
			return issueInsecure(to)
		}
	}
	return errorIssue(core.IssueRESTBlocked, "The site address has changed",
		"The site redirected the request to "+to+". Your password was not sent there.",
		"Edit this profile, check the site address and connect again.")
}

func issueRefused() core.Issue {
	return errorIssue(core.IssueRESTBlocked, "The site refused the connection",
		"The web server or a firewall in front of the site does not let NewsDesk in.",
		"Open the site in your browser. If it works there, ask your site admin or hosting company to allow requests from apps to addresses that start with /wp-json/.")
}

func issueServerPassword() core.Issue {
	return errorIssue(core.IssueRESTBlocked, "The site is behind an extra password",
		"The web server itself asks for a user name and password before WordPress is reached. This is common on test sites.",
		"Ask your site admin to remove that extra password for addresses that start with /wp-json/.")
}

func issueRESTBlocked(product string, e *APIError) core.Issue {
	i := errorIssue(core.IssueRESTBlocked, "The site blocks the connection NewsDesk needs",
		"WordPress is there, but its REST API, the part that apps use, is blocked or switched off. A security plugin, a firewall or the hosting company usually does this.",
		"Ask your site admin to allow the REST API (addresses that start with /wp-json/) in the security plugin, and to check that Settings > Permalinks is saved.")
	switch product {
	case "":
		if e != nil && e.Code != "" && e.Message != "" {
			i.Detail += " The site said: \"" + e.Message + "\""
		}
	case "Wordfence":
		i.Title = "Wordfence is blocking NewsDesk"
		i.Detail = "The security plugin Wordfence on the site refused the request."
		i.Fix = "Ask your site admin to open Wordfence > Tools > Live Traffic, find the blocked request and choose \"Add Param to Firewall Allowlist\", or remove your address under Wordfence > Blocking."
	default:
		i.Title = "A firewall is blocking NewsDesk"
		i.Detail = "The firewall " + product + " in front of the site refused the request."
		i.Fix = "Ask your site admin to allow requests to /wp-json/ in " + product + ", without a browser check or captcha."
	}
	return i
}

func issueAppPasswordsOff(plainHTTP bool) core.Issue {
	i := errorIssue(core.IssueAppPasswordsOff, "Application passwords are switched off",
		"NewsDesk signs in with a WordPress application password. This site, or a security plugin on it, does not allow them for your account.",
		"Ask your site admin to allow them. In Wordfence: Wordfence > All Options > Brute Force Protection, untick \"Disable WordPress application passwords\" and save. Other security plugins have a similar setting. If no plugin does this, WordPress may not know that the site uses https: Tools > Site Health shows that.")
	if plainHTTP {
		i.Fix = "This test site uses plain http. WordPress allows application passwords there only when wp-config.php contains: define( 'WP_ENVIRONMENT_TYPE', 'local' );"
	}
	return i
}

func issueOldWordPress(version string) core.Issue {
	has := "This site runs an older version."
	if version != "" {
		has = "This site runs version " + version + "."
	}
	return errorIssue(core.IssueOldWordPress, "WordPress on this site is too old",
		"NewsDesk needs WordPress 5.6 or later. "+has,
		"Ask your site admin to make a backup and then update WordPress under Dashboard > Updates.")
}

func issueBadCredentials(notAppPassword bool) core.Issue {
	i := errorIssue(core.IssueBadCredentials, "WordPress did not accept the sign-in",
		"The user name or the application password is wrong, or the application password was revoked.",
		"Connect again to create a new application password. If you paste it yourself, copy all 24 characters and use your WordPress user name.")
	if notAppPassword {
		i.Detail = "The password is not an application password. Those have 24 letters and digits. Your normal WordPress password does not work here."
	}
	return i
}

func issueAuthHeaderStripped(sure bool) core.Issue {
	i := errorIssue(core.IssueAuthHeaderStripped, "The web server removes the sign-in details",
		"The user name and password are right, but the site's web server drops them before WordPress sees them.",
		"Ask your site admin or hosting company to pass the \"Authorization\" header to PHP. On Apache, saving Settings > Permalinks once often repairs it; otherwise add this line at the top of .htaccess: SetEnvIf Authorization \"(.*)\" HTTP_AUTHORIZATION=$1")
	if !sure {
		i.Title = "WordPress did not see the sign-in"
		i.Detail = "WordPress answered as if nobody had signed in. Either the web server drops the sign-in details before WordPress sees them, or the user name or application password is wrong."
		i.Fix = "First connect again with a new application password. If that does not help: " + i.Fix
	}
	return i
}

func issueNoUpload() core.Issue {
	return core.Issue{Code: core.IssueNoUpload, Severity: "warning", Title: "Your account cannot upload images",
		Detail: "You can write stories, but WordPress does not let your account add images. This is normal for the Contributor role.",
		Fix:    "Ask your site admin for the Author role, or for a role that has the \"upload_files\" permission."}
}

func issueNoWrite() core.Issue {
	return errorIssue(core.IssueNoWrite, "Your account cannot write stories",
		"WordPress does not let this account create or edit posts.",
		"Ask your site admin to give you the Contributor, Author or Editor role.")
}

// AccountIssues lists what the account cannot do, worded for the user. They are
// warnings: the account is connected, and WordPress refuses what it may not do.
func AccountIssues(u core.RemoteUser) []core.Issue {
	if !u.Capabilities["edit_posts"] {
		i := issueNoWrite()
		i.Severity = "warning"
		return []core.Issue{i}
	}
	if !u.Capabilities["upload_files"] {
		return []core.Issue{issueNoUpload()}
	}
	return []core.Issue{}
}

// issuePermission explains a 403 from WordPress's own permission checks.
// The contract has one code for posts, so the wording carries the difference.
func issuePermission(path string, e *APIError) (core.Issue, bool) {
	if e.Status != http.StatusForbidden || (!strings.HasPrefix(e.Code, "rest_cannot_") && !strings.HasPrefix(e.Code, "rest_forbidden")) {
		return core.Issue{}, false
	}
	if strings.HasPrefix(path, "wp/v2/media") && e.Code == "rest_cannot_create" {
		i := issueNoUpload()
		i.Severity = "error"
		return i, true
	}
	i := issueNoWrite()
	switch {
	case e.Code == "rest_cannot_publish":
		i.Code = core.IssueCannotPublish
		i.Title = "Your account cannot publish"
		i.Detail = "WordPress does not let this account publish or schedule stories."
		i.Fix = "Submit the story for review, or ask your site admin for the Author or Editor role."
	case e.Code == "rest_cannot_create" && strings.HasPrefix(path, "wp/v2/posts"):
	default:
		i.Title = "Your account is not allowed to do this"
		i.Detail = "WordPress refused the change. It said: \"" + e.Message + "\""
		i.Fix = "Ask an editor to do it, or ask your site admin for a role that allows it."
	}
	return i, true
}

// Issues of connections through the NewsDesk plugin.

func issueDisconnected() core.Issue {
	return errorIssue(core.IssueBadCredentials, "This computer is no longer connected to the site",
		"The connection was removed on the NewsDesk page in WordPress, or the account was deleted.",
		"Reconnect this profile with a new connection code.")
}

func issueAccountNotAllowed() core.Issue {
	return errorIssue(core.IssueBadCredentials, "This account may not use NewsDesk on this site",
		"The site admin chose which roles may connect, and this account's role is not one of them, or it may not write stories.",
		"Ask your site admin to allow your role on the NewsDesk page in WordPress. Then reconnect.")
}

func issueBadCode() core.Issue {
	return errorIssue(core.IssueBadCode, "This connection code does not work",
		"A code works once and only for 10 minutes. This one is incomplete, was already used or is too old.",
		"Create a new code on the NewsDesk page in WordPress, use its Copy button and paste it here.")
}

func issueAltered() core.Issue {
	return errorIssue(core.IssueRESTBlocked, "Something changes NewsDesk's requests on their way to the site",
		"What arrived at WordPress was not what NewsDesk sent. A firewall or a security plugin that rewrites requests does this.",
		"Ask your site admin or hosting company to leave requests to "+gatewayWord+" unchanged.")
}

func issueClock() core.Issue {
	return errorIssue(core.IssueClock, "The clocks of this computer and the site do not agree",
		"NewsDesk signs its requests with the time, and the site did not accept it.",
		"Check that this computer sets its date and time automatically, then try again. If they are right, tell your site admin.")
}

func issueOldPlugin() core.Issue {
	return errorIssue(core.IssueOldPlugin, "The NewsDesk plugin on the site is too old for this",
		"This version of NewsDesk needs something the plugin on the site does not offer.",
		"Ask your site admin to update the NewsDesk Companion plugin. NewsDesk can give you the plugin file to pass on, under Profiles.")
}

// gatewayWord names the plugin's address in texts for admins.
const gatewayWord = "addresses with ?newsdesk-gateway=1"

func issueGatewayBlocked(product, address string) core.Issue {
	i := errorIssue(core.IssueRESTBlocked, "A firewall is blocking NewsDesk",
		"The NewsDesk plugin did not get the request. The web server or a firewall in front of WordPress refused it.",
		"Ask your site admin or hosting company to allow POST requests to "+address+". It is the only address NewsDesk uses.")
	if product != "" {
		i.Detail = "The NewsDesk plugin did not get the request. " + product + ", which protects the site, refused it."
		i.Fix = "Ask your site admin to allow POST requests to " + address + " in " + product + ", without a browser check or captcha. It is the only address NewsDesk uses."
	}
	return i
}

func issueGatewaySilent() core.Issue {
	return errorIssue(core.IssueRESTBlocked, "The NewsDesk plugin does not answer",
		"The site works, but the NewsDesk plugin did not get the request. It may be deactivated, or another plugin or a cache answered instead.",
		"Ask your site admin to check that the NewsDesk Companion plugin is active and that "+gatewayWord+" are not cached.")
}

func issueTooManyComputers() core.Issue {
	return errorIssue(core.IssueRejected, "This account has too many connected computers",
		"The site allows 20 computers for each account.",
		"Open the NewsDesk page in WordPress and disconnect computers you no longer use. Then create a new code.")
}

func issueGatewayFailed(message string) core.Issue {
	return errorIssue(core.IssueRejected, "The NewsDesk plugin could not handle the request",
		"The plugin on the site answered: "+message,
		"Try again. If it continues, ask your site admin to update the NewsDesk Companion plugin, or to deactivate and activate it.")
}
