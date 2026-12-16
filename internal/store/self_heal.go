package store

// Self-heal override values and the places an effective value can come from.
const (
	SelfHealOn      = "on"
	SelfHealOff     = "off"
	SelfHealInherit = "inherit"

	SelfHealFromOverride = "override"
	SelfHealFromSpec     = "app_spec"
	SelfHealFromInstance = "instance_default"
)

// ResolveSelfHeal applies the precedence: operator override, then app spec, then instance default.
func ResolveSelfHeal(h *ServiceHealth, instanceDefault bool) (enabled bool, source string) {
	// ref: a54126bc8ac6
	switch {
	case h == nil:
	case h.SelfHealOverride == SelfHealOn:
		return true, SelfHealFromOverride
	case h.SelfHealOverride == SelfHealOff:
		return false, SelfHealFromOverride
	case h.SelfHealOff:
		return false, SelfHealFromSpec
	case h.SelfHealOn:
		return true, SelfHealFromSpec
	}
	return instanceDefault, SelfHealFromInstance
}
