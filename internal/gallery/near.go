package gallery

import (
	"sort"
	"time"
)

// Places from photos of the same time: a photo without a place and without
// a position was most likely taken where the photos just before or after it
// were (the camera beside the phone on a trip). Approximate: offered, never
// set on its own for files already there.

const (
	nearSameCamera  = 3 * time.Hour // the same camera: a while apart
	nearOtherCamera = 1 * time.Hour // another camera (somebody else's phone): close
)

// exactTime tells whether a file's capture time is known to the minute
// (from the camera, an edit or a name with a time), not just the day.
func exactTime(it *Item) bool {
	switch it.TakenSrc {
	case "exif", "edit":
		return true
	case "name":
		t := time.Unix(it.Taken, 0).UTC()
		return t.Hour() != 12 || t.Minute() != 0 || t.Second() != 0 // a name with a date only gives noon
	}
	return false
}

// placeOf is the place of a file: its own, else the one of its position.
func (l *Library) placeOf(it *Item) string {
	if hasPlace(it.Place) {
		return it.Place
	}
	return l.GeoPlace(it)
}

// nearCandidate: a file that may get the place of the photos of the same
// time: no place, no position, no document, not the video of a live photo.
func (l *Library) nearCandidate(it *Item) bool {
	return it.LivePhoto == "" && !it.GPS && !hasPlace(it.Place) && !l.IsDocument(it) && l.GeoPlace(it) == ""
}

// nearIndex is the files with an exact time and a place, by time.
type nearIndex struct {
	taken []int64
	items []*Item
	place []string
}

func (l *Library) nearIndex(items []*Item) *nearIndex { return l.nearIndexBy(items, l.placeOf) }

// nearIndexBy is nearIndex with the place of a file by placeOf.
func (l *Library) nearIndexBy(items []*Item, placeOf func(*Item) string) *nearIndex {
	x := &nearIndex{}
	for _, it := range items {
		if it.LivePhoto != "" || !exactTime(it) || l.IsDocument(it) {
			continue
		}
		p := placeOf(it)
		if p == "" {
			continue
		}
		x.items = append(x.items, it)
		x.place = append(x.place, p)
	}
	sort.Sort(x)
	x.taken = make([]int64, len(x.items))
	for i, it := range x.items {
		x.taken[i] = it.Taken
	}
	return x
}

func (x *nearIndex) Len() int           { return len(x.items) }
func (x *nearIndex) Less(a, b int) bool { return x.items[a].Taken < x.items[b].Taken }
func (x *nearIndex) Swap(a, b int) {
	x.items[a], x.items[b] = x.items[b], x.items[a]
	x.place[a], x.place[b] = x.place[b], x.place[a]
}

func sameCamera(a, b *Item) bool {
	return a.Model != "" && a.Make == b.Make && a.Model == b.Model
}

// near is the place of the file taken closest in time to it: one of the
// same camera within nearSameCamera, another within nearOtherCamera.
func (x *nearIndex) near(it *Item) (string, *Item) {
	if !exactTime(it) {
		return "", nil
	}
	lim := int64(nearSameCamera / time.Second)
	other := int64(nearOtherCamera / time.Second)
	i := sort.Search(len(x.taken), func(i int) bool { return x.taken[i] >= it.Taken })
	best, bestD := -1, lim+1
	consider := func(j int, d int64) {
		n := x.items[j]
		if n.ID != it.ID && d < bestD && (d <= other || sameCamera(n, it)) {
			best, bestD = j, d
		}
	}
	for j := i; j < len(x.taken) && x.taken[j]-it.Taken < bestD; j++ {
		consider(j, x.taken[j]-it.Taken)
	}
	for j := i - 1; j >= 0 && it.Taken-x.taken[j] < bestD; j-- {
		consider(j, it.Taken-x.taken[j])
	}
	if best < 0 {
		return "", nil
	}
	return x.place[best], x.items[best]
}
