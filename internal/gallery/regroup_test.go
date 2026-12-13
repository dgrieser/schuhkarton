package gallery

import (
	"testing"
	"time"
)

// with grouping in the background a name shows at once and the groups follow
func TestAsyncRegroup(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	a := byRel(l, "a.jpg")
	l.mu.Lock()
	a.Faces = []Face{{X: .1, Y: .1, W: .2, H: .2, Score: .9, Emb: normalize([]float32{1, 0})}}
	l.mu.Unlock()
	l.opt.AsyncRegroup = true
	defer func(d time.Duration) { regroupSettle = d }(regroupSettle)
	regroupSettle = 10 * time.Millisecond
	if _, err := l.LabelFace(a.ID, 0, "Anna"); err != nil {
		t.Fatal(err)
	}
	if _, name := l.FacePerson(a.ID, 0); name != "Anna" {
		t.Errorf("not at once: %q", name)
	}
	for range 100 {
		if p := l.Person(l.PersonOf(a.ID, 0)); p != nil && p.Name == "Anna" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("groups did not follow")
}

func TestSelectionWhileRegroupPending(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg")
	a, b := byRel(l, "a.jpg"), byRel(l, "b.jpg")
	for _, it := range []*Item{a, b} {
		it.Faces = []Face{{Manual: true, W: .2, H: .2, Score: .9}}
		l.people.labels[FaceRef{it.ID, 0}.key()] = "Anna"
	}
	l.recluster()
	l.opt.AsyncRegroup = true
	// Hold the clusterer busy. Saving and reading the selection must not
	// depend on the result of a new similarity search.
	l.people.clusterMu.Lock()
	defer l.people.clusterMu.Unlock()
	ids := []string{a.ID}
	check := func(want string) {
		t.Helper()
		got := l.PeopleIn(ids)
		if len(got) != 1 || got[0].Name != want || got[0].Faces != 1 || got[0].Items != 1 {
			t.Fatalf("want %s, got %+v", want, got)
		}
		if _, name := l.FacePerson(a.ID, 0); name != want {
			t.Fatalf("viewer shows %s, want %s", name, want)
		}
	}
	check("Anna")
	type result struct {
		undo map[string]string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		prev, err := l.LabelPersonIn(ids, "n-anna", "Ben")
		done <- result{prev, err}
	}()
	var undo map[string]string
	select {
	case r := <-done:
		if r.err != nil || len(r.undo) != 1 {
			t.Fatalf("save: %+v", r)
		}
		undo = r.undo
	case <-time.After(2 * time.Second):
		t.Fatal("selection waited for clustering")
	}
	check("Ben")
	if prev, err := l.LabelPersonIn(ids, "n-anna", "Someone"); err != nil || len(prev) != 0 {
		t.Fatalf("stale selection changed another person: %v %v", prev, err)
	}
	if _, err := l.LabelPersonIn(ids, "n-ben", "-"); err != nil || len(l.PeopleIn(ids)) != 0 {
		t.Fatalf("remove before clustering: %v", err)
	}
	if err := l.RestoreFaceLabels(undo); err != nil {
		t.Fatal(err)
	}
	check("Anna")
}
