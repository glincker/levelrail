package adopt

import "slices"

func hasNote(notes []Note, code string) bool {
	// ref: 9ef53cd8c790
	return slices.ContainsFunc(notes, func(n Note) bool { return n.Code == code })
}

// suggest picks the cautious choice: manage only what can be adopted without data or host surprises.
func suggest(c Candidate) (Choice, string) {
	running := slices.ContainsFunc(c.Containers, func(v Container) bool { return v.State == "running" })
	switch {
	case hasNote(c.Risks, "other_platform"):
		return ChoiceWatch, "other_platform"
	case hasNote(c.Unknowns, "host_tool"):
		return ChoiceWatch, "host_tool"
	case hasNote(c.Unknowns, "one_off"):
		return ChoiceIgnore, "one_off"
	case !running:
		return ChoiceIgnore, "not_running"
	case c.Kind == KindDatabase:
		return ChoiceWatch, "database_data"
	case c.Kind == KindCompose:
		return ChoiceManage, "compose_project"
	case c.Kind == KindApp:
		return ChoiceManage, "web_app"
	case hasNote(c.Unknowns, "image_id_only"):
		return ChoiceWatch, "image_id_only"
	default:
		return ChoiceWatch, "no_ports"
	}
}
