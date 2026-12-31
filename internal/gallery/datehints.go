package gallery

import (
	"cmp"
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
	Source    string          `json:"source"`
	Taken     int64           `json:"taken,omitempty"`
	Clock     bool            `json:"clock,omitempty"`
	Year      int             `json:"year,omitempty"`
	YearError int             `json:"yearError,omitempty"`
	Month     int             `json:"month,omitempty"`
	Period    string          `json:"period,omitempty"`
	Refs      []string        `json:"refs,omitempty"`
	Event     string          `json:"event,omitempty"`
	Photos    []DateReference `json:"photos,omitempty"`
}

// DateReference pairs a trusted capture date with the photo used for comparison.
// References are for display only and never score automatic suggestions.
type DateReference struct {
	ID    string `json:"id"`
	Taken int64  `json:"taken"`
}

const maxDateRefs = 12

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
	folders map[string][]*datePhoto
	people  map[string][]*datePhoto
	trends  map[string]*yearTrend
	terms   map[string]*dateTerm
	unseen  float64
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
	idx := &dateIndex{folders: map[string][]*datePhoto{}, people: map[string][]*datePhoto{}, terms: map[string]*dateTerm{}}
	now := time.Now()
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC).Unix()
	n := 0
	for _, it := range items {
		if it.Kind != Photo || it.LivePhoto != "" || it.Category != "" {
			continue
		}
		// File and folder dates can describe a later export or collage.
		// Only capture metadata and explicit edits may date another photo.
		if it.Taken == 0 || it.Taken >= tomorrow {
			continue
		}
		if it.TakenSrc != "edit" && (it.TakenSrc != "exif" || it.MetaTaken != it.Taken || resetClock(it.Taken)) {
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

// Even a near-identical face needs visual context.
func (m sceneMatch) convincing() bool {
	return m.score >= 1.25 && (m.distance < 22 || m.tags >= .22)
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

type faceVote struct {
	it  *Item
	sim float32
}

func (idx *dateIndex) faceDays(p *datePhoto, f datedFace) []faceVote {
	days := map[time.Time]faceVote{}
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
				days[d] = faceVote{q.it, s}
			}
		}
	}
	var ranked []faceVote
	for _, v := range days {
		ranked = append(ranked, v)
	}
	slices.SortFunc(ranked, func(a, b faceVote) int {
		if a.sim > b.sim {
			return -1
		}
		if a.sim < b.sim {
			return 1
		}
		return strings.Compare(a.it.ID, b.it.ID)
	})

	return ranked
}

// Show the closest matches across all people, with one photo per day.
// An uncertain year can still have useful individual matches.
func (idx *dateIndex) faceReferences(p *datePhoto) []DateReference {
	var votes []faceVote
	for _, f := range p.faces {
		ranked := idx.faceDays(p, f)
		votes = append(votes, ranked[:min(maxDateRefs, len(ranked))]...)
	}
	slices.SortStableFunc(votes, func(a, b faceVote) int { return cmp.Compare(b.sim, a.sim) })
	var refs []DateReference
	for _, v := range votes {
		if slices.ContainsFunc(refs, func(r DateReference) bool { return sameDay(r.Taken, v.it.Taken) }) {
			continue
		}
		refs = append(refs, DateReference{v.it.ID, v.it.Taken})
		if len(refs) == maxDateRefs {
			break
		}
	}
	return refs
}

// The closest five distinct days get one vote each, even if a burst
// contains hundreds of frames. A split vote or conflicting people abstain.
func (idx *dateIndex) faceYear(p *datePhoto) DateHint {
	var result DateHint
	for _, f := range p.faces {
		ranked := idx.faceDays(p, f)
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
	if result.Year != 0 {
		return result
	}
	return idx.estimateFaceYear(p)
}

// A file modification time must neither support nor veto a scene match.
// Manual checks can also find a copy in another folder (e.g. a scanned print).
func (l *Library) sceneHints(idx *dateIndex, p *datePhoto, manual bool) []DateHint {
	it := p.it
	base, src := it.Taken, it.TakenSrc
	if src == SrcNumber {
		base, src = it.dateBase, it.dateBaseSrc
	}
	date := time.Unix(base, 0).UTC()
	var best, frame sceneMatch
	var similar []sceneMatch
	var lower, upper *Item
	prefix, num, number := p.prefix, p.number, p.numbered
	lo, hi := num-101, num+101
	var nearby []numbered
	folderKey := path.Dir(l.favKey(it))
	for _, q := range idx.folders[folderKey] {
		b := q.it
		if b.ID == it.ID {
			continue
		}
		tm := time.Unix(b.Taken, 0).UTC()
		if !manual && src == "folder" && (tm.Year() != date.Year() || !it.dateYearOnly && tm.Month() != date.Month()) {
			continue
		}
		m := matchScene(p, q)
		if manual && (m.distance < 18 || m.convincing()) {
			similar = append(similar, m)
		}
		if m.score > best.score {
			best = m
		}
		if m.distance < 18 && (frame.it == nil || m.distance < frame.distance) {
			frame = m
		}
		if !number || it.Model != "" && b.Model != "" && (it.Model != b.Model || it.Make != b.Make) {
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
		if d := numberEstimate(nearby, num, it, true); d.first != nil {
			out = append(out, DateHint{Source: "near", Taken: d.taken, Clock: true, Photos: d.photos()})
		}
	}
	if manual && p.sig != nil {
		for dir, folder := range idx.folders {
			if dir == folderKey {
				continue
			}
			for _, q := range folder {
				if q.it.ID == it.ID {
					continue
				}
				if d := frameDistance(p.sig, q.sig); d < 12 {
					m := matchScene(p, q)
					similar = append(similar, m)
					if frame.it == nil || d < frame.distance {
						frame = m
					}
				}
			}
		}
	}
	if !best.convincing() {
		best = sceneMatch{}
	}
	conflict := frame.it != nil && best.it != nil && !sameDay(frame.it.Taken, best.it.Taken)
	for _, m := range []sceneMatch{frame, best} {
		if m.it == nil || !manual && conflict {
			continue
		}
		if slices.ContainsFunc(out, func(h DateHint) bool { return len(h.Refs) > 0 && h.Refs[0] == m.it.ID }) {
			continue
		}
		source := "scene"
		if m.distance < 18 {
			source = "frame"
		}
		out = append(out, DateHint{Source: source, Taken: m.it.Taken, Refs: []string{m.it.ID}})
	}
	if len(similar) > 0 {
		// Keep the first photo tied to the suggestion and its AI event verdict.
		slices.SortStableFunc(similar, func(a, b sceneMatch) int {
			if a.distance < 18 && b.distance < 18 {
				return cmp.Compare(a.distance, b.distance)
			}
			if a.distance < 18 {
				return -1
			}
			if b.distance < 18 {
				return 1
			}
			return cmp.Compare(b.score, a.score)
		})
		for i, h := range out {
			if h.Source != "frame" && h.Source != "scene" {
				continue
			}
			photos := []DateReference{{h.Refs[0], h.Taken}}
			for _, m := range similar {
				if (m.distance < 18) != (h.Source == "frame") || m.it.ID == h.Refs[0] {
					continue
				}
				photos = append(photos, DateReference{m.it.ID, m.it.Taken})
				if len(photos) == maxDateRefs {
					break
				}
			}
			out[i].Photos = photos
		}
	}
	if lower != nil && upper != nil && lower.Taken <= upper.Taken && sameDay(lower.Taken, upper.Taken) &&
		lower.Model != "" && lower.Make == upper.Make && lower.Model == upper.Model {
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
	idx := l.dateIndex(l.reviewItems())
	p := idx.photo(l, it)
	hints := stampHints(l.currentStamp(it))
	hints = append(hints, l.sceneHints(idx, p, true)...)
	h := idx.faceYear(p)
	h.Photos = idx.faceReferences(p)
	if h.Year != 0 || len(h.Photos) > 0 {
		if h.Year == 0 {
			h.Source = "matches"
		}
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
	hints = l.withDateReading(it, hints)
	// Offer the file timestamp last in the shared editor. Keep it out of
	// automatic review candidates and comparisons with other photos.
	if t := fileWall(it); t != 0 {
		hints = append(hints, DateHint{Source: "mtime", Taken: t, Clock: true})
	}
	return hints, l.stampJob.client != nil || l.OCRApplies(it)
}
