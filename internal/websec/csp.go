// Package websec is the one source of the browser security headers the API and
// the embedded dashboard both send.
package websec

// ReportPath receives CSP violation reports.
const ReportPath = "/api/v1/csp-report"

const (
	cspHead = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "
	cspTail = "; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; " +
		"form-action 'self'; frame-ancestors 'none'; report-uri " + ReportPath
)

// APICSP allows one outside image host, Gravatar, which is opt-in.
const APICSP = cspHead + "img-src 'self' data: https://www.gravatar.com" + cspTail

// DashboardCSP also allows https images, for badges in bundled docs pages.
const DashboardCSP = cspHead + "img-src 'self' data: https:" + cspTail

// PermissionsPolicy denies powerful features; clipboard-write stays for copy buttons.
const PermissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), clipboard-write=(self)"

// ResourcePolicy refuses cross-origin reads of responses.
const ResourcePolicy = "same-origin"

// ref: 06bd5c2b91f1
