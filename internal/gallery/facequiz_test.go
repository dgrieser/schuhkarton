package gallery

import (
	"fmt"
	"testing"
)

// TestQuizRounds: naming shows one face per unnamed group, the largest
// first; a name given with the group's hint names the group (not
// approved); approving then shows those faces, no photo twice.
func TestQuizRounds(t *testing.T) {
	var files []string
	for i := range 7 {
		files = append(files, fmt.Sprintf("p%d.jpg", i))
	}
	l, _ := testLib(t, append(files, "lone.jpg", "blur.jpg")...)
	l.faces = &listFaces{}
	x, y := []float32{1, 0, 0, 0}, []float32{0, 1, 0, 0}
	wobble := func(e []float32, k int) []float32 {
		return normalize([]float32{e[0] + .02*float32(k), e[1] + .015*float32(k%3), e[2] + .01*float32(k), e[3]})
	}
	items := map[string]*Item{}
	for _, f := range files {
		items[f] = byRel(l, f)
	}
	lone, blur := byRel(l, "lone.jpg"), byRel(l, "blur.jpg")
	l.mu.Lock()
	for i, f := range files {
		e := x // four photos of one person, three of another
		if i >= 4 {
			e = y
		}
		it := items[f]
		it.Faces = []Face{{X: .3, Y: .3, W: .3, H: .3, Score: .99, Emb: wobble(e, i)}}
		it.FacesDone = true
	}
	// a face alike no other, clear; and one too small to ask for
	lone.W, lone.H = 1000, 1000
	lone.Faces = []Face{{X: .3, Y: .3, W: .3, H: .3, Score: .99, Emb: []float32{0, 0, 1, 0}}}
	blur.W, blur.H = 1000, 1000
	blur.Faces = []Face{{X: .3, Y: .3, W: .02, H: .02, Score: .5, Emb: []float32{0, 0, 0, 1}}}
	lone.FacesDone, blur.FacesDone = true, true
	l.mu.Unlock()
	l.recluster()

	if name, approve := l.QuizCounts(); name != 3 || approve != 0 {
		t.Fatalf("two groups and one clear single: %d to name, %d to approve", name, approve)
	}
	q, err := l.QuizFaces("name", 5, "")
	if err != nil {
		t.Fatal(err)
	}
	// the groups first, then the round filled with the clear face alike no other
	if len(q) != 3 || q[0].Photos != 4 || q[1].Photos != 3 || q[2].Item != lone.ID || q[2].Person != "" {
		t.Fatalf("name round: %+v", q)
	}
	// named with the group: the other faces of the group follow, not approved
	first := q[0]
	hints, err := l.HintGroup(first.Person, "Xaver", FaceRef{first.Item, first.Idx})
	if err != nil || len(hints) != 3 {
		t.Fatalf("hints %v %v", hints, err)
	}
	if _, err := l.LabelFace(first.Item, first.Idx, "Xaver"); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, it := range items {
		if _, name := l.FacePerson(it.ID, 0); name == "Xaver" {
			named++
			if f, _ := l.FaceApproval(it); f[0] && it.ID != first.Item {
				t.Errorf("%s approved by the group's name", it.Rel)
			}
		}
	}
	if named != 4 {
		t.Errorf("%d faces named Xaver, want 4", named)
	}
	if name, approve := l.QuizCounts(); name != 2 || approve != 3 {
		t.Fatalf("after naming: %d to name, %d to approve", name, approve)
	}
	if q, _ := l.QuizFaces("name", 5, ""); len(q) != 2 || q[0].Photos != 3 || q[1].Item != lone.ID {
		t.Errorf("name round after naming: %+v", q)
	}

	sample, _, _ := l.quizRankNow(1, "", 1)
	if len(sample) != 1 {
		t.Fatal("foreground ranking did not respect its sample size")
	}
	a, err := l.QuizFaces("approve", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(a) == 0 {
		t.Fatal("nothing to approve")
	}
	seen := map[string]bool{}
	for _, f := range a {
		if f.Name != "Xaver" || f.Item == first.Item || seen[f.Item] {
			t.Errorf("approve round: %+v", f)
		}
		seen[f.Item] = true
	}
	// "no" to the name shown: the face is not that person any more, not approved
	no := a[0]
	if prev, err := l.RejectFace(no.Item, no.Idx, "Xaver"); err != nil || prev != "" {
		t.Fatalf("reject: %q %v", prev, err)
	}
	if _, name := l.FacePerson(no.Item, no.Idx); name == "Xaver" {
		t.Error("rejected face still Xaver")
	}
	if f, _ := l.FaceApproval(l.Get(no.Item)); f[no.Idx] {
		t.Error("rejected face approved")
	}
	// the next round comes from the ranking kept (no waiting), without the face answered
	l.quizMu.Lock()
	kept := l.quizRank
	l.quizMu.Unlock()
	if kept == nil {
		t.Fatal("no ranking kept")
	}
	for _, f := range l.pickQuiz(kept, 10) {
		if f.Item == no.Item && f.Idx == no.Idx {
			t.Error("face answered comes again")
		}
	}
	if _, err := l.RejectFace(first.Item, first.Idx, "Yvonne"); err == nil {
		t.Error("a face named otherwise said not to be somebody else")
	}
	// the other group is none of the named: all its faces, not approved, matched to nobody,
	// and no more asked about in a naming round
	if q, _ := l.QuizFaces("name", 5, ""); len(q) == 1 {
		y := q[0]
		prev, err := l.RejectNamed(y.Item, y.Idx, true)
		if err != nil || len(prev) != 3 {
			t.Fatalf("none of the named: %v %v", prev, err)
		}
		for k := range prev {
			var id string
			var i int
			fmt.Sscanf(k, "%12s:%d", &id, &i)
			if _, name := l.FacePerson(id, i); name != "" {
				t.Errorf("%s matched to %q", k, name)
			}
			if f, _ := l.FaceApproval(l.Get(id)); f[i] {
				t.Errorf("%s approved", k)
			}
		}
		if q, _ := l.QuizFaces("name", 5, ""); len(q) != 0 {
			t.Errorf("asked again: %+v", q)
		}
		if err := l.RestoreFaceLabels(prev); err != nil {
			t.Fatal(err)
		}
		if q, _ := l.QuizFaces("name", 5, ""); len(q) != 1 {
			t.Errorf("after undo: %+v", q)
		}
	}
	// undo of the group's hints
	l.RestoreHints(hints)
	for k := range hints {
		var id string
		var i int
		fmt.Sscanf(k, "%12s:%d", &id, &i)
		if h := l.ItemFaces(l.Get(id))[0].Hint; h != "" {
			t.Errorf("hint of %s kept: %q", k, h)
		}
	}
	if _, err := l.QuizFaces("other", 3, ""); err == nil {
		t.Error("unknown mode accepted")
	}
}

func TestQuizCountOneQuestionForEightPhotos(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg", "h.jpg")
	l.mu.Lock()
	for _, it := range l.items {
		it.Faces = []Face{{W: .3, H: .3, Score: .99, Emb: []float32{1, 0}}}
		it.FacesDone = true
	}
	l.mu.Unlock()
	l.recluster()
	list := must(l.QuizReview("name", nil))
	if len(list) != 1 || list[0].Photos != 8 || list[0].Match == nil || *list[0].Match < .99 ||
		list[0].Detection == nil || *list[0].Detection != .99 || len(must(l.QuizReview("name", list))) != 1 {
		t.Fatalf("group review: %+v", list)
	}
	round := l.quizName(12)
	if n, _ := l.QuizCounts(); n != 1 || len(round) != n || round[0].Photos != 8 {
		t.Fatalf("want one question covering eight photos, got count %d and round %+v", n, round)
	}
	l.opsOn.Store(true)
	if _, err := l.Enqueue(OpDelete, "anna", false, DeleteArgs{IDs: []string{list[0].Item}}); err != nil {
		t.Fatal(err)
	}
	next := must(l.QuizReview("name", nil))
	if n, _ := l.QuizCounts(); n != 1 || len(next) != 1 || next[0].Item == list[0].Item || next[0].Photos != 7 || next[0].Group != 7 {
		t.Fatalf("expected a replacement from the remaining seven photos: %+v", next)
	}
}

// A round spreads questions over photos. Each eligible face on one photo
// still needs its own answer, even when another question goes first.
func TestQuizCounts(t *testing.T) {
	l, _ := testLib(t, "photo.jpg", "clip.jpg", "live.jpg")
	l.faces = &listFaces{}
	photo, clip, live := byRel(l, "photo.jpg"), byRel(l, "clip.jpg"), byRel(l, "live.jpg")
	clear := Face{W: .3, H: .3, Score: .99}
	cut := clear
	cut.X = 2
	l.mu.Lock()
	for _, it := range []*Item{photo, clip, live} {
		it.W, it.H = 1000, 1000
		it.Faces = []Face{clear}
	}
	clip.Kind, live.Kind, live.LivePhoto = Video, Video, photo.ID
	photo.Faces = []Face{clear, clear, cut, clear, clear, clear, clear,
		{Emb: []float32{1, 0}}, {Emb2: []int8{1, 0}}, {OK: true, Emb: []float32{1, 0}}, {}}
	l.mu.Unlock()
	s := l.people
	group := &Person{ID: "g", refs: []FaceRef{{photo.ID, 2}, {photo.ID, 3}}}
	named := &Person{ID: "n", Name: "Ben"}
	s.mu.Lock()
	s.people = []*Person{group, named}
	s.byID = map[string]*Person{"g": group, "n": named}
	key := func(i int) string { return FaceRef{photo.ID, i}.key() }
	s.byFace = map[string]string{key(2): "g", key(3): "g"}
	s.labels[key(3)], s.labels[key(4)], s.labels[key(5)], s.labels[key(6)] = "!Ben", labelNoFace, labelHidden, "Ben"
	for i := 7; i <= 10; i++ {
		named.refs = append(named.refs, FaceRef{photo.ID, i})
		s.byFace[key(i)] = "n"
	}
	s.mu.Unlock()

	check := func(wantName, wantApprove int) {
		t.Helper()
		names, approvals := must(l.QuizReview("name", nil)), must(l.QuizReview("approve", nil))
		if len(names) != wantName || len(approvals) != wantApprove {
			t.Fatalf("lists (%d, %d), want (%d, %d)", len(names), len(approvals), wantName, wantApprove)
		}
		for _, q := range names {
			if q.Match != nil || q.Detection == nil || *q.Detection != .99 {
				t.Fatalf("lone face scores: %+v", q)
			}
		}
		if name, approve := l.QuizCounts(); name != wantName || approve != wantApprove {
			t.Fatalf("counts (%d, %d), want (%d, %d)", name, approve, wantName, wantApprove)
		}
	}
	check(3, 2)
	list := must(l.QuizReview("approve", nil))
	if list[0].Match == nil || list[1].Match != nil {
		t.Fatal("only the first face has comparable approved references")
	}
	if round := l.quizName(12); len(round) != 2 {
		t.Fatalf("want one question per picture, got %d", len(round))
	}
	s.mu.Lock()
	s.labels[key(0)], s.labels[key(7)] = labelHidden, "Ben"
	s.mu.Unlock()
	check(2, 1)
	if round := must(l.QuizReview("approve", list)); len(round) != 1 || round[0].Idx != 8 {
		t.Fatalf("stale approval in round: %+v", round)
	}
	s.mu.Lock()
	delete(s.labels, key(0))
	delete(s.labels, key(7))
	s.mu.Unlock()
	check(3, 2)
	l.mu.Lock()
	photo.FacesOK = true
	l.mu.Unlock()
	check(3, 0)
}

func TestQuizRejectionBeforeRegroup(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "guess.jpg")
	l.faces = &listFaces{}
	a, b, guess := byRel(l, "a.jpg"), byRel(l, "b.jpg"), byRel(l, "guess.jpg")
	a.Faces = []Face{{Emb: []float32{1, 0}}}
	b.Faces = []Face{{Emb: []float32{0, 1}}}
	guess.Faces = []Face{{Emb: []float32{1, 0}, Hint: "Anna"}}
	l.people.labels[FaceRef{a.ID, 0}.key()] = "Anna"
	l.people.labels[FaceRef{b.ID, 0}.key()] = "Ben"
	l.recluster()
	id := l.PersonOf(guess.ID, 0)
	if p := l.Person(id); p == nil || p.Name != "Anna" {
		t.Fatal("expected a pending match for Anna")
	}

	// Keep the previous assignment throughout the next several rounds,
	// just as when answers arrive faster than background clustering.
	l.opt.AsyncRegroup = true
	l.people.clusterMu.Lock()
	defer l.people.clusterMu.Unlock()
	selected := must(l.QuizReview("approve", nil))
	check := func(want int) {
		t.Helper()
		if got := must(l.QuizReview("approve", selected)); len(got) != want {
			t.Errorf("filtered approval count %d, want %d", len(got), want)
		}
		if _, n := l.QuizCounts(); n != want {
			t.Errorf("approval count %d, want %d", n, want)
		}
		for _, person := range []string{id, ""} {
			got := must(l.QuizFaces("approve", 12, person))
			if len(got) != want || (want == 1 && (got[0].Item != guess.ID || got[0].Name != "Anna")) {
				t.Errorf("person %q: want %d prompts, got %+v", person, want, got)
			}
		}
	}
	check(1)
	must(l.RejectFace(guess.ID, 0, "Ben")) // a different name is still possible
	check(1)
	undo := must(l.RejectNamed(guess.ID, 0, false))
	check(0)
	check(0)
	if err := l.RestoreFaceLabels(undo); err != nil {
		t.Fatal(err)
	}
	check(1)
	must(l.RejectFace(guess.ID, 0, "Anna"))
	check(0)
}

// TestQuizApproveAlt: a face to approve comes with the other named person it
// is most alike, never one it was said not to be.
func TestQuizApproveAlt(t *testing.T) {
	var files []string
	for i := range 7 {
		files = append(files, fmt.Sprintf("p%d.jpg", i))
	}
	l, _ := testLib(t, files...)
	l.faces = &listFaces{}
	x, y := []float32{1, 0, 0, 0}, []float32{0, 1, 0, 0}
	wobble := func(e []float32, k int) []float32 {
		return normalize([]float32{e[0] + .02*float32(k), e[1] + .015*float32(k%3), e[2] + .01*float32(k), e[3]})
	}
	var items []*Item
	for _, f := range files {
		items = append(items, byRel(l, f))
	}
	l.mu.Lock()
	for i, it := range items {
		e := x
		if i >= 4 {
			e = y
		}
		it.Faces = []Face{{X: .3, Y: .3, W: .3, H: .3, Score: .99, Emb: wobble(e, i)}}
		it.FacesDone = true
	}
	l.mu.Unlock()
	l.recluster()
	q, _ := l.QuizFaces("name", 5, "")
	if len(q) != 2 {
		t.Fatalf("name round: %+v", q)
	}
	for k, name := range []string{"Xaver", "Yvonne"} {
		f := q[k]
		if _, err := l.HintGroup(f.Person, name, FaceRef{f.Item, f.Idx}); err != nil {
			t.Fatal(err)
		}
		if _, err := l.LabelFace(f.Item, f.Idx, name); err != nil {
			t.Fatal(err)
		}
	}
	all := must(l.QuizReview("approve", nil))
	if len(all) != 5 {
		t.Fatalf("want all 5 near copies: %+v", all)
	}
	pick := []QuizFace{all[4], all[2], all[1], all[0]}
	pick[1].Name = "stale"
	pick[2].X += .1
	got := must(l.QuizReview("approve", pick))
	if len(got) != 2 || got[0].Item != all[4].Item || got[1].Item != all[0].Item ||
		got[0].Alt == "" || got[0].Alt == got[0].Name || got[0].Match == nil || *got[0].Match < .85 {
		t.Fatalf("filtered order, identity or alternate: %+v", got)
	}
	sample, _, _ := l.quizRankNow(1, "", 1)
	if len(sample) != 1 {
		t.Fatal("foreground ranking did not respect its sample size")
	}
	a, err := l.QuizFaces("approve", 10, "")
	if err != nil || len(a) == 0 {
		t.Fatalf("approve round: %v %v", a, err)
	}
	for _, f := range a {
		want := map[string]string{"Xaver": "Yvonne", "Yvonne": "Xaver"}[f.Name]
		if f.Match == nil || *f.Match < .85 || f.Detection == nil || *f.Detection != .99 {
			t.Errorf("missing quick round scores: %+v", f)
		}
		if f.Alt != want {
			t.Errorf("%s: alt %q, want %q", f.Name, f.Alt, want)
		}
	}
	// one person's round: only that person's faces
	for _, who := range []string{a[0].Name, a[len(a)-1].Name} {
		id := a[0].Person
		for _, g := range a {
			if g.Name == who {
				id = g.Person
			}
		}
		one := must(l.QuizFaces("approve", 10, id))
		if len(one) == 0 {
			t.Errorf("%s: empty round", who)
		}
		for _, g := range one {
			if g.Match == nil || g.Detection == nil {
				t.Errorf("missing person round scores: %+v", g)
			}
			if g.Name != who {
				t.Errorf("%s's round has a face of %s", who, g.Name)
			}
		}
	}
	if _, err := l.QuizFaces("name", 5, a[0].Person); err == nil {
		t.Error("a person's naming round: no error")
	}
	// said not to be the other one: not offered
	f := a[0]
	l.people.mu.Lock()
	l.people.labels[FaceRef{f.Item, f.Idx}.key()] = "!" + f.Alt
	l.people.mu.Unlock()
	for _, g := range must(l.QuizFaces("approve", 10, "")) {
		if g.Item == f.Item && g.Alt != "" {
			t.Errorf("alt %q offered although rejected", g.Alt)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestQuizReviewNoSampling(t *testing.T) {
	l, _ := testLib(t, "many.jpg")
	it := l.items[0]
	p := &Person{ID: "n", Name: "Ben"}
	l.people.byID[p.ID] = p
	for i := range quizSample + 1 {
		it.Faces = append(it.Faces, Face{Emb: []float32{1, 0}})
		l.people.byFace[FaceRef{it.ID, i}.key()] = p.ID
	}
	all := must(l.QuizReview("approve", nil))
	if len(all) != quizSample+1 || all[0].Match != nil {
		t.Fatalf("got %d questions, want all without a similarity", len(all))
	}
	if _, err := l.QuizReview("approve", all); err == nil {
		t.Fatal("oversized round accepted")
	}
}

func TestQuizApplySelection(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg")
	l.faces = &listFaces{}
	for k, it := range l.items {
		emb := []float32{1, 0}
		if k > 2 {
			emb = []float32{0, 1}
		}
		it.Faces = []Face{{Emb: emb, Score: .9, W: .4, H: .4}}
	}
	l.recluster()
	names := must(l.QuizReview("name", nil))
	if len(names) != 2 || names[0].GroupKey == "" {
		t.Fatalf("want two groups: %+v", names)
	}
	for _, n := range []string{"", "-", "~", "!Ben"} {
		if _, err := l.ApplyQuizSelection("name", n, names); err == nil {
			t.Fatalf("accepted reserved name %q", n)
		}
	}
	stale := append([]QuizFace(nil), names...)
	stale[1].GroupKey = "old"
	if _, err := l.ApplyQuizSelection("name", "Ben", stale); err != ErrReviewChanged || len(l.people.labels) != 0 {
		t.Fatal("stale group changed labels")
	}
	before := must(l.ApplyQuizSelection("name", " Ben ", names[:1]))
	if len(before) != 3 || len(l.people.labels) != 1 {
		t.Fatal("want one name and two group hints")
	}
	if n, a := l.QuizCounts(); n != 1 || a != 2 {
		t.Fatalf("after naming: %d / %d", n, a)
	}
	l.Record(Change{By: "admin", Kind: ChFaces, Info: map[string]any{"op": "name"}}, before)
	history, _, _ := l.History("", 1, "", "")
	if _, err := l.UndoChange(history[0].ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if n, a := l.QuizCounts(); n != 2 || a != 0 {
		t.Fatalf("undo did not restore both groups: %d / %d", n, a)
	}

	for i, q := range must(l.QuizReview("name", nil)) {
		must(l.ApplyQuizSelection("name", []string{"Ben", "Anna"}[i], []QuizFace{q}))
	}
	approvals := must(l.QuizReview("approve", nil))
	if len(approvals) != 4 || approvals[0].Name == approvals[3].Name {
		t.Fatalf("expected two distinct suggestions: %+v", approvals)
	}
	stale = append([]QuizFace(nil), approvals...)
	stale[1].Name = "changed"
	if _, err := l.ApplyQuizSelection("approve", "", stale); err != ErrReviewChanged {
		t.Fatalf("stale approval accepted: %v", err)
	}
	old := must(l.ApplyQuizSelection("approve", "", approvals))
	for _, q := range approvals {
		key := FaceRef{q.Item, q.Idx}.key()
		if old[key] != "" || l.people.labels[key] != q.Name {
			t.Fatal("wrong name or overwritten label")
		}
	}
	if _, err := l.ApplyQuizSelection("approve", "", approvals); err != ErrReviewChanged {
		t.Fatal("answered selection accepted twice")
	}
	if err := l.RestoreFaceLabels(old); err != nil {
		t.Fatal(err)
	}
	if _, a := l.QuizCounts(); a != 4 {
		t.Fatalf("approval undo count %d", a)
	}
}
