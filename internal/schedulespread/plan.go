// Package schedulespread finds schedules that start in the same minute and picks new times. It is pure: rows in, new minutes out.
package schedulespread

import (
	"cmp"
	"slices"
)

// Days is how many upcoming days a day mask covers, enough for any monthly schedule.
const Days = 35

// Item is one schedule as the planner sees it.
type Item struct {
	ID string
	// Server is the server the work starts on; Group is the app or database it belongs to.
	Server, Group string
	// Minute is the minute of the day of its next start, in the control plane's zone.
	Minute int
	// Mask has bit d set when it runs on day d from today.
	Mask uint64
	// Candidates are the minutes it may move to. Empty means it never moves.
	Candidates []int
}

// Spot is a minute in which at least the crowded number of schedules start together.
type Spot struct {
	Server string
	Minute int
	Count  int
	IDs    []string
}

type slot struct {
	server string
	minute int
}

type load map[slot]*[Days]int

func (l load) add(server string, minute int, mask uint64, n int) {
	// ref: 75cf474ad4c6
	k := slot{server, minute}
	c := l[k]
	if c == nil {
		c = &[Days]int{}
		l[k] = c
	}
	for d := range Days {
		if mask&(1<<d) != 0 {
			c[d] += n
		}
	}
}

// peak is the most starts in that minute on any day of mask.
func (l load) peak(server string, minute int, mask uint64) int {
	c := l[slot{server, minute}]
	if c == nil {
		return 0
	}
	m := 0
	for d := range Days {
		if mask&(1<<d) != 0 {
			m = max(m, c[d])
		}
	}
	return m
}

func loadOf(items []Item) load {
	l := load{}
	for _, it := range items {
		l.add(it.Server, it.Minute, it.Mask, 1)
	}
	return l
}

// Crowded lists the minutes with at least threshold starts on one server.
func Crowded(items []Item, threshold int) []Spot {
	l := loadOf(items)
	ids := map[slot][]string{}
	for _, it := range items {
		k := slot{it.Server, it.Minute}
		ids[k] = append(ids[k], it.ID)
	}
	var out []Spot
	for k, c := range l {
		if n := slices.Max(c[:]); n >= threshold {
			slices.Sort(ids[k])
			out = append(out, Spot{Server: k.server, Minute: k.minute, Count: n, IDs: ids[k]})
		}
	}
	slices.SortFunc(out, func(a, b Spot) int {
		return cmp.Or(cmp.Compare(a.Server, b.Server), cmp.Compare(a.Minute, b.Minute))
	})
	return out
}

// Plan moves schedules out of crowded minutes. It returns the new minute per moved
// id, and the ids that are crowded but found no free minute.
func Plan(items []Item, threshold int) (moves map[string]int, noRoom []string) {
	moves = map[string]int{}
	l := loadOf(items)
	now := map[string]int{}
	groups := map[string][]Item{}
	for _, it := range items {
		now[it.ID] = it.Minute
		groups[it.Group] = append(groups[it.Group], it)
	}
	for _, spot := range Crowded(items, threshold) {
		var members []Item
		for _, it := range items {
			if it.Server == spot.Server && it.Minute == spot.Minute && len(it.Candidates) > 0 {
				members = append(members, it)
			}
		}
		// Highest id first, so the lowest one is left alone in its minute and stays.
		slices.SortFunc(members, func(a, b Item) int { return cmp.Compare(b.ID, a.ID) })
		for _, it := range members {
			l.add(it.Server, it.Minute, it.Mask, -1)
			here := l.peak(it.Server, it.Minute, it.Mask)
			best, bestLoad, bestDist := -1, 0, 0
			for _, c := range it.Candidates {
				n := l.peak(it.Server, c, it.Mask)
				if n >= here || n+1 >= threshold || !keepsOrder(it, c, groups[it.Group], now) {
					continue
				}
				dist := max(c-it.Minute, it.Minute-c)
				if best < 0 || cmp.Or(cmp.Compare(n, bestLoad), cmp.Compare(dist, bestDist), cmp.Compare(c, best)) < 0 {
					best, bestLoad, bestDist = c, n, dist
				}
			}
			if best >= 0 {
				moves[it.ID], now[it.ID] = best, best
				l.add(it.Server, best, it.Mask, 1)
				continue
			}
			l.add(it.Server, it.Minute, it.Mask, 1)
			if here > 0 {
				noRoom = append(noRoom, it.ID)
			}
		}
	}
	return moves, noRoom
}

// keepsOrder keeps work on one app or database in its order: a backup taken before a restart stays before it.
func keepsOrder(it Item, to int, group []Item, now map[string]int) bool {
	for _, o := range group {
		if o.ID == it.ID || o.Mask&it.Mask == 0 || o.Minute == it.Minute {
			continue
		}
		// The other row may be left out or refused, so the move must also be safe on its own.
		was := cmp.Compare(it.Minute, o.Minute)
		if cmp.Compare(to, now[o.ID]) != was || cmp.Compare(to, o.Minute) != was {
			return false
		}
	}
	return true
}
