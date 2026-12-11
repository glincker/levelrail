package clistyle

// LogoContext is where the caller is about to print.
type LogoContext int

// Print contexts the caller can report.
const (
	CtxOther      LogoContext = iota // any other command, never shows
	CtxFirstRun                      // setup or the first command ever run
	CtxVersion                       // the version verb
	CtxVersionFlg                    // --version, never shows
	CtxUpdateDone                    // after a successful update
	CtxHelp                          // bare or top level help
)

// LogoState is everything the decision needs. The caller reads files and env.
type LogoState struct {
	Context        LogoContext
	JSON           bool
	CI             bool
	IsTTY          bool
	NoBanner       bool   // --no-banner or LEVELRAIL_NO_BANNER
	FirstRunDone   bool   // a banner or setup already ran on this machine
	LastLogoShown  string // version the post update logo was last shown for
	CurrentVersion string
}

// ShowLogo reports whether to print a logo and which size.
func ShowLogo(s LogoState) (LogoSize, bool) {
	if s.JSON || s.CI || !s.IsTTY || s.NoBanner {
		return LogoCompact, false
	}
	switch s.Context {
	case CtxFirstRun:
		return LogoMedium, !s.FirstRunDone
	case CtxVersion, CtxHelp:
		return LogoCompact, true
	case CtxUpdateDone:
		return LogoCompact, s.CurrentVersion != "" && s.LastLogoShown != s.CurrentVersion
	}
	return LogoCompact, false
}
