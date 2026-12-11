package gallery

import (
	"testing"
	"time"
)

// Files become documents in the first documents folder, below their own
// folder; documents already are left out, the rest grouped by folder.
func TestDocTargets(t *testing.T) {
	l, _ := testLib(t, "2020/Mai/a.jpg", "2020/Mai/b.jpg", "c.jpg", "Dokumente/d.jpg")
	id := func(n string) string { return byRel(l, n).ID }
	got := l.DocTargets([]string{id("2020/Mai/a.jpg"), id("c.jpg"), id("2020/Mai/b.jpg"), id("Dokumente/d.jpg"), "nope"})
	if len(got) != 2 {
		t.Fatalf("moves: %+v", got)
	}
	if m := got[0]; m.Root != "B" || m.Dir != "Dokumente/2020/Mai" || len(m.IDs) != 2 || m.IDs[0] != id("2020/Mai/a.jpg") || m.IDs[1] != id("2020/Mai/b.jpg") {
		t.Errorf("first: %+v", m)
	}
	if m := got[1]; m.Dir != "Dokumente" || len(m.IDs) != 1 || m.IDs[0] != id("c.jpg") {
		t.Errorf("second: %+v", m)
	}
	l.opt.DocFolders = []string{} // no documents folders: nothing to do
	if got := l.DocTargets([]string{id("c.jpg")}); got != nil {
		t.Errorf("without documents folders: %+v", got)
	}
}

// Searching for documents anew makes checked photos due again (not those
// failed, documents, or left photos on purpose); the answers so far count
// meanwhile, and the threshold for documents comes from the options.
func TestRecheckDocs(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "Dokumente/e.jpg")
	it := func(n string) *Item { return byRel(l, n) }
	if l.RecheckDocs() != 0 {
		t.Fatal("rechecked without the picture check")
	}
	l.checkJob.client = &aiClient{}
	now := time.Now().Unix()
	l.setCheck(it("a.jpg"), &checkInfo{Doc: true, DocSure: .6, DocAsked: true, Kind: "letter", At: now})
	l.setCheck(it("b.jpg"), &checkInfo{Err: "kaputt", At: now})
	l.setCheck(it("c.jpg"), &checkInfo{At: now})
	l.setCheck(it("Dokumente/e.jpg"), &checkInfo{At: now})
	if _, err := l.CleanupKeep(CleanDocs, []string{it("c.jpg").ID}, false); err != nil {
		t.Fatal(err)
	}
	if n := l.RecheckDocs(); n != 1 {
		t.Fatalf("rechecked %d, want 1 (a.jpg)", n)
	}
	task := l.checkTask()
	for n, due := range map[string]bool{"a.jpg": true, "b.jpg": false, "c.jpg": false, "d.jpg": true} {
		if handled, _ := task.state(it(n), time.Now()); handled == due {
			t.Errorf("%s: due %v, want %v", n, !handled, due)
		}
	}
	if n := l.RecheckDocs(); n != 0 {
		t.Errorf("again: %d", n)
	}
	// the answer so far counts until the new one: 0.6 is below the default
	if why := l.docWhy(it("a.jpg"), l.checkOf(it("a.jpg"))); why != "" {
		t.Errorf("default threshold: %q", why)
	}
	l.opt.Cleanup.DocSure = 0.5
	if why := l.docWhy(it("a.jpg"), l.checkOf(it("a.jpg"))); why != "letter" {
		t.Errorf("threshold 0.5: %q", why)
	}
}
