package fielddesc

// ProviderHelp is the per provider "how to get this credential" entry. It is the single
// source for the dashboard panel, the CLI help and the generated docs.
type ProviderHelp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Status is StatusStable or StatusBeta; StatusNote says why when it is beta.
	Status     string   `json:"status"`
	StatusNote string   `json:"status_note"`
	Steps      []string `json:"steps"`
	// Scopes are the permissions or roles the credential needs.
	Scopes []string `json:"scopes"`
	// IPAllowlist is true when the provider only accepts calls from allowlisted addresses.
	IPAllowlist bool `json:"ip_allowlist"`
	// Eligibility is a neutral note about account requirements, empty when none are known.
	Eligibility string `json:"eligibility"`
	DocURL      string `json:"doc_url"`
	KeyPageURL  string `json:"key_page_url"`
	// CredFields names the parts of the credential, in the order the provider expects them.
	CredFields []string `json:"cred_fields"`
}

// Provider statuses shown in the dashboard, CLI and docs.
const (
	StatusStable = "stable"
	StatusBeta   = "beta"
)

// DNSProviderHelp lists the help entry of every DNS provider, in display order.
var DNSProviderHelp = []ProviderHelp{
	{
		ID: "cloudflare", Name: "Cloudflare",
		Steps:      []string{"Open the API tokens page and create a custom token.", "Grant Zone:Zone:Read and Zone:DNS:Edit.", "Limit the token to the zones you want managed, or all zones in the account.", "Copy the token once; it is not shown again."},
		Scopes:     []string{"Zone:Zone:Read", "Zone:DNS:Edit"},
		DocURL:     "https://developers.cloudflare.com/api/resources/user/subresources/tokens/methods/verify/",
		KeyPageURL: "https://dash.cloudflare.com/profile/api-tokens",
		CredFields: []string{"token"},
	},
	{
		ID: "route53", Name: "Amazon Route 53",
		Steps:      []string{"Create an IAM user or role for Levelrail.", "Attach a policy that allows listing hosted zones, listing and changing record sets, and reading changes.", "Create an access key and copy the key id and secret."},
		Scopes:     []string{"route53:ListHostedZones", "route53:ListResourceRecordSets", "route53:ChangeResourceRecordSets", "route53:GetChange"},
		DocURL:     "https://docs.aws.amazon.com/Route53/latest/APIReference/",
		KeyPageURL: "https://console.aws.amazon.com/iam/home#/security_credentials",
		CredFields: []string{"access_key_id", "secret_access_key", "region", "hosted_zone_id"},
	},
	{
		ID: "googleclouddns", Name: "Google Cloud DNS",
		Steps:      []string{"Create a service account in the project that holds the zones.", "Give it a role that can edit DNS records, such as DNS Administrator.", "Create a JSON key and pass its file to Levelrail."},
		Scopes:     []string{"roles/dns.admin"},
		DocURL:     "https://cloud.google.com/dns/docs/reference/v1",
		KeyPageURL: "https://console.cloud.google.com/iam-admin/serviceaccounts",
		CredFields: []string{"service_account_json"},
	},
	{
		ID: "digitalocean", Name: "DigitalOcean",
		Steps:      []string{"Open the API page and generate a personal access token.", "Give it access to Domains and write permission.", "Copy the token once; it is not shown again."},
		Scopes:     []string{},
		DocURL:     "https://docs.digitalocean.com/reference/api/api-reference/",
		KeyPageURL: "https://cloud.digitalocean.com/account/api/tokens",
		CredFields: []string{"token"},
	},
	{
		ID: "hetzner", Name: "Hetzner",
		Steps:      []string{"Create a DNS API token in your Hetzner account.", "Hetzner has announced the retirement of its standalone DNS API. If the token is rejected, check whether your zones moved to the Hetzner Console."},
		Scopes:     []string{},
		DocURL:     "https://docs.hetzner.com/networking/dns/migration-to-hetzner-console/features-and-differences/",
		KeyPageURL: "https://console.hetzner.cloud",
		CredFields: []string{"token"},
	},
	{
		ID: "azure", Name: "Azure DNS",
		Steps:      []string{"Register an application and create a client secret.", "Assign it the DNS Zone Contributor role on the resource group that holds the zones.", "Put tenant_id, client_id, client_secret, subscription_id and resource_group in a JSON file."},
		Scopes:     []string{"DNS Zone Contributor"},
		DocURL:     "https://learn.microsoft.com/azure/dns/",
		KeyPageURL: "https://portal.azure.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade",
		CredFields: []string{"tenant_id", "client_id", "client_secret", "subscription_id", "resource_group"},
	},
	{
		ID: "porkbun", Name: "Porkbun",
		Steps:      []string{"Create an API key and secret in the account.", "Switch on API access for each domain you want managed; this setting is per domain.", "Pass the key and secret as key:secret."},
		Scopes:     []string{},
		DocURL:     "https://kb.porkbun.com/article/190-getting-started-with-the-porkbun-api",
		KeyPageURL: "https://porkbun.com/account/api",
		CredFields: []string{"api_key", "secret_key"},
	},
	{
		ID: "desec", Name: "deSEC",
		Steps:      []string{"Create a token in the deSEC account.", "Copy the token once; it is not shown again."},
		Scopes:     []string{},
		DocURL:     "https://desec.readthedocs.io/en/latest/dns/rrsets.html",
		KeyPageURL: "https://desec.io/tokens",
		CredFields: []string{"token"},
	},
	{
		ID: "godaddy", Name: "GoDaddy",
		Steps:      []string{"Create a production API key and secret in the developer portal.", "Use a key from the account that owns the domains.", "Pass the key and secret as key:secret."},
		Scopes:     []string{},
		DocURL:     "https://developer.godaddy.com/doc/endpoint/domains",
		KeyPageURL: "https://developer.godaddy.com/keys",
		CredFields: []string{"key", "secret"},
	},
	{
		ID: "ovh", Name: "OVHcloud",
		Steps:      []string{"Create an application on the OVHcloud API page to get an application key and secret.", "Request a consumer key with GET on /domain/zone, and GET, POST, PUT and DELETE on /domain/zone/*.", "Pass the credential as appkey:appsecret:consumerkey, or as ca:appkey:appsecret:consumerkey or us:appkey:appsecret:consumerkey for those regions."},
		Scopes:     []string{"GET /domain/zone", "GET /domain/zone/*", "POST /domain/zone/*", "PUT /domain/zone/*", "DELETE /domain/zone/*"},
		DocURL:     "https://help.ovhcloud.com/csm/en-api-getting-started-ovhcloud-api",
		KeyPageURL: "https://api.ovh.com/createToken/",
		CredFields: []string{"application_key", "application_secret", "consumer_key"},
	},
	{
		ID: "infomaniak", Name: "Infomaniak",
		Steps:      []string{"Open the Infomaniak API token page and create a token.", "Give it the domain:read, dns:read and dns:write scopes.", "Paste the token as the credential."},
		Scopes:     []string{"domain:read", "dns:read", "dns:write"},
		DocURL:     "https://developer.infomaniak.com/docs/api/get/2/zones/%7Bzone%7D/records",
		KeyPageURL: "https://manager.infomaniak.com/v3/infomaniak-api",
		CredFields: []string{"token"},
	},
	{
		ID: "namecheap", Name: "Namecheap", Status: StatusBeta, StatusNote: "Not yet verified against a live account.",
		Steps:       []string{"Enable API access on the account's API access page and copy the API key.", "Add this server's public IPv4 address to the API allowlist; Namecheap only accepts calls from listed addresses.", "Pass the credential as apiuser:apikey:clientip, where clientip is that allowlisted address.", "The domain must use Namecheap DNS for records to be editable."},
		Scopes:      []string{},
		IPAllowlist: true,
		Eligibility: "Production API access has account requirements set by Namecheap. See its API page for the current ones.",
		DocURL:      "https://www.namecheap.com/support/api/intro/",
		KeyPageURL:  "https://ap.www.namecheap.com/settings/tools/apiaccess/",
		CredFields:  []string{"api_user", "api_key", "client_ip"},
	},
}

// ProviderHelpFor returns the help entry of one provider.
func ProviderHelpFor(id string) (ProviderHelp, bool) {
	// ref: 2ab645436c7b
	for _, h := range DNSProviderHelp {
		if h.ID == id {
			return h, true
		}
	}
	return ProviderHelp{}, false
}

func init() {
	for i := range DNSProviderHelp {
		if DNSProviderHelp[i].Status == "" {
			DNSProviderHelp[i].Status = StatusStable
		}
	}
}
