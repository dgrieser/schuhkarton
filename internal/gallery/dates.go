package gallery

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Dates the camera does not give: clocks that were reset (a camera after a
// battery change starts at 2000-01-01), and files without any date of their
// own (sent on, edited, screenshots without EXIF) between numbered photos of
// the same camera.

// resetClock tells whether a capture time is the start of a camera clock
// after a reset rather than a real date: the first days of 1970, 1980, 2000,
// 2001 or 2002.
func resetClock(t int64) bool {
	if t == 0 {
		return false
	}
	d := time.Unix(t, 0).UTC()
	switch d.Year() {
	case 1970, 1980, 2000, 2001, 2002:
		return d.Month() == time.January && d.Day() <= 7
	}
	return false
}

// SrcNumber: the date comes from the photos numbered around a file
// (approximate, to the day).
const SrcNumber = "number"

// ApproxDate tells whether a date is approximate (not to the minute).
func ApproxDate(src string) bool {
	return src == "folder" || src == "mtime" || src == SrcNumber
}

const (
	numberSpan = 10                 // neighbours at most this many numbers away
	numberGap  = 3 * 24 * time.Hour // and at most this far apart in time
)

// reNumbered is a camera file name: a short prefix and a counter
// (IMG_2284.JPG, P1040123.JPG, DSC_0042.JPG, 1234.JPG), maybe " (2)".
var reNumbered = regexp.MustCompile(`^([A-Za-z_]{0,6})(\d{3,7})(?: \(\d+\))?\.[A-Za-z0-9]+$`)

func numberOf(rel string) (prefix string, n int, ok bool) {
	m := reNumbered.FindStringSubmatch(path.Base(rel))
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return strings.ToUpper(m[1]), n, true
}

type numbered struct {
	n  int
	it *Item
}

// datesFromNumbers gives files dated only by their folder or file time the
// date of the numbered files of the same camera in the same folder around
// them (after
// finishItem, on every scan).
func (l *Library) datesFromNumbers(items []*Item) int {
	type key struct { // the same folder and kind of name
		root   int
		dir    string
		prefix string
	}
	exact := map[key][]numbered{}
	var todo []*Item
	for _, it := range items {
		p, n, ok := numberOf(it.Rel)
		if !ok {
			continue
		}
		switch {
		case it.TakenSrc == "exif" || it.TakenSrc == "edit":
			k := key{it.Root, path.Dir(it.Rel), p}
			exact[k] = append(exact[k], numbered{n, it})
		case it.dateBase != 0 && (it.TakenSrc == "folder" || it.TakenSrc == "mtime" || it.TakenSrc == SrcNumber):
			if l.kept(CleanDates, it) { // said to be wrong (Aufräumen)
				it.Taken, it.TakenSrc = it.dateBase, it.dateBaseSrc
				continue
			}
			todo = append(todo, it)
		}
	}
	for _, l := range exact {
		sort.Slice(l, func(a, b int) bool { return l[a].n < l[b].n })
	}
	changed := 0
	for _, it := range todo {
		p, n, _ := numberOf(it.Rel)
		t, ok := dateByNumber(exact[key{it.Root, path.Dir(it.Rel), p}], n, it)
		if ok {
			it.Taken, it.TakenSrc = t, SrcNumber
			changed++
		} else {
			it.Taken, it.TakenSrc = it.dateBase, it.dateBaseSrc
		}
	}
	return changed
}

// redateNumbers works the dates from numbers out again (a decision on one),
// between the operations that change the index.
func (l *Library) redateNumbers() {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	l.listMu.Lock()
	defer l.listMu.Unlock()
	l.mu.Lock()
	l.datesFromNumbers(l.items)
	all := append([]*Item(nil), l.items...)
	l.mu.Unlock()
	pairLive(all)
	l.setItems(all)
	l.saveSoon()
}

// dateByNumber finds the date of number n between the exact files around it.
func dateByNumber(list []numbered, n int, it *Item) (int64, bool) {
	return numberEstimate(list, n, it, false)
}

// Manual checks may have a scan date or an edit instead of a folder date.
func numberEstimate(list []numbered, n int, it *Item, manual bool) (int64, bool) {
	i := sort.Search(len(list), func(i int) bool { return list[i].n >= n })
	fits := func(o *Item) bool {
		if it.Model != "" && o.Model != "" && (it.Model != o.Model || it.Make != o.Make) {
			return false // another camera with the same kind of names
		}
		if manual {
			return true
		}
		if it.dateBaseSrc != "folder" { // no folder to check against: the same camera only
			return it.Model != "" && it.Model == o.Model && it.Make == o.Make
		}
		// within the month (or year) of the folder
		a, b := time.Unix(it.dateBase, 0).UTC(), time.Unix(o.Taken, 0).UTC()
		return a.Year() == b.Year() && (it.dateYearOnly || a.Month() == b.Month())
	}
	var lo, hi *numbered
	for j := i - 1; j >= 0 && n-list[j].n <= numberSpan; j-- {
		if list[j].n < n && fits(list[j].it) {
			lo = &list[j]
			break
		}
	}
	for j := i; j < len(list) && list[j].n-n <= numberSpan; j++ {
		if fits(list[j].it) {
			hi = &list[j]
			break
		}
	}
	switch {
	case hi != nil && hi.n == n: // the same number in another format
		return hi.it.Taken, true
	case lo != nil && hi != nil:
		a, b := lo.it.Taken, hi.it.Taken
		if lo.it.Model != "" && hi.it.Model != "" && (lo.it.Model != hi.it.Model || lo.it.Make != hi.it.Make) {
			return 0, false // two counters of two cameras
		}
		if b < a || time.Duration(b-a)*time.Second > numberGap {
			return 0, false // not one run of photos
		}
		return a + (b-a)*int64(n-lo.n)/int64(hi.n-lo.n), true
	case lo != nil && n-lo.n == 1:
		return lo.it.Taken, true
	case hi != nil && hi.n-n == 1:
		return hi.it.Taken, true
	}
	return 0, false
}
