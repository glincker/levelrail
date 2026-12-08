package dbviewer

import (
	"fmt"
	"regexp"
	"strings"
)

func wordSet(s string) map[string]bool {
	// ref: 54b0ad693d90
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// Only these may be followed by "(". Anything else is refused, which covers
// every table function that reaches files, URLs, hosts or other databases.
var clickhouseKeywords = wordSet(`all and any array as between by case distinct else except exists explain
	filter from global having in intersect interval is join like limit map not on or over prewhere
	select then tuple union using values when where with describe desc table`)

var clickhouseAggregates = wordSet(`count sum min max avg any anylast argmin argmax uniq uniqexact
	uniqcombined uniqhll12 grouparray groupuniqarray grouparraysample quantile quantiles quantileexact
	quantiletiming quantiletdigest median topk summap stddevpop stddevsamp varpop varsamp corr
	covarpop covarsamp entropy windowfunnel retention sequencematch sequencecount histogram`)

var clickhouseCombinators = []string{"if", "array", "state", "merge", "distinct", "ordefault", "ornull"}

var clickhouseFunctions = wordSet(`
	abs round floor ceil ceiling trunc sqrt cbrt exp log ln log2 log10 pow power sign greatest least
	intdiv intdivorzero modulo moduloorzero plus minus multiply divide negate gcd lcm
	length lengthutf8 empty notempty lower upper lowerutf8 upperutf8 concat concatwithseparator
	substring substringutf8 substr mid left right leftpad rightpad trim trimleft trimright trimboth
	reverse repeat replace replaceall replaceone replaceregexpall replaceregexpone position
	positioncaseinsensitive positionutf8 positioncaseinsensitiveutf8 splitbychar splitbystring
	arraystringconcat startswith endswith match extract extractall like ilike notlike format
	hex unhex base64encode base64decode md5 sha1 sha256 siphash64 cityhash64 xxhash64 farmhash64
	tostring tofixedstring toint8 toint16 toint32 toint64 toint128 toint256 touint8 touint16 touint32
	touint64 touint128 touint256 tofloat32 tofloat64 todecimal32 todecimal64 todecimal128 todate
	todate32 todatetime todatetime64 touuid tobool toipv4 toipv6 totypename cast accuratecast
	accuratecastornull toint64ornull toint64orzero tofloat64ornull tofloat64orzero todateornull
	todatetimeornull parsedatetimebesteffort parsedatetimebesteffortornull
	now now64 today yesterday toyear toquarter tomonth todayofmonth todayofweek todayofyear tohour
	tominute tosecond tounixtimestamp fromunixtimestamp tostartofsecond tostartofminute
	tostartoffiveminutes tostartoffifteenminutes tostartofhour tostartofday tostartofweek
	tostartofmonth tostartofquarter tostartofyear tomonday toyyyymm toyyyymmdd toyyyymmddhhmmss
	totimezone datediff date_diff datetrunc date_trunc dateadd datesub date_add date_sub adddays
	addhours addminutes addseconds addweeks addmonths addyears subtractdays subtracthours
	subtractminutes subtractseconds subtractweeks subtractmonths subtractyears formatdatetime
	tointervalsecond tointervalminute tointervalhour tointervalday tointervalweek tointervalmonth
	if multiif ifnull nullif coalesce isnull isnotnull assumenotnull tonullable
	array arrayjoin arraymap arrayfilter arraysort arrayreversesort arraydistinct arrayuniq
	arrayconcat arrayslice arrayelement arraysum arraycount arrayexists arrayall arrayfirst
	arrayenumerate arrayreverse arraycompact arrayflatten has hasall hasany indexof countequal range
	tuple tupleelement map mapkeys mapvalues mapcontains
	jsonextract jsonextractstring jsonextractint jsonextractfloat jsonextractbool jsonextractraw
	jsonextractkeys jsonhas jsonlength jsontype simplejsonextractstring simplejsonextractint
	domain domainwithoutwww protocol path pathfull querystring extracturlparameter topleveldomain
	row_number rank dense_rank lag lead laginframe leadinframe first_value last_value nth_value
	runningdifference neighbor rownumberinallblocks
	formatreadablesize formatreadablequantity formatreadabletimedelta bar rand rand64
	generateuuidv4 version uptime currentdatabase currentuser timezone numbers`)

func clickhouseCallable(w string) bool {
	if clickhouseKeywords[w] || clickhouseFunctions[w] {
		return true
	}
	for {
		if clickhouseAggregates[w] {
			return true
		}
		trimmed := w
		for _, s := range clickhouseCombinators {
			if rest, ok := strings.CutSuffix(w, s); ok && rest != "" {
				trimmed = rest
				break
			}
		}
		if trimmed == w {
			return false
		}
		w = trimmed
	}
}

// clickhouseDeniedWords lift limits, redirect output or modify data.
var clickhouseDeniedWords = wordSet(`settings into outfile infile insert update delete alter drop
	truncate attach detach rename grant revoke system kill optimize function`)

var clickhouseShowTargets = wordSet(`databases tables columns fields indexes indices index keys`)

var clickhouseShowCreate = wordSet(`table view database`)

var clickhouseNumber = regexp.MustCompile(`^(0[xX][0-9a-fA-F]+|[0-9]+(\.[0-9]*)?([eE][0-9]*)?)$`)

const clickhousePunct = "()[],.;+-*/%=<>!?:|"

// lexClickHouse is deliberately narrow: comments, heredocs, braces and non
// ASCII outside quotes are refused, so the guard and server cannot disagree.
func lexClickHouse(s string) ([]token, error) {
	var toks []token
	i, n := 0, len(s)
	for i < n {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '\'' || c == '"' || c == '`':
			end, err := skipQuoted(s, i, c)
			if err != nil {
				return nil, err
			}
			if c == '\'' {
				toks = append(toks, token{tokString, s[i:end], i})
			} else {
				toks = append(toks, token{tokIdent, s[i+1 : end-1], i})
			}
			i = end
		case c < 0x80 && isIdentStart(c) || c >= '0' && c <= '9':
			j := i + 1
			digit := c >= '0' && c <= '9'
			for j < n && (s[j] < 0x80 && isIdentPart(s[j]) && s[j] != '$' || digit && s[j] == '.') {
				j++
			}
			if !digit {
				toks = append(toks, token{tokWord, strings.ToLower(s[i:j]), i})
			} else if clickhouseNumber.MatchString(s[i:j]) {
				toks = append(toks, token{tokNumber, s[i:j], i})
			} else {
				return nil, fmt.Errorf("%w: malformed number", ErrDenied)
			}
			i = j
		case i+1 < n && (s[i:i+2] == "--" || s[i:i+2] == "/*" || s[i:i+2] == "//"):
			return nil, fmt.Errorf("%w: comments are not supported for ClickHouse", ErrDenied)
		case strings.IndexByte(clickhousePunct, c) >= 0:
			toks = append(toks, token{tokPunct, string(c), i})
			i++
		default:
			return nil, fmt.Errorf("%w: unsupported character", ErrDenied)
		}
	}
	return toks, nil
}

func checkClickHouse(sql string, allowWrites bool) (Statement, error) {
	if allowWrites {
		return Statement{}, errClickHouseReadOnly
	}
	toks, err := lexClickHouse(sql)
	if err != nil {
		return Statement{}, err
	}
	body, text := toks, sql
	for i, t := range toks {
		if t.kind == tokPunct && t.text == ";" {
			if i != len(toks)-1 {
				return Statement{}, ErrMultiStatement
			}
			body, text = toks[:i], sql[:t.start]
		}
	}
	if len(body) == 0 {
		return Statement{}, ErrEmpty
	}
	first := body[0]
	if first.kind != tokWord || !readFirst[first.text] || first.text == "table" || first.text == "values" {
		return Statement{}, fmt.Errorf("%w: %s", ErrNotAllowed, first.text)
	}
	if first.text == "show" && !clickhouseShowAllowed(body[1:]) {
		return Statement{}, fmt.Errorf("%w: this SHOW statement", ErrNotAllowed)
	}
	for i, t := range body {
		if t.kind == tokWord {
			called := i+1 < len(body) && body[i+1].kind == tokPunct && body[i+1].text == "("
			if clickhouseDeniedWords[t.text] || t.text == "format" && !called {
				return Statement{}, fmt.Errorf("%w: %s", ErrDenied, t.text)
			}
		}
		// Quoting must not reach the system database, which holds query text and users.
		quoted := t.kind == tokIdent && strings.EqualFold(t.text, "system")
		if quoted || first.text == "show" && t.kind == tokString && strings.EqualFold(t.text, "'system'") {
			return Statement{}, fmt.Errorf("%w: system", ErrDenied)
		}
		if t.kind != tokPunct || t.text != "(" || i == 0 {
			continue
		}
		switch prev := body[i-1]; {
		case prev.kind == tokPunct:
		case prev.kind == tokWord && clickhouseCallable(prev.text):
		default:
			return Statement{}, fmt.Errorf("%w: function %s", ErrDenied, strings.ToLower(prev.text))
		}
	}
	return Statement{SQL: strings.TrimSpace(text), Kind: kindOf(first.text), Fingerprint: fingerprint(body), First: first.text}, nil
}

func clickhouseShowAllowed(rest []token) bool {
	if len(rest) > 0 && rest[0].text == "full" {
		rest = rest[1:]
	}
	if len(rest) == 0 || rest[0].kind != tokWord {
		return false
	}
	if rest[0].text == "create" {
		return len(rest) > 2 && rest[1].kind == tokWord && clickhouseShowCreate[rest[1].text]
	}
	return clickhouseShowTargets[rest[0].text]
}
