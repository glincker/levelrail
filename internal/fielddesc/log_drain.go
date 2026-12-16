package fielddesc

// LogDrain is the resource name of an app log drain.
const LogDrain = "log-drains"

func init() {
	id := func(n string) (string, string) {
		return "integrations:fields.logDrain." + n + ".label", "integrations:fields.logDrain." + n + ".help"
	}
	http := []Condition{{Field: "type", Equals: []string{"http"}}}
	syslog := []Condition{{Field: "type", Equals: []string{"syslog"}}}
	splunk := []Condition{{Field: "type", Equals: []string{"splunk"}}}
	elastic := []Condition{{Field: "type", Equals: []string{"elasticsearch"}}}
	tl, th := id("type")
	hl, hh := id("target_http")
	sl, sh := id("target_syslog")
	spl, sph := id("target_splunk")
	esl, esh := id("target_elasticsearch")
	xl, xh := id("index_elasticsearch")
	ul, uh := id("username")
	cl, ch := id("credential")
	kl, kh := id("token")
	il, ih := id("index")
	nl, nh := id("header_name")
	vl, vh := id("header_value")
	el, eh := id("enabled")
	Register(Resource{Name: LogDrain, Docs: Docs{File: "log-drain-fields.md", Title: "Log drain fields", Description: "Every field of an app log drain with its type, requirement, visibility rule and CLI flag."}, Fields: []Field{
		{ID: "type", Key: "type", Type: TypeSelect, LabelKey: tl, HelpKey: th, Default: "http", Options: []string{"http", "syslog", "splunk", "elasticsearch"}, Required: true, Flag: "type", Doc: "sink type, http, syslog, splunk or elasticsearch (also serves OpenSearch)"},
		{ID: "target_http", Key: "target", Type: TypeString, LabelKey: hl, HelpKey: hh, Required: true, ShowWhen: http, Flag: "target", Doc: "HTTP URL that receives the log stream"},
		{ID: "target_syslog", Key: "target", Type: TypeString, LabelKey: sl, HelpKey: sh, ShowWhen: syslog, Doc: "syslog network://host:port, empty for local syslog"},
		{ID: "target_splunk", Key: "target", Type: TypeString, LabelKey: spl, HelpKey: sph, Required: true, ShowWhen: splunk, Doc: "Splunk HEC endpoint URL, the event path is added when missing"},
		{ID: "target_elasticsearch", Key: "target", Type: TypeString, LabelKey: esl, HelpKey: esh, Required: true, ShowWhen: elastic, Doc: "Elasticsearch or OpenSearch base URL, the bulk path is added when missing"},
		{ID: "username", Key: "username", Type: TypeString, LabelKey: ul, HelpKey: uh, ShowWhen: elastic, Flag: "username", Doc: "basic auth user; leave empty to send the credential as an API key"},
		{ID: "credential", Key: "token", Type: TypeSecret, LabelKey: cl, HelpKey: ch, Secret: true, ShowWhen: elastic, Doc: "the password (with a username) or the API key, set with --token-file, stored encrypted and never shown again; blank keeps the stored value"},
		{ID: "index_elasticsearch", Key: "index", Type: TypeString, LabelKey: xl, HelpKey: xh, ShowWhen: elastic, Doc: "index or data stream name, set with --index (the index template name), a date token in curly braces becomes the UTC day; empty uses a brand default"},
		{ID: "token", Key: "token", Type: TypeSecret, LabelKey: kl, HelpKey: kh, Secret: true, ShowWhen: splunk, Flag: "token-file", FlagFile: true, Doc: "file holding the HEC token, or the Elasticsearch password or API key; stored encrypted and never shown again; blank keeps the stored value"},
		{ID: "index", Key: "index", Type: TypeString, LabelKey: il, HelpKey: ih, ShowWhen: splunk, Flag: "index", Doc: "optional Splunk index for the events"},
		{ID: "header_name", Key: "header_name", Type: TypeString, LabelKey: nl, HelpKey: nh, ShowWhen: http, Flag: "header-name", Doc: "optional HTTP header name sent with every batch, e.g. Authorization"},
		{ID: "header_value", Key: "header_value", Type: TypeSecret, LabelKey: vl, HelpKey: vh, Secret: true, ShowWhen: http, Flag: "header-value-file", FlagFile: true, Doc: "file holding the header value, stored encrypted and never shown again; blank keeps the stored value"},
		{ID: "enabled", Key: "enabled", Type: TypeBool, LabelKey: el, HelpKey: eh, Default: "true", FormOnly: true, Doc: "forwarding on or paused (CLI: --disabled pauses it)"},
	}})
}
