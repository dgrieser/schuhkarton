package gallery

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// Quick rounds: a handful of faces, one after the other, for somebody to
// name or to approve. Which faces is chosen for the most gain per answer
// (active learning):
//
// Naming: one face per unnamed group, the largest groups first. A name given
// there goes to that face and, as a hint, to the rest of its group (see
// HintGroup), so one answer names a whole group, not approved yet. The face
// shown is the group's most typical one (close to its centroid) that is also
// clear (detector sure, not small): the easiest to recognise.
//
// Approving: faces that have a name but are not approved, where the system
// is least sure (uncertainty sampling): their likeness to the approved faces
// of their person is close to named_threshold, or another person is about as
// alike. Each is weighed by how many faces not approved of the same person
// look like it (an answer there stands for many), and people with few
// approved faces come first (they have least to be matched against). Near
// copies (a burst of photos) and the same photo are shown once.
//
// The answers become approved faces (names, approvals, "not this person"),
// which Neu zuordnen and grouping then match the others against.

// QuizFace is one face of a quick round.
type QuizFace struct {
	Detection *float32 `json:"detection,omitempty"` // detector score, absent for manual boxes
	Match     *float32 `json:"match,omitempty"`     // similarity, not the priority Score
	Item      string   `json:"item"`
	Idx       int      `json:"idx"`
	X         float32  `json:"x"`
	Y         float32  `json:"y"`
	W         float32  `json:"w"`
	H         float32  `json:"h"`
	Aspect    float64  `json:"aspect"`
	V         string   `json:"v"`               // version of the item's pictures
	Video     bool     `json:"video,omitempty"` // found in a video: shown on its frame at T
	T         float32  `json:"t,omitempty"`     // the second of the video it was found at
	MS        int      `json:"ms,omitempty"`    // the same in whole milliseconds: its frame (FrameJPEG)
	Person    string   `json:"person,omitempty"`
	Name      string   `json:"name,omitempty"`     // the name it has now (approving)
	Alt       string   `json:"alt,omitempty"`      // the other named person most alike (approving)
	GroupKey  string   `json:"groupKey,omitempty"` // membership when the review list was shown
	Group     int      `json:"group,omitempty"`    // faces of its group (naming)
	Photos    int      `json:"photos,omitempty"`   // photos of its group (naming)
	Score     float32  `json:"score"`              // why it was chosen (larger: more worth it)
}

const (
	quizMax       = 30
	quizFirst     = 128  // fast first round while the full ranking is still cold
	quizSample    = 2000 // faces not approved looked at, at most (a small machine)
	quizRefs      = 200  // approved faces per person compared, at most
	quizDense     = 0.55 // likeness of two faces that stand for each other
	quizDup       = 0.85 // likeness of near copies (a burst)
	quizUncertain = 0.04 // how quickly the uncertainty falls off away from the threshold
)

// QuizFaces chooses up to n faces for a quick round: mode "name" or "approve".
// A person (approve only) limits the round to the faces of that person.
func (l *Library) QuizFaces(mode string, n int, person string) ([]QuizFace, error) {
	if n <= 0 || n > quizMax {
		n = 12
	}
	if !l.FaceStatus().Recognition && l.people.count() == 0 {
		return nil, ErrNoRecognition
	}
	switch {
	case person != "" && mode == "approve":
		p := l.Person(person)
		if p == nil || p.Name == "" {
			return nil, errors.New("unknown person")
		}
		return l.quizApproveOf(p.Name, n), nil
	case person != "":
		return nil, errors.New("a person only for approving")
	case mode == "name":
		return l.quizName(n), nil
	case mode == "approve":
		return l.quizApprove(n), nil
	}
	return nil, errors.New("unknown mode")
}

// QuizReview lists all pending questions (nil selection), or starts a round
// from a filtered snapshot in display order. Never substitute other faces
// for selections that were answered, regrouped or rescanned in the meantime.
func (l *Library) QuizReview(mode string, selection []QuizFace) ([]QuizFace, error) {
	if len(selection) > quizMax {
		return nil, errors.New("too many faces")
	}
	chosen := make(map[FaceRef]int, len(selection))
	for i, q := range selection {
		chosen[FaceRef{q.Item, q.Idx}] = i
	}
	var faces []QuizFace
	switch mode {
	case "name":
		faces = l.quizName(0)
	case "approve":
		cands, ids, refs := l.quizCandidates("")
		for i := range cands {
			c := &cands[i]
			if _, ok := chosen[FaceRef{c.it.ID, c.idx}]; selection != nil && !ok {
				continue
			}
			c.prepare()
			// Compare only to the assigned person's approved references
			// for the grid. Finding alternatives is work for a small round.
			var match *float32
			if own := refs[c.name]; own != nil {
				if v := quizLikeness(c, own); v > -2 {
					match = &v
				}
			}
			if selection != nil {
				c.alternative(refs)
			}
			l.mu.RLock()
			l.people.mu.RLock()
			if l.quizStill(c) {
				q := quizFace(c.it, c.idx)
				q.Person, q.Name, q.Alt, q.Match = ids[c.name], c.name, c.alt, match
				faces = append(faces, q)
			}
			l.people.mu.RUnlock()
			l.mu.RUnlock()
		}
	default:
		return nil, errors.New("unknown mode")
	}
	if selection == nil {
		return faces, nil
	}
	ordered := make([]QuizFace, len(selection))
	for _, q := range faces {
		if i, ok := chosen[FaceRef{q.Item, q.Idx}]; ok {
			old := selection[i]
			if sameQuizFace(old, q) && old.Person == q.Person && old.Name == q.Name && old.GroupKey == q.GroupKey {
				ordered[i] = q
			}
		}
	}
	out := ordered[:0]
	for _, q := range ordered {
		if q.Item != "" {
			out = append(out, q)
		}
	}
	return out, nil
}

func sameQuizFace(a, b QuizFace) bool {
	return a.Item == b.Item && a.Idx == b.Idx && a.V == b.V && a.MS == b.MS &&
		a.X == b.X && a.Y == b.Y && a.W == b.W && a.H == b.H
}

// A group ID can survive a regroup even if its membership has changed.
// Include the actual boxes so a rescan cannot swap another face into a slot.
// Caller holds l.mu.
func (l *Library) quizGroupKey(refs []FaceRef) string {
	h := sha256.New()
	for _, r := range refs {
		it := l.byID[r.Item]
		if it != nil && r.Idx >= 0 && r.Idx < len(it.Faces) {
			f := it.Faces[r.Idx]
			fmt.Fprintf(h, "%s:%s:%g:%g:%g:%g:%g\n", r.key(), it.Key(), f.X, f.Y, f.W, f.H, f.T)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:16])
}

// quizFace fills in a face of an item; the caller holds l.mu.
func quizFace(it *Item, idx int) QuizFace {
	f := it.Faces[idx]
	q := QuizFace{Item: it.ID, Idx: idx, X: f.X, Y: f.Y, W: f.W, H: f.H, Aspect: it.Aspect, V: it.Key()[:8], Video: it.Kind == Video, T: f.T, MS: FrameMS(f.T)}
	if !f.Manual && f.Score > 0 {
		score := f.Score
		q.Detection = &score
	}
	return q
}

// quizKind tells whether the faces of an item come into the quick rounds:
// photos, and videos (shown on the frame the face was found in); not the
// video of a live photo (its faces are those of the photo).
func quizKind(it *Item) bool {
	return it.Kind == Photo || (it.Kind == Video && it.LivePhoto == "")
}

// QuizCounts counts decisions across all rounds. Ranking, sampling and the
// one-photo-per-round rule only affect which questions appear together.
func (l *Library) QuizCounts() (name, approve int) {
	gone := l.pendingIDs(OpDelete)
	s := l.people
	l.mu.RLock()
	defer l.mu.RUnlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	groups := make(map[*Person]bool)
	for _, it := range l.items {
		if gone[it.ID] || !quizKind(it) {
			continue
		}
		for i, f := range it.Faces {
			k := FaceRef{it.ID, i}.key()
			label := s.labels[k]
			p := s.byID[s.byFace[k]]
			switch {
			case p == nil:
				if quizLone(it, f, label) {
					name++
				}
			case p.Name == "":
				if quizGroupFace(f, label) {
					groups[p] = true
				}
			case quizApproval(it, f, label, p.Name):
				approve++
			}
		}
	}
	return name + len(groups), approve
}

func quizGroupFace(f Face, label string) bool {
	return label == "" && !f.Cut()
}

func quizLone(it *Item, f Face, label string) bool {
	return !f.OK && quizGroupFace(f, label) && clarity(it, f) >= quizLoneClear
}

// A rejection leaves the face open for other names. The old assignment
// can outlive the answer until background grouping catches up.
func quizApproval(it *Item, f Face, label, name string) bool {
	return name != "" && !it.FacesOK && !f.Cut() && !faceKept(f, approvedLabel(label)) &&
		(f.Emb != nil || f.Emb2 != nil) && !rejects(label, name)
}

// clarity is how easy a face is to recognise: the detector's certainty and
// its size in the picture (150 px on the short side and more count fully).
func clarity(it *Item, f Face) float32 {
	short := float32(150)
	if it.W > 0 && it.H > 0 {
		short = min(f.W*float32(it.W), f.H*float32(it.H))
	}
	return 0.5*min(f.Score, 1) + 0.5*min(short/150, 1)
}

func (l *Library) quizName(n int) []QuizFace {
	gone := l.pendingIDs(OpDelete)
	all := n == 0 // list every question, including several on one photo
	s := l.people
	type group struct {
		id     string
		refs   []FaceRef
		cent   []float32
		photos int
	}
	s.mu.RLock()
	var groups []group
	for _, p := range s.people {
		if p.Name == "" {
			photos := p.Count
			if len(gone) > 0 {
				removed := make(map[string]bool)
				for _, r := range p.refs {
					if gone[r.Item] {
						removed[r.Item] = true
					}
				}
				photos -= len(removed)
			}
			groups = append(groups, group{p.ID, p.refs, p.cent, photos})
		}
	}
	// As in QuizCounts, use the current assignments. A single-photo
	// recheck can update them before group references are rebuilt.
	grouped := make(map[string]string, len(s.byFace))
	for k, id := range s.byFace {
		if s.byID[id] != nil {
			grouped[k] = id
		}
	}
	labels := make(map[string]string, len(s.labels))
	for k, v := range s.labels {
		labels[k] = v
	}
	s.mu.RUnlock()
	sort.SliceStable(groups, func(a, b int) bool {
		if groups[a].photos != groups[b].photos {
			return groups[a].photos > groups[b].photos
		}
		return len(groups[a].refs) > len(groups[b].refs)
	})
	var out []QuizFace
	seen := map[string]bool{} // photos shown already
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, g := range groups {
		if !all && len(out) >= n {
			break
		}
		best, bestV := -1, float32(-9)
		var bestIt *Item
		var match *float32
		size := len(g.refs)
		for k, r := range g.refs {
			if gone[r.Item] {
				size--
				continue
			}
			it := l.byID[r.Item]
			if it == nil || !quizKind(it) || r.Idx >= len(it.Faces) || seen[it.ID] {
				continue
			}
			key := r.key()
			if grouped[key] != g.id || !quizGroupFace(it.Faces[r.Idx], labels[key]) {
				continue
			}
			f := it.Faces[r.Idx]
			typical := float32(0)
			var similarity *float32
			if len(f.Emb) > 0 && len(f.Emb) == len(g.cent) {
				if nn := dot(f.Emb, f.Emb); nn > 0 {
					similarity = &typical
					typical = dot(f.Emb, g.cent) / float32(math.Sqrt(float64(nn)))
				}
			}
			if v := typical + 0.6*clarity(it, f); v > bestV {
				best, bestV, bestIt, match = k, v, it, similarity
			}
		}
		if best < 0 {
			continue
		}
		q := quizFace(bestIt, g.refs[best].Idx)
		q.Match = match
		if all {
			q.GroupKey = l.quizGroupKey(g.refs)
		}
		q.Person, q.Group, q.Photos, q.Score = g.id, size, g.photos, float32(g.photos)
		seen[bestIt.ID] = !all
		out = append(out, q)
	}
	// fewer groups than the round is long: faces alike no other (each its own), the clearest
	// first, so every round is about as long
	if all || len(out) < n {
		type lone struct {
			it    *Item
			idx   int
			clear float32
		}
		var lones []lone
		for _, it := range l.items {
			if gone[it.ID] || !quizKind(it) || seen[it.ID] {
				continue
			}
			for i, f := range it.Faces {
				k := FaceRef{Item: it.ID, Idx: i}.key()
				if grouped[k] == "" && quizLone(it, f, labels[k]) {
					lones = append(lones, lone{it, i, clarity(it, f)})
				}
			}
		}
		sort.SliceStable(lones, func(a, b int) bool { return lones[a].clear > lones[b].clear })
		for _, c := range lones {
			if !all && len(out) >= n {
				break
			}
			if seen[c.it.ID] {
				continue
			}
			q := quizFace(c.it, c.idx)
			q.Photos, q.Score = 1, c.clear
			seen[c.it.ID] = !all
			out = append(out, q)
		}
	}
	return out
}

// quizLoneClear is how clear a face alike no other must be to be asked for
// (a blurred face in the background is not worth a question).
const quizLoneClear = 0.6

// quizCand is a face not approved that has a name, for approving.
type quizCand struct {
	it    *Item
	idx   int
	name  string
	label string    // "!…": the people it is not
	alt   string    // the other person most alike
	emb   []float32 // unit (once sampled)
	raw2  []int8
	emb2  []float32
	clear float32 // clarity, taken under the lock
	value float32
	match *float32 // likeness to the proposed person, when comparable
}

// quizRanking is the faces worth approving, most worth it first, as
// quizRank found them; the next round takes from it at once (ranking takes
// seconds on a small machine) and it is made again in the background.
type quizRanking struct {
	at    time.Time
	cands []quizCand
	idOf  map[string]string // name -> person id
	names int               // people with faces in it
}

// quizFresh is how long a ranking serves rounds: the faces in it are
// checked again when picked (approved meanwhile, another name), only their
// order may be a little behind.
const quizFresh = 15 * time.Minute

// quizWarm is when after the start the first ranking is made.
var quizWarm = 2 * time.Minute

func (l *Library) quizApprove(n int) []QuizFace {
	l.quizMu.Lock()
	r := l.quizRank
	l.quizMu.Unlock()
	if out := l.pickQuiz(r, n); len(out) == n {
		if time.Since(r.at) > quizFresh {
			l.rankQuizSoon()
		}
		return out
	}
	// A full ranking takes several seconds on the Pi. Score a smaller
	// sample with the same references and acceptance rules for a cold
	// or exhausted round. Don't report a short round just due to sampling.
	r = l.rankQuiz(runtime.NumCPU(), quizFirst)
	out := l.pickQuiz(r, n)
	if len(r.cands) == quizFirst {
		if len(out) < n {
			return l.pickQuiz(l.rankQuiz(runtime.NumCPU(), quizSample), n)
		}
		if l.bgCtx != nil {
			l.rankQuizSoon()
		}
	}
	return out
}

// quizApproveOf chooses the faces of one person to approve: ranked right
// away over all of that person's faces (no sample, not kept: the ranking of
// all people stays as it is).
func (l *Library) quizApproveOf(name string, n int) []QuizFace {
	cands, idOf, names := l.quizRankNow(runtime.NumCPU(), name, quizSample)
	return l.pickQuiz(&quizRanking{at: time.Now(), cands: cands, idOf: idOf, names: names}, n)
}

// rankQuizSoon ranks the faces again in the background (one at a time).
func (l *Library) rankQuizSoon() {
	if l.quizRanking.Swap(true) {
		return
	}
	l.Go(func() {
		defer l.quizRanking.Store(false)
		if !l.closing.Load() && (l.bgCtx == nil || background.Wait(l.bgCtx) == nil) {
			l.rankQuiz(bgWorkers(), quizSample)
		}
	})
}

// rankQuiz ranks the faces not approved by how much an answer is worth
// and keeps the ranking for the next rounds.
func (l *Library) rankQuiz(workers, sample int) *quizRanking {
	cands, idOf, names := l.quizRankNow(workers, "", sample)
	r := &quizRanking{at: time.Now(), cands: cands, idOf: idOf, names: names}
	l.quizMu.Lock()
	l.quizRank = r
	l.quizMu.Unlock()
	return r
}

// quizCandidates collects the open assignments and the approved references
// once. Both the review list and quick rounds compare against these faces.
func (l *Library) quizCandidates(only string) ([]quizCand, map[string]string, map[string]*rematchRef) {
	gone := l.pendingIDs(OpDelete)
	s := l.people
	s.mu.RLock()
	labels := make(map[string]string, len(s.labels))
	for k, v := range s.labels {
		labels[k] = v
	}
	personOf := make(map[string]string, len(s.byFace))
	idOf := map[string]string{}
	for k, id := range s.byFace {
		if p := s.byID[id]; p != nil && p.Name != "" {
			personOf[k] = p.Name
			idOf[p.Name] = p.ID
		}
	}
	s.mu.RUnlock()

	refs := map[string]*rematchRef{}
	var cands []quizCand
	l.mu.RLock()
	for _, it := range l.items {
		if gone[it.ID] {
			continue
		}
		for i, f := range it.Faces {
			key := FaceRef{it.ID, i}.key()
			label := labels[key]
			if name := personOf[key]; quizKind(it) && quizApproval(it, f, label, name) {
				if only != "" && name != only {
					continue
				}
				cands = append(cands, quizCand{it: it, idx: i, name: name, label: label, emb: f.Emb, raw2: f.Emb2, clear: clarity(it, f)})
				continue
			}
			if f.Cut() || !faceKept(f, approvedLabel(label)) {
				continue
			}
			name := ""
			switch {
			case label == labelHidden, label == labelNoFace, strings.HasPrefix(label, "!"):
			case label != "":
				name = label
			default:
				name = personOf[key]
			}
			if name == "" {
				continue
			}
			r := refs[name]
			if r == nil {
				r = &rematchRef{name: name}
				refs[name] = r
			}
			if f.Emb != nil && len(r.f1) < quizRefs {
				r.f1 = append(r.f1, normalize(f.Emb))
			}
			if f.Emb2 != nil && len(r.f2) < quizRefs {
				r.f2 = append(r.f2, unit2(f.Emb2))
			}
		}
	}
	l.mu.RUnlock()
	for _, r := range refs {
		r.cent1, r.cent2 = meanUnit(r.f1), meanUnit(r.f2)
	}
	return cands, idOf, refs
}

func (c *quizCand) prepare() {
	if c.emb != nil {
		c.emb = normalize(c.emb)
	}
	if c.raw2 != nil {
		c.emb2 = unit2(c.raw2)
	}
}

func (c *quizCand) alternative(refs map[string]*rematchRef) float32 {
	sOther := float32(-1)
	for name, r := range refs {
		if name != c.name && !rejects(c.label, name) {
			if v := quizCentroid(c, r); v > sOther-0.1 { // only close ones face by face
				if v2 := quizLikeness(c, r); v2 > sOther || c.alt == "" {
					sOther, c.alt = max(sOther, v2), name
				}
			}
		}
	}
	return sOther
}

// quizRankNow ranks the faces not approved; only: those of this name alone
// (the approved faces of all people still count, for the one most alike).
func (l *Library) quizRankNow(workers int, only string, sample int) ([]quizCand, map[string]string, int) {
	cands, idOf, refs := l.quizCandidates(only)
	if len(cands) == 0 {
		return nil, idOf, 0
	}
	// a sample, the same share of every person (a small machine: the work grows
	// with the faces looked at times the approved faces)
	total := map[string]int{}
	for _, c := range cands {
		total[c.name]++
	}
	if len(cands) > sample {
		rand.Shuffle(len(cands), func(a, b int) { cands[a], cands[b] = cands[b], cands[a] })
		cands = cands[:sample]
	}
	for k := range cands { // unit length, for the sample only
		cands[k].prepare()
	}
	byName := map[string][]int{}
	for k, c := range cands {
		byName[c.name] = append(byName[c.name], k)
	}
	need := l.people.threshNamed
	var wg sync.WaitGroup
	next := make(chan int)
	for range workers {
		wg.Add(1)
		go func() {
			background.LowerThread()
			defer wg.Done()
			for k := range next {
				c := &cands[k]
				// uncertainty: near the threshold, or another person about as alike
				u := float32(1)
				if own := refs[c.name]; own != nil && (own.cent1 != nil || own.cent2 != nil) {
					sOwn := quizLikeness(c, own)
					if sOwn > -2 {
						c.match = &sOwn
					}
					sOther := c.alternative(refs)
					margin := min(sOwn-need, sOwn-sOther)
					u = float32(1 / (1 + math.Exp(float64(margin/quizUncertain))))
				}
				// how many faces of the person not approved look like it (in the sample,
				// scaled to all of them)
				same := byName[c.name]
				d := 0
				for _, j := range same {
					if j != k && len(c.emb) > 0 && len(cands[j].emb) == len(c.emb) && dot(c.emb, cands[j].emb) >= quizDense {
						d++
					}
				}
				dense := float64(d) * float64(total[c.name]) / float64(len(same))
				// people with few approved faces first: below some 50 they are
				// recognised far worse (on a real library: a quarter to a half
				// of their faces named right, nine in ten with 100 and more)
				anchors := 0
				if r := refs[c.name]; r != nil {
					anchors = max(len(r.f1), len(r.f2))
				}
				boost := 1 + 3/(1+float32(anchors)/10)
				c.value = (0.25 + u) * float32(math.Log(2+dense)) * boost * (0.5 + c.clear)
			}
		}()
	}
	for k := range cands {
		next <- k
	}
	close(next)
	wg.Wait()
	sort.Slice(cands, func(a, b int) bool { return cands[a].value > cands[b].value })
	return cands, idOf, len(byName)
}

// pickQuiz takes the most worth it from a ranking: spread over people, no
// photo twice, no near copies, and only faces still as they were ranked
// (not approved meanwhile, the same name, the item still there).
func (l *Library) pickQuiz(r *quizRanking, n int) []QuizFace {
	gone := l.pendingIDs(OpDelete)
	if r == nil || len(r.cands) == 0 {
		return nil
	}
	cands := r.cands
	perName := map[string]int{}
	most := max(2, (n+r.names-1)/max(1, r.names)+1)
	seen := map[string]bool{}
	var picked []*quizCand
	var out []QuizFace
	s := l.people
	l.mu.RLock() // the library first, then the people (as dropDuplicateFaces)
	defer l.mu.RUnlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k := range cands {
		c := &cands[k]
		if len(out) >= n {
			break
		}
		if gone[c.it.ID] || seen[c.it.ID] || perName[c.name] >= most || c.idx >= len(c.it.Faces) {
			continue
		}
		if !l.quizStill(c) {
			continue
		}
		dup := false
		for _, p := range picked {
			if len(c.emb) > 0 && len(p.emb) == len(c.emb) && dot(c.emb, p.emb) >= quizDup {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		picked = append(picked, c)
		seen[c.it.ID] = true
		perName[c.name]++
		q := quizFace(c.it, c.idx)
		q.Name, q.Person, q.Score, q.Alt, q.Match = c.name, r.idOf[c.name], c.value, c.alt, c.match
		out = append(out, q)
	}
	return interleave(out)
}

// quizStill tells whether a ranked face is still to approve as ranked; the
// caller holds l.mu and l.people.mu (read).
func (l *Library) quizStill(c *quizCand) bool {
	if l.byID[c.it.ID] != c.it || !quizKind(c.it) || c.idx >= len(c.it.Faces) {
		return false // rescanned or removed
	}
	s := l.people
	key := FaceRef{c.it.ID, c.idx}.key()
	label := s.labels[key]
	if label != c.label || !quizApproval(c.it, c.it.Faces[c.idx], label, c.name) {
		return false // answered meanwhile
	}
	p := s.byID[s.byFace[key]]
	return p != nil && p.Name == c.name
}

// interleave orders the faces so the same person does not come twice in a
// row where another can come between (each person's faces keep their order,
// the most worth it first).
func interleave(fs []QuizFace) []QuizFace {
	var names []string
	by := map[string][]QuizFace{}
	for _, f := range fs {
		if by[f.Name] == nil {
			names = append(names, f.Name)
		}
		by[f.Name] = append(by[f.Name], f)
	}
	out := make([]QuizFace, 0, len(fs))
	for len(out) < len(fs) {
		for _, n := range names {
			if len(by[n]) > 0 {
				out = append(out, by[n][0])
				by[n] = by[n][1:]
			}
		}
	}
	return out
}

// quizCentroid is a face's likeness to a person's approved centroids.
func quizCentroid(c *quizCand, r *rematchRef) float32 {
	s1, s2 := float32(-2), float32(-2)
	if len(c.emb) > 0 && len(c.emb) == len(r.cent1) {
		s1 = dot(c.emb, r.cent1)
	}
	if len(c.emb2) > 0 && len(c.emb2) == len(r.cent2) {
		s2 = dot(c.emb2, r.cent2)
	}
	return fuse(s1, s2)
}

// quizLikeness is a face's likeness to a person's approved faces, as
// Neu zuordnen measures it (the better of centroid and nearest faces, both
// systems).
func quizLikeness(c *quizCand, r *rematchRef) float32 {
	s1 := float32(-2)
	if len(c.emb) > 0 {
		if len(c.emb) == len(r.cent1) {
			s1 = dot(c.emb, r.cent1)
		}
		if len(r.f1) > 0 {
			s1 = max(s1, knnLikeness(c.emb, r.f1))
		}
	}
	s2 := float32(-2)
	if len(c.emb2) > 0 && len(r.f2) > 0 {
		s2 = knnLikeness(c.emb2, r.f2)
	}
	return fuse(s1, s2)
}

// HintGroup gives the faces of a group (a person's faces as grouped now)
// the name as their hint, except one face (the one named by hand) and faces
// approved or labeled: the group follows the name, not approved. It returns
// the hints before, for RestoreHints.
func (l *Library) HintGroup(person, name string, except FaceRef) (map[string]string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == labelHidden || name == labelNoFace || strings.HasPrefix(name, "!") {
		return nil, errors.New("not a name")
	}
	s := l.people
	s.mu.RLock()
	p := s.byID[person]
	var refs []FaceRef
	if p != nil {
		refs = p.refs
	}
	labeled := map[FaceRef]bool{}
	for _, r := range refs {
		if s.labels[r.key()] != "" {
			labeled[r] = true
		}
	}
	s.mu.RUnlock()
	if p == nil {
		return nil, errors.New("unknown person")
	}
	prev := map[string]string{}
	l.mu.Lock()
	byItem := map[*Item][]int{}
	for _, r := range refs {
		if r == except || labeled[r] {
			continue
		}
		if it := l.byID[r.Item]; it != nil && r.Idx < len(it.Faces) && !it.FacesOK && !it.Faces[r.Idx].OK && !it.Faces[r.Idx].Manual {
			byItem[it] = append(byItem[it], r.Idx)
		}
	}
	for it, idx := range byItem {
		faces := append([]Face(nil), it.Faces...) // copy on write: grouping reads snapshots without the lock
		for _, i := range idx {
			prev[FaceRef{it.ID, i}.key()] = faces[i].Hint
			faces[i].Hint = name
		}
		it.Faces = faces
	}
	l.mu.Unlock()
	if len(prev) > 0 {
		l.markDirty()
	}
	return prev, nil
}

// RejectFace says a face is not the named person (adds the name to those
// it is not), whoever it is grouped with now. It returns the label before.
func (l *Library) RejectFace(item string, idx int, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, "!") || name == labelHidden || name == labelNoFace || strings.Contains(name, rejectSep) {
		return "", errors.New("not a name")
	}
	l.promoteNow.Store(true)
	s := l.people
	k := FaceRef{item, idx}.key()
	t0 := time.Now()
	s.mu.Lock()
	tLock := time.Since(t0)
	prev := s.labels[k]
	if approvedLabel(prev) && prev != name {
		s.mu.Unlock()
		return prev, errors.New("the face has another name now")
	}
	if prev == name { // named so by hand before: now said not to be
		s.labels[k] = withReject("", name)
	} else {
		s.labels[k] = withReject(prev, name)
	}
	s.mu.Unlock()
	t1 := time.Now()
	if err := s.save(); err != nil {
		return prev, err
	}
	t2 := time.Now()
	l.regroup()
	l.logSlowLabel("reject", tLock, t2.Sub(t1), time.Since(t2))
	return prev, nil
}

// RejectNamed says faces are none of the people named now (each name goes
// to those they are not): a face of the item, or with group the faces of its
// group (as grouped now) not settled by a label nor approved. Names given
// later are not meant. It returns the labels before (keys "item:idx").
func (l *Library) RejectNamed(item string, idx int, group bool) (map[string]string, error) {
	s := l.people
	self := FaceRef{item, idx}
	refs := []FaceRef{self}
	s.mu.RLock()
	if group {
		if p := s.byID[s.byFace[self.key()]]; p != nil && p.Name == "" {
			refs = append([]FaceRef(nil), p.refs...)
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, p := range s.people {
		if p.Name != "" && !seen[p.Name] {
			seen[p.Name] = true
			names = append(names, p.Name)
		}
	}
	// names given just now are in the labels before grouping caught up
	for _, v := range s.labels {
		if approvedLabel(v) && v != labelHidden && v != labelNoFace && !seen[v] {
			seen[v] = true
			names = append(names, v)
		}
	}
	s.mu.RUnlock()
	if len(names) == 0 {
		return nil, errors.New("nobody is named yet")
	}
	sort.Strings(names)
	// the faces there are, not approved (the one asked about always)
	l.mu.RLock()
	var faces []FaceRef
	for _, r := range refs {
		it := l.byID[r.Item]
		if it == nil || r.Idx < 0 || r.Idx >= len(it.Faces) {
			continue
		}
		if f := it.Faces[r.Idx]; r != self && (f.OK || f.Manual || it.FacesOK) {
			continue
		}
		faces = append(faces, r)
	}
	l.mu.RUnlock()
	if len(faces) == 0 {
		return nil, errors.New("unknown face")
	}
	l.promoteNow.Store(true)
	prev := map[string]string{}
	s.mu.Lock()
	for _, r := range faces {
		k := r.key()
		cur := s.labels[k]
		if r != self && cur != "" && !strings.HasPrefix(cur, "!") {
			continue // named, hidden or no face by somebody: stays
		}
		if r == self && approvedLabel(cur) && cur != labelHidden && cur != labelNoFace {
			cur = "" // named before: now none of them
		}
		next := cur
		for _, n := range names {
			next = withReject(next, n)
		}
		prev[k] = s.labels[k]
		s.labels[k] = next
	}
	s.mu.Unlock()
	if err := s.save(); err != nil {
		return prev, err
	}
	l.regroup()
	return prev, nil
}

// HintUndoPrefix marks the hints before in the undo of a face name (history).
const HintUndoPrefix = "hint:"

// RestoreHints sets hints back (key "item:idx" -> hint), as HintGroup
// returned them. It returns how many faces there were for them.
func (l *Library) RestoreHints(hints map[string]string) int {
	l.mu.Lock()
	byItem := map[*Item]map[int]string{}
	for k, h := range hints {
		id, rest, ok := strings.Cut(k, ":")
		it := l.byID[id]
		i, err := strconv.Atoi(rest)
		if !ok || err != nil || it == nil || i < 0 || i >= len(it.Faces) {
			continue
		}
		if byItem[it] == nil {
			byItem[it] = map[int]string{}
		}
		byItem[it][i] = h
	}
	n := 0
	for it, hs := range byItem {
		faces := append([]Face(nil), it.Faces...)
		for i, h := range hs {
			faces[i].Hint = h
			n++
		}
		it.Faces = faces
	}
	l.mu.Unlock()
	if len(byItem) > 0 {
		l.markDirty()
		l.regroup()
	}
	return n
}
