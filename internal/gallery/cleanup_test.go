package gallery

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestCleanupLists: small photos, photos turned the wrong way and documents
// among the photos are listed until they are left as they are.
func TestCleanupLists(t *testing.T) {
	l, _ := testLib(t, "2020/05 Mai/small.jpg", "2020/05 Mai/big.jpg", "2020/05 Mai/turned.jpg", "2020/05 Mai/receipt.jpg",
		"Dokumente/2020/letter.jpg")
	small, big, turned, receipt, letter := byRel(l, "2020/05 Mai/small.jpg"), byRel(l, "2020/05 Mai/big.jpg"),
		byRel(l, "2020/05 Mai/turned.jpg"), byRel(l, "2020/05 Mai/receipt.jpg"), byRel(l, "Dokumente/2020/letter.jpg")
	l.mu.Lock()
	for _, it := range []*Item{big, turned, receipt, letter} {
		it.W, it.H = 4000, 3000
	}
	small.W, small.H = 160, 120
	l.mu.Unlock()

	ids := func(kind string) []string {
		list, err := l.CleanupList(kind)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range list {
			out = append(out, l.Get(c.ID).Rel)
		}
		return out
	}
	if got := ids(CleanSmall); len(got) != 1 || got[0] != small.Rel {
		t.Errorf("small: %v", got)
	}

	// turned: what the check found, for the rotation it was checked at
	l.setCheck(turned, &checkInfo{Turn: 90, Sure: .9, At: 1, Shown: shownOrient(turned)})
	l.setCheck(big, &checkInfo{Turn: 180, Sure: .2, At: 1, TurnChecked: true, Shown: shownOrient(big)}) // not sure enough
	if got := ids(CleanOrient); len(got) != 0 {
		t.Errorf("orient before the second look: %v", got)
	}
	if !l.checkAgain(turned, l.checkOf(turned)) || l.checkAgain(big, l.checkOf(big)) {
		t.Error("second look: wrong photos")
	}
	l.setCheck(turned, &checkInfo{Turn: 90, Sure: .9, At: 1, TurnChecked: true, Shown: shownOrient(turned)})
	if got := ids(CleanOrient); len(got) != 1 || got[0] != turned.Rel {
		t.Errorf("orient: %v", got)
	}
	// a rotation on its way: not listed meanwhile (the counts drop at once)
	args, _ := json.Marshal(RotateArgs{IDs: []string{turned.ID}, Deg: 90})
	rot := &Op{ID: "r1", Kind: OpRotate, Args: args, State: "queued"}
	l.ops.mu.Lock()
	l.ops.list = append(l.ops.list, rot)
	l.ops.mu.Unlock()
	if got := ids(CleanOrient); len(got) != 0 {
		t.Errorf("orient while a rotation waits: %v", got)
	}
	l.ops.mu.Lock()
	rot.State = "failed" // it failed: listed again
	l.ops.mu.Unlock()
	if got := ids(CleanOrient); len(got) != 1 {
		t.Errorf("orient after a failed rotation: %v", got)
	}
	l.mu.Lock()
	turned.Orient = 6 // turned since, in the file
	l.mu.Unlock()
	if got := ids(CleanOrient); len(got) != 0 {
		t.Errorf("orient after turning the file: %v", got)
	}
	l.mu.Lock()
	turned.Orient, turned.Rot = 1, 90 // turned beside the file
	l.mu.Unlock()
	if got := ids(CleanOrient); len(got) != 0 {
		t.Errorf("orient after turning: %v", got)
	}

	// documents: by the check or by the tags of the description; one in a
	// documents folder is one already
	l.setCheck(letter, &checkInfo{Doc: true, Kind: "letter", At: 1})
	l.setAI(receipt, &AIInfo{En: "A receipt.", TagsEn: []string{"receipt", "paper", "table"}, At: 1})
	l.setAI(big, &AIInfo{En: "A beach.", TagsEn: []string{"beach", "sea"}, At: 1})
	docs, _ := l.CleanupList(CleanDocs)
	if len(docs) != 1 || docs[0].ID != receipt.ID || docs[0].Why != "receipt" || docs[0].Root != "B" || docs[0].Dir != "Dokumente/2020/05 Mai" {
		t.Errorf("docs: %+v", docs)
	}

	// left as it is: not listed again, also after a move; undo lists it again
	if n, err := l.CleanupKeep(CleanSmall, []string{small.ID}, false); n != 1 || err != nil {
		t.Fatalf("keep: %d %v", n, err)
	}
	if got := ids(CleanSmall); len(got) != 0 {
		t.Errorf("small after keep: %v", got)
	}
	l.renameCleanup(map[string]string{l.favKey(small): "B/2020/other.jpg"})
	if !l.kept(CleanSmall, &Item{Root: 0, Rel: "2020/other.jpg"}) {
		t.Error("decision lost by a move")
	}
	l.renameCleanup(map[string]string{"B/2020/other.jpg": l.favKey(small)})
	if n, _ := l.CleanupKeep(CleanSmall, []string{small.ID}, true); n != 1 || len(ids(CleanSmall)) != 1 {
		t.Errorf("undo keep: %d %v", n, ids(CleanSmall))
	}
	if _, err := l.CleanupKeep("nope", []string{small.ID}, false); err == nil {
		t.Error("unknown kind taken")
	}

	// kept on disk
	l.CleanupKeep(CleanDocs, []string{receipt.ID}, false)
	l.clean.check, l.clean.keep = nil, nil
	l.loadCleanup()
	if !l.kept(CleanDocs, receipt) || l.checkOf(turned) == nil {
		t.Error("cleanup.json not loaded back")
	}
	if c := l.CleanupCounts(); c[CleanSmall] != 1 || c[CleanDocs] != 0 {
		t.Errorf("counts: %v", c)
	}
}

// TestCheckEligible: photos with clear faces are upright and no documents.
func TestCheckEligible(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg")
	a, b := byRel(l, "a.jpg"), byRel(l, "b.jpg")
	a.Faces = []Face{{X: .1, Y: .1, W: .2, H: .2, Score: .98}}
	b.Faces = []Face{{X: .1, Y: .1, W: .2, H: .2, Score: .98, Manual: true}}
	if l.checkEligible(a) || !l.checkEligible(b) {
		t.Errorf("eligible: face %v, hand-marked %v", l.checkEligible(a), l.checkEligible(b))
	}
}

// TestCheckPicture: four turned copies go out, the answer comes back as a
// turn and a document.
func TestCheckPicture(t *testing.T) {
	var got map[string]any
	answer := `{"upright": "D", "sure": 0.8, "document": true, "kind": "Receipt"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(answer)+`}}],"usage":{"total_tokens":77}}`)
	}))
	defer srv.Close()
	c := newAIClient(AIOptions{URL: srv.URL, Model: "vision-1"})
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	img.Set(39, 0, color.White)
	ci, tokens, err := c.checkPicture(context.Background(), img)
	if err != nil || ci.Turn != 270 || ci.Sure != .8 || !ci.Doc || ci.Kind != "receipt" || tokens != 77 {
		t.Fatalf("check: %+v %d %v", ci, tokens, err)
	}
	parts := got["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if len(parts) != 9 { // the question, then a label and a picture for each copy
		t.Errorf("%d parts sent", len(parts))
	}
	answer = `{"upright": "A", "sure": 1, "document": false, "kind": "photo"}`
	if ci, _, _ := c.checkPicture(context.Background(), img); ci.Turn != 0 || ci.Doc || ci.Kind != "" {
		t.Errorf("upright: %+v", ci)
	}
	// turned clockwise: the top right pixel goes to the bottom right
	if r := turnCW(img); r.Bounds().Dx() != 20 || r.Bounds().Dy() != 40 || r.RGBAAt(19, 39) != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("turnCW: %v %v", r.Bounds(), r.RGBAAt(19, 39))
	}
}

// TestCheckTurn: the second look at a turn holds up only when the turned
// copy is picked, surely; the copies come in an order by the photo.
func TestCheckTurn(t *testing.T) {
	answer := ""
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		io.WriteString(w, `{"choices":[{"message":{"content":`+jsonString(answer)+`}}],"usage":{"total_tokens":5}}`)
	}))
	defer srv.Close()
	c := newAIClient(AIOptions{URL: srv.URL, Model: "vision-1"})
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for _, tc := range []struct {
		answer string
		first  bool
		ok     bool
	}{
		{`{"upright": "1", "sure": 0.9}`, true, true},
		{`{"upright": "2", "sure": 0.9}`, true, false},
		{`{"upright": "2", "sure": 0.95}`, false, true},
		{`{"upright": "2", "sure": 0.5}`, false, false},
		{`{"upright": "same", "sure": 1}`, false, false},
		{`{"upright": 2, "sure": "0.9"}`, false, true},
	} {
		answer = tc.answer
		ok, tokens, err := c.checkTurn(context.Background(), img, 90, tc.first)
		if err != nil || ok != tc.ok || tokens != 5 {
			t.Errorf("%s first=%v: %v %d %v", tc.answer, tc.first, ok, tokens, err)
		}
	}
	parts := got["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if len(parts) != 5 { // the question, then a label and a picture for each copy
		t.Errorf("%d parts sent", len(parts))
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestPersonInfo: a nickname and a kind per name, moved along when the
// person is renamed, put back by undo.
func TestPersonInfo(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	nick, kind := " Heinzi ", KindMale
	if _, err := l.SetPersonInfo("Heinz Meier", &nick, &kind); err != nil {
		t.Fatal(err)
	}
	if in := l.InfoOf("Heinz Meier"); in.Nick != "Heinzi" || in.Kind != KindMale || in.Auto || !in.Set {
		t.Errorf("info: %+v", in)
	}
	bad := "robot"
	if _, err := l.SetPersonInfo("Heinz Meier", nil, &bad); err == nil {
		t.Error("unknown kind taken")
	}
	if _, err := l.SetPersonInfo("!Heinz", &nick, nil); err == nil {
		t.Error("label taken as a name")
	}
	empty := ""
	was, _ := l.SetPersonInfo("Heinz Meier", &empty, nil)
	if in := l.InfoOf("Heinz Meier"); in.Nick != "" || in.Kind != KindMale || was.Nick != "Heinzi" {
		t.Errorf("nick cleared: %+v was %+v", in, was)
	}
	if err := l.RestorePersonInfo("Heinz Meier", was); err != nil || l.InfoOf("Heinz Meier").Nick != "Heinzi" {
		t.Errorf("undo: %v %+v", err, l.InfoOf("Heinz Meier"))
	}
	s := l.people
	s.mu.Lock()
	s.renameInfo("Heinz Meier", "Heinz M.")
	s.mu.Unlock()
	if l.InfoOf("Heinz M.").Nick != "Heinzi" || l.InfoOf("Heinz Meier").Nick != "Heinzi" {
		t.Error("not taken along by renaming (or lost for an undo)")
	}
	if err := s.writeNow(); err != nil {
		t.Fatal(err)
	}
	s2 := newPeopleStore(s.path, .5, .5, .5)
	if s2.info["Heinz M."] == nil || s2.info["Heinz M."].Kind != KindMale {
		t.Errorf("people.json: %+v", s2.info)
	}
}

// TestAIFacts: named faces with nickname, gender and place, notes and text
// go to the model; the signature changes only with them.
func TestAIFacts(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	it := byRel(l, "a.jpg")
	if f := l.aiFacts(it); !f.empty() || f.sig() != "" {
		t.Fatalf("no facts: %+v", f)
	}
	l.mu.Lock()
	it.Faces = []Face{{X: .05, Y: .05, W: .2, H: .2, Score: .99}, {X: .7, Y: .7, W: .2, H: .2, Score: .99}}
	l.mu.Unlock()
	if _, err := l.LabelFace(it.ID, 1, "Anna Schmidt"); err != nil {
		t.Fatal(err)
	}
	f := l.aiFacts(it)
	if len(f.People) != 1 || f.People[0].Label != "Anna Schmidt" || f.People[0].Region != "bottom right" {
		t.Fatalf("facts: %+v", f)
	}
	sig := f.sig()
	if _, err := l.LabelFace(it.ID, 0, "Heinz Meier"); err != nil {
		t.Fatal(err)
	}
	nick, male, female := "Heinzi", KindMale, KindFemale
	l.SetPersonInfo("Heinz Meier", &nick, &male)
	l.SetPersonInfo("Anna Schmidt", nil, &female)
	f = l.aiFacts(it)
	if f.sig() == sig {
		t.Error("signature not changed by a new name")
	}
	text := f.text("photo", 1000, 800)
	for _, want := range []string{"- Heinzi (männlich): top left, face at x 50–250, y 40–200", "- Anna Schmidt (weiblich): bottom right",
		"Heinzi is the nickname of Heinz Meier.", "1000×800 pixels", "only for articles"} {
		if !strings.Contains(text, want) {
			t.Errorf("text without %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "Heinzi") > strings.Index(text, "Anna") {
		t.Error("people not left to right")
	}
	// approving a face as who it is already changes nothing
	sig = l.aiFacts(it).sig()
	if _, err := l.LabelFace(it.ID, 0, "Heinz Meier"); err != nil {
		t.Fatal(err)
	}
	if l.aiFacts(it).sig() != sig {
		t.Error("signature changed by approving")
	}
	if _, err := l.AddNote("u", it.ID, "Omas 80. Geburtstag"); err != nil {
		t.Fatal(err)
	}
	if f := l.aiFacts(it); len(f.Notes) != 1 || f.sig() == sig {
		t.Errorf("note: %+v", f)
	}

	// a description made without the facts is made again; one that failed
	// to be made again stays and waits
	l.setAI(it, &AIInfo{En: "Two people.", At: 1})
	task := l.aiTask()
	if done, _ := task.state(it, time.Now()); done {
		t.Error("not made again for the facts")
	}
	l.setAI(it, &AIInfo{En: "Two people.", At: 1, CtxTry: time.Now().Unix()})
	if done, _ := task.state(it, time.Now()); !done {
		t.Error("tried again at once")
	}
	l.setAI(it, &AIInfo{En: "Heinzi and Anna.", At: 1, Ctx: l.aiFacts(it).sig()})
	if done, _ := task.state(it, time.Now()); !done {
		t.Error("made again without a change")
	}
}

// TestPromptNamesAndInstructions: with names, the model may use them; the
// admin's instructions come last.
func TestPromptNamesAndInstructions(t *testing.T) {
	c := newAIClient(AIOptions{Model: "m", Languages: []string{"de"}, Instructions: "Tag beach photos with 'urlaub'."})
	p := c.prompt("photo", false)
	if !strings.Contains(p, "Never name or identify people") || !strings.HasSuffix(p, "Tag beach photos with 'urlaub'.") {
		t.Errorf("prompt:\n%s", p)
	}
	if p := c.prompt("photo", true, "People …\n"); strings.Contains(p, "Never name") || !strings.Contains(p, "Name only the people recognized above") {
		t.Errorf("named prompt:\n%s", p)
	}
}

// A photo is suggested as a document only when the signs agree: not for a
// tag given in both languages, not for paper alone, not with faces, not
// when the model said so without being sure.
func TestDocWhy(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg", "f.jpg", "g.jpg", "h.jpg", "i.jpg", "j.jpg", "k.jpg")
	it := func(n string) *Item { return byRel(l, n) }
	c, g, i := it("c.jpg"), it("g.jpg"), it("i.jpg")
	l.mu.Lock()
	c.Faces = []Face{{Score: .7}}
	g.Faces = []Face{{Score: .7, Missing: true}}
	i.Faces = []Face{{Score: .7}}
	l.mu.Unlock()
	l.people.mu.Lock()
	if l.people.labels == nil {
		l.people.labels = map[string]string{}
	}
	l.people.labels[FaceRef{i.ID, 0}.key()] = labelNoFace // somebody said: no face
	l.people.mu.Unlock()
	l.setAI(i, &AIInfo{En: "x", TagsEn: []string{"receipt", "paper"}, At: 1})
	// the same word twice (English and German): one kind, and a weak one
	l.setAI(it("a.jpg"), &AIInfo{En: "x", TagsEn: []string{"child", "paper", "drawing"}, TagsDe: []string{"Kind", "Papier"}, At: 1})
	// a receipt on paper: two kinds, one strong
	l.setAI(it("b.jpg"), &AIInfo{En: "x", TagsEn: []string{"receipt", "paper"}, At: 1})
	// the same with a face: a photo
	l.setAI(it("c.jpg"), &AIInfo{En: "x", TagsEn: []string{"receipt", "paper"}, At: 1})
	// the model: sure, not sure, and an old answer without how sure
	l.setCheck(it("d.jpg"), &checkInfo{Doc: true, DocSure: .95, DocAsked: true, Kind: "letter", At: 1})
	l.setCheck(it("e.jpg"), &checkInfo{Doc: true, DocSure: .5, DocAsked: true, Kind: "letter", At: 1})
	l.setCheck(it("f.jpg"), &checkInfo{Doc: false, DocSure: .9, DocAsked: true, At: 1})
	l.setCheck(it("h.jpg"), &checkInfo{Doc: true, DocAsked: true, Kind: "letter", At: 1}) // asked, sure 0
	l.setAI(it("f.jpg"), &AIInfo{En: "x", TagsEn: []string{"receipt", "paper"}, At: 1})   // the model said no
	l.setCheck(it("g.jpg"), &checkInfo{Doc: true, Kind: "form", At: 1})                   // a missing face is none
	// a clear kind alone: along with some text it counts, alone not
	l.setAI(it("j.jpg"), &AIInfo{En: "x", TagsEn: []string{"invoice", "table"}, At: 1})
	l.setOCR(it("j.jpg"), &OCRInfo{Text: strings.Repeat("Summe 12,50 EUR ", 6), At: 1})
	l.setAI(it("k.jpg"), &AIInfo{En: "x", TagsEn: []string{"invoice", "table"}, At: 1})
	// fairly sure is sure enough
	l.setCheck(it("e.jpg"), &checkInfo{Doc: true, DocSure: .7, DocAsked: true, Kind: "letter", At: 1})
	want := map[string]string{"a.jpg": "", "b.jpg": "receipt", "c.jpg": "", "d.jpg": "letter", "e.jpg": "letter", "f.jpg": "", "g.jpg": "form", "h.jpg": "", "i.jpg": "receipt", "j.jpg": "invoice", "k.jpg": ""}
	for n, w := range want {
		if got := l.docWhy(it(n), l.checkOf(it(n))); got != w {
			t.Errorf("%s: %q, want %q", n, got, w)
		}
	}
}

// The failures of a background job are listed with why, and a retry makes
// them due again.
func TestJobFailures(t *testing.T) {
	l, _ := testLib(t, "a.jpg", "b.jpg")
	a, b := byRel(l, "a.jpg"), byRel(l, "b.jpg")
	l.checkJob.client = &aiClient{}
	now := time.Now().Unix()
	l.setCheck(a, &checkInfo{Err: "Antwort ohne JSON", At: now})
	l.setCheck(b, &checkInfo{Turn: 0, At: now})
	list, err := l.JobFailures("check")
	if err != nil || len(list) != 1 || list[0].ID != a.ID || list[0].Why != "Antwort ohne JSON" || list[0].Next <= now {
		t.Fatalf("failures: %+v %v", list, err)
	}
	if _, err := l.JobFailures("nope"); err == nil {
		t.Error("an unknown job lists")
	}
	if n, err := l.RetryJob("check", []string{b.ID}); n != 0 || err != nil {
		t.Errorf("retry of one that did not fail: %d %v", n, err)
	}
	if n, err := l.RetryJob("check", nil); n != 1 || err != nil {
		t.Errorf("retry: %d %v", n, err)
	}
	if handled, _ := l.checkTask().state(a, time.Now()); handled {
		t.Error("not due after the retry")
	}
	// listed until it is tried, as due now
	if list, _ := l.JobFailures("check"); len(list) != 1 || list[0].At != 0 || list[0].Next != 0 {
		t.Errorf("after the retry: %+v", list)
	}
}

// A failure past its pause is still listed (due on the next pass) and can
// be tried again by hand.
func TestJobFailureDue(t *testing.T) {
	l, _ := testLib(t, "a.jpg")
	a := byRel(l, "a.jpg")
	l.checkJob.client = &aiClient{}
	l.setCheck(a, &checkInfo{Err: "kaputt", At: 1}) // long ago
	list, _ := l.JobFailures("check")
	if len(list) != 1 || list[0].Why != "kaputt" {
		t.Fatalf("due failure not listed: %+v", list)
	}
	if n, _ := l.RetryJob("check", []string{a.ID}); n != 1 {
		t.Errorf("due failure not retried: %d", n)
	}
}
