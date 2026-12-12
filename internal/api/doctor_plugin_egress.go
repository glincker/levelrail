package api

import "context"

// doctorCheckPluginEgress warns when plugins.egress_mode is proxy but the sidecar image is unset, which keeps networked plugins down.
func (rt *Router) doctorCheckPluginEgress(context.Context) doctorCheckResource {
	// ref: 234747fdcea7
	const code, name = "plugin_egress", "Plugin egress proxy"
	if rt.plugins == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "the plugin runtime is not running"}
	}
	mode, usable := rt.plugins.EgressSidecarStatus()
	switch {
	case mode != "proxy":
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "plugins.egress_mode is open, plugins that declare hosts reach the whole internet"}
	case !usable:
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, DocsPath: "/plugins#restricting-plugin-egress",
			Message: "plugins.egress_mode is proxy but no sidecar image is set, so plugins that need the network stay down; set the image or change the plugins.egress_mode setting to open"}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "plugins.egress_mode is proxy and the sidecar image is set"}
}
