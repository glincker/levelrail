package search

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// DB is the slice of *sql.DB the service uses.
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// candidateLimit is the most authorized rows one query ranks, and the size of the first index page.
const candidateLimit = 500

func docHash(d Doc) string {
	h := sha256.New()
	for _, s := range []string{string(d.Kind), d.Title, d.Body, strings.Join(d.Tags, "|"), d.App, d.Env, d.Node,
		d.Prefix, d.Name, d.Ability, d.Href, d.ActionID, fmt.Sprint(d.Confirm), fmt.Sprint(d.UpdatedAt.Unix())} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func tagColumn(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return "|" + strings.ToLower(strings.Join(tags, "|")) + "|"
}

// replaceKind makes the index hold exactly docs for kind, touching only rows
// whose content changed.
func replaceKind(ctx context.Context, db DB, kind Kind, docs []Doc) error {
	for _, d := range docs {
		if d.Kind != kind {
			return fmt.Errorf("search: provider %q produced a %q doc", kind, d.Kind)
		}
		if err := d.Validate(); err != nil {
			return err
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("search: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	existing := map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT ref, hash FROM search_docs WHERE kind = ?`, string(kind))
	if err != nil {
		return fmt.Errorf("search: list existing: %w", err)
	}
	for rows.Next() {
		var ref, hash string
		if err := rows.Scan(&ref, &hash); err != nil {
			_ = rows.Close()
			return fmt.Errorf("search: scan existing: %w", err)
		}
		existing[ref] = hash
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("search: read existing: %w", err)
	}
	_ = rows.Close()

	seen := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		seen[d.Ref] = struct{}{}
		h := docHash(d)
		if existing[d.Ref] == h {
			continue
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO search_docs
			(ref, kind, title, body, tags, app, env, node, prefix, name, ability, confirm, href, action_id, updated_at, hash)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(ref) DO UPDATE SET kind=excluded.kind, title=excluded.title, body=excluded.body,
			tags=excluded.tags, app=excluded.app, env=excluded.env, node=excluded.node, prefix=excluded.prefix,
			name=excluded.name, ability=excluded.ability, confirm=excluded.confirm, href=excluded.href,
			action_id=excluded.action_id, updated_at=excluded.updated_at, hash=excluded.hash`,
			d.Ref, string(d.Kind), d.Title, d.Body, tagColumn(d.Tags), strings.ToLower(d.App), strings.ToLower(d.Env),
			strings.ToLower(d.Node), d.Prefix, d.Name, d.Ability, boolInt(d.Confirm), d.Href, d.ActionID,
			d.UpdatedAt.Unix(), h)
		if err != nil {
			return fmt.Errorf("search: upsert %q: %w", d.Ref, err)
		}
	}
	for ref := range existing {
		if _, ok := seen[ref]; ok {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM search_docs WHERE ref = ?`, ref); err != nil {
			return fmt.Errorf("search: delete %q: %w", ref, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("search: commit: %w", err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type candidate struct {
	doc       Doc
	relevance float64
	// loose marks a typo match.
	loose bool
}

func likeArg(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.ToLower(s)) + "%"
}

func ftsPhrase(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

// fetchCandidates returns one page of the best-ranked raw rows for q. It is deliberately
// unexported: the only reader of the index is Service.Search, which filters
// through the Authorizer before ranking.
func fetchCandidates(ctx context.Context, db DB, q Query, kind Kind, mode matchMode, offset, size int) ([]candidate, error) {
	var (
		where []string
		args  []any
	)
	var long, short []string
	for _, t := range q.Text {
		if len([]rune(t)) >= 3 {
			long = append(long, t)
		} else {
			short = append(short, t)
		}
	}
	sel := `SELECT d.ref, d.kind, d.title, d.body, d.tags, d.app, d.env, d.node, d.prefix, d.name, d.ability, d.confirm, d.href, d.action_id, d.updated_at`
	from := ` FROM search_docs d`
	order := ` ORDER BY d.updated_at DESC, d.id`
	if len(long) > 0 {
		sel += `, bm25(search_docs_fts, 5.0, 1.0)`
		from = ` FROM search_docs_fts JOIN search_docs d ON d.id = search_docs_fts.rowid`
		order = ` ORDER BY bm25(search_docs_fts, 5.0, 1.0), d.id`
		var phrases, typos []string
		for _, t := range long {
			if mode == matchLoose && typoable(t) {
				typos = append(typos, t)
			} else {
				phrases = append(phrases, ftsPhrase(t))
			}
		}
		if len(typos) > 0 {
			phrases = append(phrases, "("+strings.Join(trigramPhrases(typos), " OR ")+")")
		}
		where = append(where, `search_docs_fts MATCH ?`)
		args = append(args, strings.Join(phrases, " AND "))
	} else {
		sel += `, 0.0`
	}
	for _, t := range short {
		where = append(where, `(lower(d.title) LIKE ? ESCAPE '\' OR lower(d.body) LIKE ? ESCAPE '\')`)
		args = append(args, likeArg(t), likeArg(t))
	}
	if q.App != "" {
		where = append(where, `(d.app LIKE ? ESCAPE '\' OR (d.kind = 'app' AND lower(d.name) LIKE ? ESCAPE '\'))`)
		args = append(args, likeArg(q.App), likeArg(q.App))
	}
	if q.Env != "" {
		where = append(where, `d.env LIKE ? ESCAPE '\'`)
		args = append(args, likeArg(q.Env))
	}
	if q.Node != "" {
		where = append(where, `(d.node LIKE ? ESCAPE '\' OR (d.kind = 'node' AND lower(d.name) LIKE ? ESCAPE '\'))`)
		args = append(args, likeArg(q.Node), likeArg(q.Node))
	}
	if q.Tag != "" {
		where = append(where, `d.tags LIKE ? ESCAPE '\'`)
		args = append(args, "%|"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q.Tag))+"|%")
	}
	if kind != "" {
		where = append(where, `d.kind = ?`)
		args = append(args, string(kind))
	}
	if ids := otherVerbActions(q.verb); len(ids) > 0 {
		where = append(where, `d.action_id NOT IN (?`+strings.Repeat(",?", len(ids)-1)+`)`)
		for _, id := range ids {
			args = append(args, id)
		}
	}
	if q.status != "" {
		// The provider writes the status as the first word of a deployment's body.
		where = append(where, `d.body LIKE ? ESCAPE '\'`)
		args = append(args, q.status+"%")
	}
	if !q.since.IsZero() {
		where = append(where, `d.updated_at >= ?`)
		args = append(args, q.since.Unix())
	}
	if !q.until.IsZero() {
		where = append(where, `d.updated_at < ?`)
		args = append(args, q.until.Unix())
	}
	query := sel + from
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	query += order + ` LIMIT ? OFFSET ?`
	args = append(args, size, offset)

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search: query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []candidate
	for rows.Next() {
		var (
			c       candidate
			kindStr string
			tags    string
			confirm int
			updated int64
			bm      float64
		)
		d := &c.doc
		if err := rows.Scan(&d.Ref, &kindStr, &d.Title, &d.Body, &tags, &d.App, &d.Env, &d.Node, &d.Prefix, &d.Name,
			&d.Ability, &confirm, &d.Href, &d.ActionID, &updated, &bm); err != nil {
			return nil, fmt.Errorf("search: scan: %w", err)
		}
		d.Kind = Kind(kindStr)
		d.Confirm = confirm != 0
		d.UpdatedAt = time.Unix(updated, 0)
		d.Tags = splitTags(tags)
		c.relevance, c.loose = 1, mode == matchLoose
		if len(long) > 0 {
			c.relevance = max(-bm, 0.01)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search: rows: %w", err)
	}
	return out, nil
}

type matchMode int

const (
	matchStrict matchMode = iota
	matchLoose
)

func splitTags(col string) []string {
	col = strings.Trim(col, "|")
	if col == "" {
		return nil
	}
	return strings.Split(col, "|")
}

// sharesEnoughTrigrams drops a near miss that has only a stray fragment of a long word, such as
// "val" in both a pasted value and "Approval". Every typoable term needs a quarter of its trigrams.
func sharesEnoughTrigrams(terms []string, d Doc) bool {
	text := strings.ToLower(d.Title + " " + d.Body)
	for _, t := range terms {
		if !typoable(t) {
			continue
		}
		grams := trigramPhrases([]string{t})
		shared := 0
		for _, g := range grams {
			if strings.Contains(text, strings.ReplaceAll(strings.Trim(g, `"`), `""`, `"`)) {
				shared++
			}
		}
		if shared < len(grams)/4 {
			return false
		}
	}
	return true
}

// trigramPhrases splits terms into overlapping 3-rune windows so a typo still
// shares most of its trigrams with the intended word.
func trigramPhrases(terms []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, t := range terms {
		r := []rune(strings.ToLower(t))
		for i := 0; i+3 <= len(r) && len(out) < 30; i++ {
			g := string(r[i : i+3])
			if _, dup := seen[g]; dup {
				continue
			}
			seen[g] = struct{}{}
			out = append(out, ftsPhrase(g))
		}
	}
	return out
}
