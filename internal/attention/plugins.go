package attention

// Plugin item kinds. The server builds these from stored plugin and index state.
const (
	KindPluginDown          = "plugin_down"
	KindPluginKeyUntrusted  = "plugin_key_untrusted"
	KindPluginSourceFailing = "plugin_source_failing"
	KindPluginUpdates       = "plugin_updates"
)

// ref: 19f0cc377b52
