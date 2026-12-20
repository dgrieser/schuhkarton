package gallery

import (
	"math"
	"math/bits"
	"path"
	"slices"
	"strings"
	"time"
)

// DateHint is a review option, never an input to indexing. A year or a
// time of day changes only that part of the editor's current value.
type DateHint struct {
	Source string   `json:"source"`
	Taken  int64    `json:"taken,omitempty"`
	Clock  bool     `json:"clock,omitempty"`
	Year   int      `json:"year,omitempty"`
	Month  int      `json:"month,omitempty"`
	Period string   `json:"period,omitempty"`
	Refs   []string `json:"refs,omitempty"`
	Event  string   `json:"event,omitempty"`
}

type datedFace struct {
	name string
	face Face
}

// Shared terms allow pointer comparisons in the per-folder matching loop.
type dateTerm struct{ weight float64 }

type datePhoto struct {
	it       *Item
	sig      *dupeSig
	tags     []*dateTerm
	prefix   string
	number   int
	numbered bool
	faces    []datedFace
}
type dateIndex struct {
	folders  map[string][]*datePhoto
	people   map[string][]*datePhoto
	terms    map[string]*dateTerm
	unseen   float64
	modified map[int64]int
}

func (idx *dateIndex) photo(l *Library, it *Item) *datePhoto {
	p := &datePhoto{it: it}
	p.prefix, p.number, p.numbered = numberOf(it.Rel)
	l.dupe.mu.Lock()
	if s := l.dupe.sigs[l.favKey(it)]; s != nil && s.Err == "" && s.Key == it.Key() {
		cp := *s
		p.sig = &cp
	}
	l.dupe.mu.Unlock()
	if a := l.AIOf(it); a != nil {
		tags := a.TagsDe
		if len(tags) == 0 {
			tags = a.TagsEn
		}
		for _, tag := range tags {
			t := strings.ToLower(strings.TrimSpace(tag))
			if t == "" {
				continue
			}
			term := idx.terms[t]
			if term == nil {
				term = &dateTerm{idx.unseen}
				idx.terms[t] = term
			}
			if !slices.Contains(p.tags, term) {
				p.tags = append(p.tags, term)
			}
		}
	}
	if l.people != nil {
		l.mu.RLock()
		faces, ok := it.Faces, it.FacesOK
		l.mu.RUnlock()
		l.people.mu.RLock()
		for i, f := range faces {
			if f.Twin || f.Missing || f.Cut() || len(f.Emb)+len(f.Emb2) == 0 {
				continue
			}
			k := FaceRef{it.ID, i}.key()
			label := l.people.labels[k]
			if strings.HasPrefix(label, "!") || (!ok && !faceKept(f, label != "")) {
				continue
			}
			if _, name := l.people.facePerson(k); name != "" {
				p.faces = append(p.faces, datedFace{name, f})
			}
		}
		l.people.mu.RUnlock()
	}
	return p
}

func (l *Library) dateIndex(items []*Item) *dateIndex {
	idx := &dateIndex{folders: map[string][]*datePhoto{}, people: map[string][]*datePhoto{}, terms: map[string]*dateTerm{}, modified: map[int64]int{}}
	now := time.Now()
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC).Unix()
	n := 0
	for _, it := range items {
		if it.Kind != Photo || it.LivePhoto != "" || it.Category != "" {
			continue
		}
		idx.modified[it.MTime]++
		// Never chain estimates. An imported file's mtime or a date-only
		// filename with placeholder noon is not a camera clock.
		if it.Taken == 0 || it.Taken >= tomorrow || it.TakenSrc == "exif" && resetClock(it.Taken) {
			continue
		}
		switch it.TakenSrc {
		case "exif":
			if it.MetaTaken != it.Taken {
				continue
			}
		case "name":
			if !reNameFull.MatchString(path.Base(it.Rel)) || it.Taken%86400 == 43200 {
				continue
			}
		case "edit":
		default:
			continue
		}
		p := idx.photo(l, it)
		dir := path.Dir(l.favKey(it))
		idx.folders[dir] = append(idx.folders[dir], p)
		for _, f := range p.faces {
			idx.people[f.name] = append(idx.people[f.name], p)
		}
		for _, tag := range p.tags {
			tag.weight++
		}
		n++
	}
	idx.unseen = math.Log1p(float64(n))
	for _, term := range idx.terms {
		term.weight = math.Log1p(float64(n) / term.weight)
	}
	return idx
}

func frameDistance(a, b *dupeSig) float64 {
	// As in similar, two nearly blank images can agree by accident.
	if a == nil || b == nil || a.Var < 10 && b.Var < 10 {
		return math.Inf(1)
	}
	var col float64
	for i, v := range a.Col {
		d := float64(v - b.Col[i])
		col += d * d
	}
	return .4*float64(bits.OnesCount64(a.PH[0]^b.PH[0])) + .25*float64(bits.OnesCount64(a.DH[0]^b.DH[0])) + .35*float64(ahDist(a.AH[0], b.AH[0]))/4 + .32*math.Sqrt(col/6)
}

func faceLikeness(a, b Face) float32 {
	s := float32(-2)
	if len(a.Emb) > 0 && len(a.Emb) == len(b.Emb) {
		s = dot(a.Emb, b.Emb)
	}
	return fuse(s, cos2(a.Emb2, b.Emb2))
}

type sceneMatch struct {
	it                          *Item
	score, distance, tags, face float64
}

func matchScene(a, b *datePhoto) sceneMatch {
	m := sceneMatch{it: b.it, distance: frameDistance(a.sig, b.sig)}
	var sum, shared float64
	for _, tag := range a.tags {
		w := tag.weight
		sum += w
		if slices.Contains(b.tags, tag) {
			shared += w
		}
	}
	for _, tag := range b.tags {
		sum += tag.weight
	}
	if sum > 0 {
		m.tags = 2 * shared / sum
	}
	n := 0
	for _, f := range a.faces {
		for _, g := range b.faces {
			if f.name == g.name {
				n++
				m.face = max(m.face, float64(faceLikeness(f.face, g.face)))
			}
		}
	}
	// Rank by the whole frame, rare scene tags and the closest confirmed
	// face. These are ranking weights, not calibrated probabilities.
	m.score = math.Max(0, 1-m.distance/32) + .55*m.tags + .77*math.Max(0, (m.face-.48)/.4) + .085*float64(min(n, 3))
	return m
}

func fileWall(it *Item) int64 {
	if it.MTime <= 0 {
		return 0
	}
	_, off := time.Unix(it.MTime, 0).Zone()
	return it.MTime + int64(off)
}

func sameDay(a, b int64) bool {
	x, y := time.Unix(a, 0).UTC(), time.Unix(b, 0).UTC()
	return x.Year() == y.Year() && x.YearDay() == y.YearDay()
}

// The closest five distinct days get one vote each, even if a burst
// contains hundreds of frames. A split vote or conflicting people abstain.
func (idx *dateIndex) faceYear(p *datePhoto) DateHint {
	var result DateHint
	type vote struct {
		it  *Item
		sim float32
	}
	for _, f := range p.faces {
		days := map[time.Time]vote{}
		for _, q := range idx.people[f.name] {
			if q.it.ID == p.it.ID {
				continue
			}
			d := time.Unix(q.it.Taken, 0).UTC().Truncate(24 * time.Hour)
			for _, g := range q.faces {
				if g.name != f.name {
					continue
				}
				if s := faceLikeness(f.face, g.face); s >= .55 && s > days[d].sim {
					days[d] = vote{q.it, s}
				}
			}
		}
		var ranked []vote
		for _, v := range days {
			ranked = append(ranked, v)
		}
		slices.SortFunc(ranked, func(a, b vote) int {
			if a.sim > b.sim {
				return -1
			}
			if a.sim < b.sim {
				return 1
			}
			return strings.Compare(a.it.ID, b.it.ID)
		})
		if len(ranked) < 3 {
			continue
		}
		ranked = ranked[:min(5, len(ranked))]
		byYear := map[int][]string{}
		for _, v := range ranked {
			year := time.Unix(v.it.Taken, 0).UTC().Year()
			byYear[year] = append(byYear[year], v.it.ID)
		}
		for y, ids := range byYear {
			if len(ids)*5 < len(ranked)*4 {
				continue
			}
			if result.Year != 0 && result.Year != y {
				return DateHint{}
			}
			result = DateHint{Source: "faces", Year: y, Refs: ids}
		}
	}
	return result
}

// Do not treat a batch copy timestamp as corroborating a reference clock.
func (idx *dateIndex) closeClock(it, ref *Item) bool {
	mt := fileWall(it)
	return mt != 0 && idx.modified[it.MTime] == 1 && sameDay(mt, ref.Taken) && math.Abs(float64(mt-ref.Taken)) <= 1800
}

// sceneHints only admits very close frames or corroborated scene matches.
// A conflicting file day within the folder month vetoes automatic suggestions.
// Manual checks can also find a copy in another folder (e.g. a scanned print).
func (l *Library) sceneHints(idx *dateIndex, p *datePhoto, manual bool) []DateHint {
	it := p.it
	base := it.Taken
	if it.TakenSrc == SrcNumber {
		base = it.dateBase
	}
	date := time.Unix(base, 0).UTC()
	mt := fileWall(it)
	file := time.Unix(mt, 0).UTC()
	checkFile := mt != 0 && file.Year() == date.Year() && file.Month() == date.Month()
	var best, second, frame sceneMatch
	var lower, upper *Item
	prefix, num, number := p.prefix, p.number, p.numbered
	lo, hi := num-101, num+101
	var nearby []numbered
	for _, q := range idx.folders[path.Dir(l.favKey(it))] {
		b := q.it
		if b.ID == it.ID {
			continue
		}
		tm := time.Unix(b.Taken, 0).UTC()
		if !manual && (tm.Year() != date.Year() || !it.dateYearOnly && tm.Month() != date.Month()) {
			continue
		}
		m := matchScene(p, q)
		if m.score > best.score {
			second, best = best, m
		} else if m.score > second.score {
			second = m
		}
		if m.distance < 18 && (frame.it == nil || m.distance < frame.distance) {
			frame = m
		}
		if !number || b.TakenSrc == "name" || it.Model != "" && b.Model != "" && (it.Model != b.Model || it.Make != b.Make) {
			continue
		}
		pre, n, ok := q.prefix, q.number, q.numbered
		if !ok || pre != prefix || n < num-100 || n > num+100 {
			continue
		}
		if manual {
			nearby = append(nearby, numbered{n, b})
		}
		if n < num && n > lo {
			lower, lo = b, n
		}
		if n > num && n < hi {
			upper, hi = b, n
		}
	}
	var out []DateHint
	if manual && len(nearby) > 0 {
		slices.SortFunc(nearby, func(a, b numbered) int { return a.n - b.n })
		if t, ok := numberEstimate(nearby, num, it, true); ok {
			out = append(out, DateHint{Source: "near", Taken: t, Clock: true})
		}
	}
	if manual && p.sig != nil {
		for _, folder := range idx.folders {
			for _, q := range folder {
				if q.it.ID == it.ID {
					continue
				}
				if d := frameDistance(p.sig, q.sig); d < 12 && (frame.it == nil || d < frame.distance) {
					frame = matchScene(p, q)
				}
			}
		}
	}
	if best.it != nil {
		b := best.it
		close := idx.closeClock(it, b)
		similar := best.tags >= .4 || best.distance < 22 || best.face >= .7 && best.tags >= .22
		daySupport := mt != 0 && sameDay(mt, b.Taken) && similar && (best.score >= .65 || second.score > .5 && sameDay(second.it.Taken, mt))
		if !(best.score >= 1.25 || best.score >= .65 && close || daySupport) {
			best = sceneMatch{}
		}
	}
	conflict := frame.it != nil && best.it != nil && !sameDay(frame.it.Taken, best.it.Taken)
	for _, m := range []sceneMatch{frame, best} {
		if m.it == nil || !manual && (conflict || checkFile && !sameDay(mt, m.it.Taken)) {
			continue
		}
		if slices.ContainsFunc(out, func(h DateHint) bool { return len(h.Refs) > 0 && h.Refs[0] == m.it.ID }) {
			continue
		}
		source := "scene"
		if m.distance < 18 {
			source = "frame"
		}
		clock := !conflict && idx.closeClock(it, m.it)
		out = append(out, DateHint{Source: source, Taken: m.it.Taken, Clock: clock, Refs: []string{m.it.ID}})
	}
	if mt != 0 && lower != nil && upper != nil && lower.Taken <= upper.Taken && sameDay(lower.Taken, upper.Taken) && sameDay(lower.Taken, mt) && lower.Make == upper.Make && lower.Model == upper.Model {
		out = append(out, DateHint{Source: "sequence", Taken: lower.Taken, Refs: []string{lower.ID, upper.ID}})
	}
	return out
}

func (l *Library) currentStamp(it *Item) stampResult {
	s := l.stampOf(it)
	if s.Key != it.Key() || s.Time == 0 {
		return parseStamp(l.OCRText(it))
	}
	return s
}

func stampHints(s stampResult) []DateHint {
	if s.Time == 0 {
		return nil
	}
	hints := []DateHint{{Source: "stamp", Taken: s.Time, Clock: s.Clock}}
	if s.Alternative != 0 {
		hints = append(hints, DateHint{Source: "stamp", Taken: s.Alternative, Clock: s.AltClock})
	}
	return hints
}

// DateChecks runs locally even if remote processing is disabled. A manual
// request also examines trusted, edited and previously dismissed photos.
func (l *Library) DateChecks(it *Item) ([]DateHint, bool) {
	idx := l.dateIndex(l.Items())
	p := idx.photo(l, it)
	hints := stampHints(l.currentStamp(it))
	hints = append(hints, l.sceneHints(idx, p, true)...)
	if h := idx.faceYear(p); h.Year != 0 {
		hints = append(hints, h)
	}
	if it.MetaTaken != 0 && !resetClock(it.MetaTaken) {
		hints = append(hints, DateHint{Source: "exif", Taken: it.MetaTaken, Clock: true})
	}
	name := path.Base(it.Rel)
	if t := dateFromName(name); t != 0 {
		hints = append(hints, DateHint{Source: "name", Taken: t, Clock: reNameFull.MatchString(name)})
	}
	if y, m, _, _ := l.folderInfo(it.Root, it.Album); y != 0 {
		hints = append(hints, DateHint{Source: "folder", Year: y, Month: m})
	}
	if t := fileWall(it); t != 0 {
		hints = append(hints, DateHint{Source: "mtime", Taken: t, Clock: true})
	}
	return l.withDateReading(it, hints), l.stampJob.client != nil || l.OCRApplies(it)
}
