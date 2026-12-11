package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// OplogPrefix is the key prefix of one capture history. Each enable starts a new
// one: writes made while capture was off are in no oplog, so histories never join.
func OplogPrefix(root string, enabledAt time.Time) string {
	// ref: 9713ee8b381d
	return root + "/oplog/" + strconv.FormatInt(enabledAt.Unix(), 10) + "/"
}

type oplogTS struct{ t, i uint32 }

func (a oplogTS) after(b oplogTS) bool { return a.t > b.t || (a.t == b.t && a.i > b.i) }

type oplogChunk struct {
	seq      int
	from, to oplogTS
	// gap marks a chunk written after the previous end had left the oplog.
	gap bool
}

var oplogChunkRe = regexp.MustCompile(`^([0-9]{8})_([0-9]{10})\.([0-9]{10})-([0-9]{10})\.([0-9]{10})(_gap)?\.bson$`)

func (c oplogChunk) name() string {
	suffix := ""
	if c.gap {
		suffix = "_gap"
	}
	return fmt.Sprintf("%08d_%010d.%010d-%010d.%010d%s.bson", c.seq, c.from.t, c.from.i, c.to.t, c.to.i, suffix)
}

// oplogHashSuffix names the object holding a chunk's sha256.
const oplogHashSuffix = ".sha256"

// parseOplogChunks lists complete chunks. One without a stored hash was never
// finished, so it is shipped again.
func parseOplogChunks(prefix string, objs []RemoteObject) []oplogChunk {
	hashed := map[string]bool{}
	for _, o := range objs {
		if k, ok := strings.CutSuffix(o.Key, oplogHashSuffix); ok {
			hashed[k] = true
		}
	}
	var out []oplogChunk
	for _, o := range objs {
		m := oplogChunkRe.FindStringSubmatch(strings.TrimPrefix(o.Key, prefix))
		if m == nil || !hashed[o.Key] {
			continue
		}
		seq, err := strconv.Atoi(m[1])
		ts, tserr := parseUint32s(m[2:6])
		if err != nil || tserr != nil {
			continue
		}
		out = append(out, oplogChunk{seq: seq, from: oplogTS{ts[0], ts[1]}, to: oplogTS{ts[2], ts[3]}, gap: m[6] != ""})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func parseUint32s(fields []string) ([]uint32, error) {
	out := make([]uint32, len(fields))
	for k, f := range fields {
		v, err := strconv.ParseUint(f, 10, 32)
		if err != nil {
			return nil, err
		}
		out[k] = uint32(v)
	}
	return out, nil
}

// OplogGap is a span of history that was never captured.
type OplogGap struct{ From, To time.Time }

// OplogWindow is the latest unbroken captured range, plus every gap before it.
type OplogWindow struct {
	Start, End time.Time
	Chunks     int
	Gaps       []OplogGap
}

func oplogTime(ts oplogTS) time.Time { return time.Unix(int64(ts.t), 0).UTC() }

func oplogWindow(chunks []oplogChunk) OplogWindow {
	w := OplogWindow{Chunks: len(chunks)}
	for k, c := range chunks {
		if k == 0 {
			w.Start = oplogTime(c.from)
		} else if prev := chunks[k-1]; c.gap || c.from != prev.to {
			w.Gaps = append(w.Gaps, OplogGap{From: oplogTime(prev.to), To: oplogTime(c.from)})
			w.Start = oplogTime(c.from)
		}
		w.End = oplogTime(c.to)
	}
	return w
}

const mongoShellPrelude = `var d = connect("mongodb://127.0.0.1:27017/admin?directConnection=true"); ` +
	`d.auth(process.env.MONGO_INITDB_ROOT_USERNAME, process.env.MONGO_INITDB_ROOT_PASSWORD); ` +
	`var o = d.getSiblingDB("local").getCollection("oplog.rs"); `

// The password goes through a 0600 config file so it never shows in mongodump argv.
const mongoDumpOplogScript = `set -e
umask 077
F=$(mktemp)
trap 'rm -f "$F"' EXIT
printf "password: '%s'\n" "$(printf '%s' "$MONGO_INITDB_ROOT_PASSWORD" | sed "s/'/''/g")" > "$F"
mongodump --config "$F" --host 127.0.0.1 --port 27017 --username "$MONGO_INITDB_ROOT_USERNAME" ` +
	`--authenticationDatabase admin -d local -c oplog.rs --query "$1" -o -`

const (
	defaultOplogChunkEntries = 50000
	defaultOplogChunkTimeout = 5 * time.Minute
)

// OplogShipper copies new MongoDB oplog entries into the backup target.
type OplogShipper struct {
	Runtime  Runtime
	Uploader Uploader
	Lister   Lister
	Deleter  Deleter
	// ChunkEntries and ChunkTimeout bound one pass, so a backlog cannot stall other shipping.
	ChunkEntries int
	ChunkTimeout time.Duration
}

type oplogState struct {
	// first is the oldest entry at or after the history floor, to is where the next
	// chunk ends. Both stay zero when there is none.
	oldest, first, newest, to oplogTS
	// anchored reports that the entry asked about is still in the oplog.
	anchored bool
	// wrote reports an entry after the anchor that is not idle housekeeping.
	wrote bool
}

// state reads the oplog around anchor, ignoring entries older than floor. newest is
// the majority commit point: no earlier entry can still appear behind it.
func (s *OplogShipper) state(ctx context.Context, containerName string, anchor oplogTS, floor uint32) (oplogState, error) {
	limit := s.ChunkEntries
	if limit <= 0 {
		limit = defaultOplogChunkEntries
	}
	js := mongoShellPrelude + fmt.Sprintf(
		`var c = d.adminCommand({replSetGetStatus: 1}).optimes.lastCommittedOpTime.ts; `+
			`var a = o.find().sort({$natural: 1}).limit(1).next().ts; `+
			`var f = o.find({ts: {$gte: Timestamp(%d, 0), $lte: c}}).sort({$natural: 1}).limit(1).toArray(); var s = f.length ? f[0].ts : {t: 0, i: 0}; `+
			`var h = o.find({ts: Timestamp(%d, %d)}).limit(1).hasNext() ? 1 : 0; `+
			`var lo = h ? Timestamp(%d, %d) : (f.length ? s : c); `+
			`var n = o.find({ts: {$gt: lo, $lte: c}}).sort({$natural: 1}).skip(%d).limit(1).toArray(); var e = n.length ? n[0].ts : c; `+
			`var w = o.find({ts: {$gt: lo, $lte: c}, op: {$ne: "n"}, ns: {$ne: "config.system.sessions"}}).limit(1).hasNext() ? 1 : 0; `+
			`print("oplog " + [a.t, a.i, s.t, s.i, c.t, c.i, e.t, e.i, h, w].join(" "));`,
		floor, anchor.t, anchor.i, anchor.t, anchor.i, limit-1)
	out, err := execOutput(ctx, s.Runtime, containerName, []string{"mongosh", "--quiet", "--nodb", "--eval", js})
	if err != nil {
		return oplogState{}, fmt.Errorf("read oplog bounds of %q: %w", containerName, err)
	}
	return parseOplogState(out)
}

func parseOplogState(out string) (oplogState, error) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 11 || f[0] != "oplog" {
			continue
		}
		n, err := parseUint32s(f[1:])
		if err != nil {
			return oplogState{}, fmt.Errorf("unexpected oplog bounds %q: %w", line, err)
		}
		return oplogState{
			oldest: oplogTS{n[0], n[1]}, first: oplogTS{n[2], n[3]},
			newest: oplogTS{n[4], n[5]}, to: oplogTS{n[6], n[7]},
			anchored: n[8] == 1, wrote: n[9] == 1,
		}, nil
	}
	return oplogState{}, errors.New("mongodb returned no oplog bounds, the replica set may not be ready")
}

// historyFloor is the first second after the enable encoded in an OplogPrefix.
// Older entries belong to an earlier period with an uncaptured hole after it.
func historyFloor(prefix string) (uint32, error) {
	v, err := strconv.ParseUint(path.Base(prefix), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("oplog history prefix %q: %w", prefix, err)
	}
	return uint32(v) + 1, nil
}

// anchorAging reports that the last shipped entry is in the older half of the
// oplog, so an idle database ships once before it rolls out and reads as a gap.
func anchorAging(st oplogState, last oplogTS) bool {
	return uint64(st.newest.t-last.t)*2 > uint64(st.newest.t-st.oldest.t)
}

// Prune deletes chunks of any history under root that ended before cutoff, oldest
// first. The newest chunk under current is kept: the next pass continues from it.
func (s *OplogShipper) Prune(ctx context.Context, dest Destination, root, current string, cutoff time.Time) (int, error) {
	objs, err := s.Lister.List(ctx, dest, root+"/oplog/")
	if err != nil {
		return 0, fmt.Errorf("list shipped oplog chunks: %w", err)
	}
	histories := map[string][]RemoteObject{}
	for _, o := range objs {
		dir := o.Key[:strings.LastIndex(o.Key, "/")+1]
		histories[dir] = append(histories[dir], o)
	}
	removed := 0
	for prefix, in := range histories {
		chunks := parseOplogChunks(prefix, in)
		if prefix == current && len(chunks) > 0 {
			chunks = chunks[:len(chunks)-1]
		}
		for _, c := range chunks {
			// Stopping at the first kept chunk never leaves a hole behind.
			if !oplogTime(c.to).Before(cutoff) {
				break
			}
			if err := s.Deleter.Delete(ctx, dest, prefix+c.name()); err != nil {
				return removed, fmt.Errorf("delete expired oplog chunk: %w", err)
			}
			if err := s.Deleter.Delete(ctx, dest, prefix+c.name()+oplogHashSuffix); err != nil {
				return removed, fmt.Errorf("delete expired oplog chunk hash: %w", err)
			}
			removed++
		}
	}
	return removed, nil
}

// Ship uploads the entries written since the last chunk under prefix. A previous
// end that has rolled out of the oplog starts a chunk marked as a gap.
func (s *OplogShipper) Ship(ctx context.Context, dest Destination, prefix, containerName string) (int, error) {
	objs, err := s.Lister.List(ctx, dest, prefix)
	if err != nil {
		return 0, fmt.Errorf("list shipped oplog chunks: %w", err)
	}
	chunks := parseOplogChunks(prefix, objs)
	var last oplogChunk
	if len(chunks) > 0 {
		last = chunks[len(chunks)-1]
	}
	floor, err := historyFloor(prefix)
	if err != nil {
		return 0, err
	}
	timeout := s.ChunkTimeout
	if timeout <= 0 {
		timeout = defaultOplogChunkTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	st, err := s.state(ctx, containerName, last.to, floor)
	if err != nil {
		return 0, err
	}
	next := oplogChunk{seq: last.seq + 1, from: last.to, to: st.to}
	op := "$gt"
	switch {
	case len(chunks) > 0 && st.anchored:
		if !st.to.after(last.to) || (!st.wrote && !anchorAging(st, last.to)) {
			return 0, nil
		}
	case st.first == oplogTS{}:
		// Nothing written since the enable, or the replica set is not up yet.
		return 0, nil
	default:
		next.from, next.gap, op = st.first, len(chunks) > 0, "$gte"
	}
	query := fmt.Sprintf(`{"ts":{"%s":{"$timestamp":{"t":%d,"i":%d}},"$lte":{"$timestamp":{"t":%d,"i":%d}}}}`,
		op, next.from.t, next.from.i, next.to.t, next.to.i)
	key := prefix + next.name()
	if err := s.upload(ctx, dest, key, containerName, query); err != nil {
		return 0, err
	}
	// The oplog drops oldest first, so a surviving start proves the dump missed nothing.
	after, err := s.state(ctx, containerName, next.from, floor)
	if err == nil && !after.anchored {
		err = errors.New("oplog rolled over while it was being copied, retrying on the next pass")
	}
	if err != nil {
		return 0, errors.Join(err, s.Deleter.Delete(ctx, dest, key), s.Deleter.Delete(ctx, dest, key+oplogHashSuffix))
	}
	return 1, nil
}

func (s *OplogShipper) upload(ctx context.Context, dest Destination, key, containerName, query string) error {
	rc, err := s.Runtime.Exec(ctx, containerName, []string{"sh", "-c", mongoDumpOplogScript, "sh", query})
	if err != nil {
		return fmt.Errorf("dump oplog of %q: %w", containerName, err)
	}
	defer func() { _ = rc.Close() }()
	body := &errCapture{r: rc}
	h := sha256.New()
	if err := s.Uploader.Upload(ctx, dest, key, io.TeeReader(body, h), -1); err != nil {
		return fmt.Errorf("ship oplog chunk %q: %w", key, err)
	}
	// An uploader that swallowed a read error would leave a truncated chunk behind.
	if body.err != nil && !errors.Is(body.err, io.EOF) {
		return errors.Join(fmt.Errorf("dump oplog of %q: %w", containerName, body.err), s.Deleter.Delete(ctx, dest, key))
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if err := s.Uploader.Upload(ctx, dest, key+oplogHashSuffix, strings.NewReader(sum), int64(len(sum))); err != nil {
		return errors.Join(fmt.Errorf("ship oplog chunk hash %q: %w", key, err), s.Deleter.Delete(ctx, dest, key))
	}
	return nil
}

// OplogWindow reports what has been captured for the history started at enabledAt.
func (s *WALShipScheduler) OplogWindow(ctx context.Context, targetID, root string, enabledAt time.Time) (OplogWindow, error) {
	if s.OplogShipper == nil {
		return OplogWindow{}, errors.New("oplog capture is not configured on this control plane")
	}
	dest, err := s.Resolve(ctx, targetID)
	if err != nil {
		return OplogWindow{}, err
	}
	prefix := OplogPrefix(root, enabledAt)
	objs, err := s.OplogShipper.Lister.List(ctx, dest, prefix)
	if err != nil {
		return OplogWindow{}, fmt.Errorf("list shipped oplog chunks: %w", err)
	}
	return oplogWindow(parseOplogChunks(prefix, objs)), nil
}

func (s *WALShipScheduler) shipOplog(ctx context.Context, d store.DesiredDatabase) {
	if d.OplogTargetID == "" || s.OplogShipper == nil {
		return
	}
	if s.IsLocal != nil && !s.IsLocal(d.NodeID) {
		s.record(d.Name, func(st *WALShipStatus) {
			st.LastAttemptAt = time.Now().UTC()
			st.LastError = "the database is not on the control plane's node, its oplog is not being captured"
		})
		return
	}
	enabledAt, err := time.Parse(time.RFC3339, d.OplogEnabledAt)
	if err != nil {
		s.log().Error("backup: oplog capture: bad enable time", slog.String("database", d.Name), slog.String("error", err.Error()))
		return
	}
	prefix := OplogPrefix(d.WALKeyRoot(), enabledAt)
	s.ship(ctx, d, d.OplogTargetID, prefix, s.OplogShipper)
	if d.OplogRetentionDays <= 0 {
		return
	}
	dest, err := s.Resolve(ctx, d.OplogTargetID)
	if err == nil {
		cutoff := time.Now().Add(-time.Duration(d.OplogRetentionDays) * 24 * time.Hour)
		_, err = s.OplogShipper.Prune(ctx, dest, d.WALKeyRoot(), prefix, cutoff)
	}
	if err != nil {
		s.log().Warn("backup: oplog retention failed", slog.String("database", d.Name), slog.String("error", err.Error()))
	}
}
