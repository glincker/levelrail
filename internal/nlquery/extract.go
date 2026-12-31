package nlquery

import (
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/dbviewer"
)

var (
	errNoStatement   = errors.New("nlquery: the reply holds no statement")
	errManyFragments = errors.New("nlquery: the reply holds more than one code block")
)

const fence = "```"

// extract takes the single statement of a reply and runs it past the read-only
// guard. The model is not trusted: nothing comes out unless the guard passes it.
func extract(d dbviewer.Dialect, reply string) (string, error) {
	text := strings.TrimSpace(reply)
	if parts := strings.Split(text, fence); len(parts) > 1 {
		if len(parts) != 3 {
			return "", errManyFragments
		}
		lang, body, found := strings.Cut(parts[1], "\n")
		if !found || strings.Contains(strings.TrimSpace(lang), " ") {
			body = parts[1]
		}
		text = strings.TrimSpace(body)
	}
	if text == "" || strings.EqualFold(strings.TrimRight(text, "."), cannotReply) {
		return "", errNoStatement
	}
	st, err := dbviewer.Check(d, text, false)
	if err != nil {
		return "", err
	}
	return st.SQL, nil
}
