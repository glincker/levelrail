package search

import (
	"embed"
	"encoding/json"
	"path"
	"strings"
	"unicode/utf8"
)

// Verb is the canonical action a query asks for.
type Verb string

// Verbs.
const (
	VerbDeploy   Verb = "deploy"
	VerbRestart  Verb = "restart"
	VerbStart    Verb = "start"
	VerbStop     Verb = "stop"
	VerbRollback Verb = "rollback"
	VerbAdd      Verb = "add"
	VerbRemove   Verb = "remove"
	VerbCreate   Verb = "create"
	VerbBackup   Verb = "backup"
	VerbLogs     Verb = "logs"
	VerbShow     Verb = "show"
	// VerbDiagnose is the question intent, as in "why is X down".
	VerbDiagnose Verb = "diagnose"
)

// State is a condition a query filters or asks about.
type State string

// States.
const (
	StateFailing State = "failing"
	StateFailed  State = "failed"
	StateRunning State = "running"
	StateStopped State = "stopped"
)

// TimeRange counts whole days back from today; Days 0 means open ended.
type TimeRange struct {
	Back int `json:"back"`
	Days int `json:"days,omitempty"`
}

// Lexicon is the word data of one locale; the JSON files are its source so other clients can reuse them.
type Lexicon struct {
	Stopwords []string          `json:"stopwords"`
	Phrases   map[string]string `json:"phrases"`
	Verbs     map[string]Verb   `json:"verbs"`
	States    map[string]State  `json:"states"`
	Kinds     map[string]Kind   `json:"kinds"`
	// Plurals are the app and database nouns that mean several resources.
	Plurals []string             `json:"plurals"`
	Time    map[string]TimeRange `json:"time"`
}

//go:embed lexicon/*.json
var lexiconFS embed.FS

const baseLocale = "en"

// compiled is a locale merged over English, with lookup helpers.
type compiled struct {
	Lexicon
	stop   map[string]bool
	plural map[string]bool
	// cjk holds the unspaced-script words; maxCJK is the longest in runes.
	cjk    map[string]bool
	maxCJK int
}

var lexicons = loadLexicons()

// stopwordSet is English only, for the scope-syntax parser that has no locale.
var stopwordSet = lexicons[baseLocale].stop

// The files are embedded, so a read or decode error is a build defect.
func readLexicon(name string) Lexicon {
	// ref: 4979f06f48c4
	raw, err := lexiconFS.ReadFile(path.Join("lexicon", name))
	if err != nil {
		panic("search: lexicon " + name + ": " + err.Error())
	}
	var l Lexicon
	if err := json.Unmarshal(raw, &l); err != nil {
		panic("search: lexicon " + name + ": " + err.Error())
	}
	return l
}

func loadLexicons() map[string]*compiled {
	entries, err := lexiconFS.ReadDir("lexicon")
	if err != nil {
		panic("search: lexicon: " + err.Error())
	}
	base := readLexicon(baseLocale + ".json")
	out := make(map[string]*compiled, len(entries))
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".json")
		c := &compiled{Lexicon: Lexicon{
			Phrases: map[string]string{}, Verbs: map[string]Verb{}, States: map[string]State{},
			Kinds: map[string]Kind{}, Time: map[string]TimeRange{},
		}, stop: map[string]bool{}, plural: map[string]bool{}, cjk: map[string]bool{}}
		c.merge(base)
		if name != baseLocale {
			c.merge(readLexicon(e.Name()))
		}
		out[name] = c
	}
	return out
}

func (c *compiled) merge(l Lexicon) {
	c.Stopwords = append(c.Stopwords, l.Stopwords...)
	for _, w := range l.Stopwords {
		c.stop[w] = true
		c.addCJK(w)
	}
	for _, w := range l.Plurals {
		c.plural[w] = true
	}
	for k, v := range l.Phrases {
		c.Phrases[k] = v
	}
	for k, v := range l.Verbs {
		c.Verbs[k] = v
		c.addCJK(k)
	}
	for k, v := range l.States {
		c.States[k] = v
		c.addCJK(k)
	}
	for k, v := range l.Kinds {
		c.Kinds[k] = v
		c.addCJK(k)
	}
	for k, v := range l.Time {
		c.Time[k] = v
		c.addCJK(k)
	}
}

func (c *compiled) addCJK(w string) {
	if !hasCJK(w) {
		return
	}
	c.cjk[w] = true
	c.maxCJK = max(c.maxCJK, utf8.RuneCountInString(w))
}

// lexiconFor resolves a locale tag, falling back by language and then to English.
func lexiconFor(locale string) *compiled {
	if c, ok := lexicons[locale]; ok {
		return c
	}
	lang, _, _ := strings.Cut(strings.ToLower(locale), "-")
	for name, c := range lexicons {
		if l, _, _ := strings.Cut(name, "-"); l == lang {
			return c
		}
	}
	return lexicons[baseLocale]
}
