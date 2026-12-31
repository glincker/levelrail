package imageupdate

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// maxSuggestedTags is how many tags fit one refusal sentence.
const maxSuggestedTags = 3

// printableTag also shortens: a registry controls these names and they reach a terminal.
var printableTag = lazyre.New(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

var versionTag = regexp.MustCompile(`^v?(\d+(?:\.\d+)*)(.*)$`)

type tagRank struct {
	tag     string
	suffix  int
	numbers []int
	// gap is the version distance per component, most significant first.
	gap      []int
	spelling int
}

// ClosestTags returns up to three existing tags nearest to want: same suffix, then
// nearest version, then spelling. A want with no version is matched by spelling.
func ClosestTags(want string, tags []string) []string {
	// ref: f9e38050ef52
	best := newBestTags(want)
	for _, tag := range tags {
		best.add(tag)
	}
	return best.list()
}

// bestTags keeps only the nearest tags seen, so a long list is never held or sorted.
type bestTags struct {
	want        string
	wantNumbers []int
	wantSuffix  string
	ranked      []tagRank
	latest      bool
}

func newBestTags(want string) *bestTags {
	numbers, suffix := splitTag(want)
	return &bestTags{want: want, wantNumbers: numbers, wantSuffix: suffix}
}

func (b *bestTags) add(tag string) {
	if tag == b.want || !printableTag.MatchString(tag) {
		return
	}
	b.latest = b.latest || tag == "latest"
	r := tagRank{tag: tag, spelling: editDistance(b.want, tag)}
	if b.wantNumbers == nil {
		// Further than this is another word, not a typo.
		if r.spelling > max(2, len(b.want)/3) {
			return
		}
	} else {
		numbers, suffix := splitTag(tag)
		if numbers == nil {
			return
		}
		r.numbers, r.suffix = numbers, editDistance(b.wantSuffix, suffix)
		r.gap = versionGap(b.wantNumbers, numbers)
	}
	i, seen := slices.BinarySearchFunc(b.ranked, r, compareRank)
	if seen || i >= maxSuggestedTags {
		return
	}
	b.ranked = slices.Insert(b.ranked, i, r)
	b.ranked = b.ranked[:min(len(b.ranked), maxSuggestedTags)]
}

func (b *bestTags) list() []string {
	keep := maxSuggestedTags
	// A plain version that does not exist is also answered by latest.
	addLatest := b.latest && b.wantNumbers != nil && b.wantSuffix == ""
	if addLatest {
		keep--
	}
	var out []string
	for _, r := range b.ranked[:min(keep, len(b.ranked))] {
		out = append(out, r.tag)
	}
	if addLatest {
		out = append(out, "latest")
	}
	return out
}

func compareRank(a, b tagRank) int {
	return cmp.Or(
		cmp.Compare(a.suffix, b.suffix),
		slices.Compare(a.gap, b.gap),
		slices.Compare(b.numbers, a.numbers),
		cmp.Compare(a.spelling, b.spelling),
		strings.Compare(a.tag, b.tag),
	)
}

// splitTag separates a leading version from the rest; numbers is nil without one.
func splitTag(tag string) (numbers []int, suffix string) {
	m := versionTag.FindStringSubmatch(tag)
	if m == nil {
		return nil, tag
	}
	for _, part := range strings.Split(m[1], ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, tag
		}
		numbers = append(numbers, n)
	}
	return numbers, m[2]
}

// versionGap compares the major first, then prefers the same precision as want.
func versionGap(want, got []int) []int {
	diff := func(i int) int {
		var a, b int
		if i < len(want) {
			a = want[i]
		}
		if i < len(got) {
			b = got[i]
		}
		return max(a-b, b-a)
	}
	gap := []int{diff(0), max(len(want)-len(got), len(got)-len(want))}
	for i := 1; i < max(len(want), len(got)); i++ {
		gap = append(gap, diff(i))
	}
	return gap
}

func editDistance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diagonal, row[j] = row[j], min(row[j]+1, row[j-1]+1, diagonal+cost)
		}
	}
	return row[len(b)]
}
