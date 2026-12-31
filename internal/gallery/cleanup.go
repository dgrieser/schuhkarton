package gallery

// Cleanup: photos that are likely turned the wrong way, photos too small to
// be more than thumbnails, and documents among the photos. A background job
// (the picture check) shows each photo without faces to the description
// model: four copies of it, turned, and the question which one is upright
// and whether it is a document. Small photos need no job: their size is in
// the index. What an admin left as it is ("keep") is remembered per file.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/jpeg"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mittwald/cli-kit/ai"

	"github.com/dgrieser/schuhkarton/internal/background"
)

// The kinds of cleanup.
const (
	CleanOrient = "orient" // turned the wrong way
	CleanSmall  = "small"  // too small: likely a thumbnail
	CleanDocs   = "docs"   // a document among the photos
	// CleanPlace: approximate places: no place and no position, the place of
	// the photos of the same time (near.go); imported files whose place is
	// only their folder's name. Kept: left without a place, or the folder's
	// place confirmed.
	CleanPlace = "place"
	// CleanDates: camera stamps or dates from numbered neighbors. Kept:
	// that date is wrong, the folder or file date stays.
	CleanDates = "dates"
)

// CleanupKinds lists the kinds of cleanup a candidate list exists for.
var CleanupKinds = []string{CleanOrient, CleanSmall, CleanDocs, CleanPlace, CleanDates}

// Default size below which a photo counts as small (both edges below).
const (
	DefaultSmallWidth  = 500
	DefaultSmallHeight = 500
)

// CleanupOptions configure what counts as small.
type CleanupOptions struct {
	SmallWidth, SmallHeight int // a photo narrower and lower than this is small (0: the defaults)
	// DocSure: a document the picture check is less sure of is not
	// suggested (0..1; 0: DefaultDocSure)
	DocSure float64
}

// DefaultDocSure is how sure the picture check must be of a document.
const DefaultDocSure = 0.7

func (o CleanupOptions) docSure() float64 {
	if o.DocSure <= 0 || o.DocSure > 1 {
		return DefaultDocSure
	}
	return o.DocSure
}

func (o CleanupOptions) small() (w, h int) {
	return cmpInt(o.SmallWidth, DefaultSmallWidth), cmpInt(o.SmallHeight, DefaultSmallHeight)
}

// checkInfo is what the picture check found out about one photo.
type checkInfo struct {
	Turn int     `json:"turn,omitempty"` // clockwise degrees that make it upright: 0, 90, 180, 270
	Sure float64 `json:"sure,omitempty"` // how sure the model was of Turn (0..1)
	// Shown: how the photo was shown when it was checked (its orientation
	// and an admin rotation, composeOrient); turned since, it is not listed
	Shown int    `json:"shown,omitempty"`
	Doc   bool   `json:"doc,omitempty"`  // a document, not a photo
	Kind  string `json:"kind,omitempty"` // what kind of document (receipt, letter …)
	// DocSure: how sure the model was of Doc (0..1). DocAsked: it was
	// asked; checks made before count when the photo has no faces.
	DocSure  float64 `json:"docSure,omitempty"`
	DocAsked bool    `json:"docAsked,omitempty"`
	// Again: asked to look again (search for documents anew); the answer
	// stays until the new one replaces it
	Again bool `json:"again,omitempty"`
	// TurnChecked: a turn suggested was looked at a second time, the photo
	// as it is beside it turned; Turn is what holds up (0 when it did not,
	// First then the turn first suggested). Only turns looked at twice are
	// listed: the four copies alone suggest too many.
	TurnChecked bool `json:"turnChecked,omitempty"`
	First       int  `json:"first,omitempty"`
	// Model, At: who checked and when; Err: why it failed (tried again after ai.retry_failed)
	Model string `json:"model,omitempty"`
	At    int64  `json:"at"`
	Err   string `json:"err,omitempty"`
}

// cleanupStore keeps the checks and the decisions in cleanup.json, keyed
// like favorites (root name + "/" + rel).
type cleanupStore struct {
	countMu  sync.Mutex
	countKey cleanupKey
	counts   map[string]int
	mu       sync.Mutex
	stamps   map[string]stampResult
	check    map[string]*checkInfo
	keep     map[string]map[string]int64 // kind -> file -> when it was left as it is
	dirty    atomic.Bool
	saveMu   sync.Mutex
	ver      atomic.Int64 // changes with every check and decision
}

type cleanupFile struct {
	Stamps  map[string]stampResult      `json:"stamps,omitempty"`
	Version int                         `json:"version"`
	Check   map[string]*checkInfo       `json:"check"`
	Keep    map[string]map[string]int64 `json:"keep"`
}

func (l *Library) loadCleanup() {
	c := &l.clean
	c.stamps = map[string]stampResult{}
	c.check, c.keep = map[string]*checkInfo{}, map[string]map[string]int64{}
	b, err := os.ReadFile(filepath.Join(l.opt.CacheDir, "cleanup.json"))
	if err != nil {
		return
	}
	var f cleanupFile
	if json.Unmarshal(b, &f) != nil {
		return
	}
	if f.Stamps != nil {
		c.stamps = f.Stamps
	}
	if f.Check != nil {
		c.check = f.Check
	}
	if f.Keep != nil {
		c.keep = f.Keep
	}
}

func (l *Library) saveCleanup() error {
	c := &l.clean
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if !c.dirty.Swap(false) {
		return nil
	}
	c.mu.Lock()
	b, err := json.Marshal(cleanupFile{Version: 1, Stamps: c.stamps, Check: c.check, Keep: c.keep})
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(l.opt.CacheDir, "cleanup.json"), b); err != nil {
		c.dirty.Store(true)
		return fmt.Errorf("cleanup.json: %w", err)
	}
	return nil
}

// markCleanDirty saves a while later (checks); now: decisions by hand go
// to disk at once.
func (l *Library) markCleanDirty(now bool) {
	l.clean.ver.Add(1)
	if now {
		l.clean.dirty.Store(true)
		if err := l.saveCleanup(); err != nil {
			l.logf("%v", err)
		}
		return
	}
	if l.clean.dirty.Swap(true) {
		return
	}
	background.AfterFunc(resultsEvery, func() {
		if err := l.saveCleanup(); err != nil {
			l.logf("%v", err)
		}
	})
}

// renameCleanup moves checks and decisions to new keys ("" drops them).
func (l *Library) renameCleanup(pairs map[string]string) {
	c := &l.clean
	c.mu.Lock()
	changed := false
	for from, to := range pairs {
		if s, ok := c.stamps[from]; ok {
			delete(c.stamps, from)
			if to != "" {
				c.stamps[to] = s
			}
			changed = true
		}
		if ci, ok := c.check[from]; ok {
			delete(c.check, from)
			if to != "" {
				c.check[to] = ci
			}
			changed = true
		}
		for _, m := range c.keep {
			if at, ok := m[from]; ok {
				delete(m, from)
				if to != "" {
					m[to] = at
				}
				changed = true
			}
		}
	}
	c.mu.Unlock()
	if changed {
		l.markCleanDirty(false)
	}
}

func (l *Library) checkOf(it *Item) *checkInfo {
	l.clean.mu.Lock()
	defer l.clean.mu.Unlock()
	if ci := l.clean.check[l.favKey(it)]; ci != nil {
		cp := *ci
		return &cp
	}
	return nil
}

func (l *Library) setCheck(it *Item, ci *checkInfo) {
	l.clean.mu.Lock()
	l.clean.check[l.favKey(it)] = ci
	l.clean.mu.Unlock()
	l.markCleanDirty(false)
}

func (l *Library) kept(kind string, it *Item) bool {
	l.clean.mu.Lock()
	defer l.clean.mu.Unlock()
	_, ok := l.clean.keep[kind][l.favKey(it)]
	return ok
}

// CleanupKeep remembers that files stay as they are (undo: forgets it, so
// they are candidates again).
func (l *Library) CleanupKeep(kind string, ids []string, undo bool) (int, error) {
	if !slices.Contains(CleanupKinds, kind) {
		return 0, fmt.Errorf("unknown kind %q", kind)
	}
	n := 0
	now := time.Now().Unix()
	var keys []string // first: l.mu is not taken while holding clean.mu
	for _, id := range ids {
		if it := l.Get(id); it != nil {
			keys = append(keys, l.favKey(it))
		}
	}
	l.clean.mu.Lock()
	m := l.clean.keep[kind]
	if m == nil {
		m = map[string]int64{}
		l.clean.keep[kind] = m
	}
	for _, k := range keys {
		if undo {
			if _, ok := m[k]; ok {
				delete(m, k)
				n++
			}
		} else if _, ok := m[k]; !ok {
			m[k] = now
			n++
		}
	}
	l.clean.mu.Unlock()
	if n > 0 {
		l.markCleanDirty(true)
		if kind == CleanDates {
			l.redateNumbers() // the folder or file date back (undo: the number's again)
		}
	}
	return n, nil
}

// --- candidates -----------------------------------------------------------------

// CleanupItem is one file that is likely worth a look.
type CleanupItem struct {
	ID   string  `json:"id"`
	Turn int     `json:"turn,omitempty"` // orient: clockwise degrees suggested
	Sure float64 `json:"sure,omitempty"` // orient: how sure the check was
	W    int     `json:"w,omitempty"`
	H    int     `json:"h,omitempty"`
	Size int64   `json:"size,omitempty"`
	Why  string  `json:"why,omitempty"` // docs: what makes it look like one (a kind, words)
	// Name, Album, Taken: the file name, its folder (in Root) and when it was taken
	Name  string `json:"name"`
	Album string `json:"album"`
	Taken int64  `json:"taken,omitempty"`
	// Root, Dir: the library folder; docs: the folder it moves to as a document
	Root string `json:"root"`
	Dir  string `json:"dir,omitempty"`
	// place: From "near" (no place: Place is the one of the photos of the
	// same time) or "folder" (imported: Place is the folder's; Alt, AltFrom:
	// another one, by "gps" or "near": by the positions of the photos of
	// the same time); NearID, NearDiff, NearSame: the
	// photo of the same time, how much later it was taken (seconds,
	// negative: before), and whether by the same camera
	From     string `json:"from,omitempty"`
	Place    string `json:"place,omitempty"`
	Alt      string `json:"alt,omitempty"`
	AltFrom  string `json:"altFrom,omitempty"`
	NearID   string `json:"nearId,omitempty"`
	NearDiff int64  `json:"nearDiff,omitempty"`
	NearSame bool   `json:"nearSame,omitempty"`
	// dates: the date and source left after rejecting the suggestion.
	// ModTime is the file's local clock, never a change to the suggested day.
	Base        int64      `json:"base,omitempty"`
	BaseSrc     string     `json:"baseSrc,omitempty"`
	ModTime     string     `json:"modTime,omitempty"`
	Stamp       int64      `json:"stamp,omitempty"`
	Clock       bool       `json:"clock,omitempty"`
	Alternative int64      `json:"alternative,omitempty"`
	AltClock    bool       `json:"altClock,omitempty"`
	Agreed      bool       `json:"agreed,omitempty"`
	Hints       []DateHint `json:"hints,omitempty"`
}

// orientSure: a turn the model is less sure of is not suggested.
const orientSure = 0.5

// docWords are tags of descriptions that make a photo look like a document.
var docWords = map[string]string{
	"document": "document", "dokument": "document", "receipt": "receipt", "kassenbon": "receipt", "quittung": "receipt",
	"beleg": "receipt", "invoice": "invoice", "rechnung": "invoice", "letter": "letter", "brief": "letter",
	"form": "form", "formular": "form", "certificate": "certificate", "urkunde": "certificate", "zeugnis": "certificate",
	"contract": "contract", "vertrag": "contract", "bill": "invoice", "ticket": "ticket", "fahrkarte": "ticket",
	"scan": "scan", "paper": "paper", "papier": "paper", "page": "page", "seite": "page", "id card": "id card",
	"ausweis": "id card", "passport": "passport", "reisepass": "passport", "manual": "manual", "anleitung": "manual",
	"bescheinigung": "certificate", "bescheid": "letter", "statement": "statement", "kontoauszug": "statement",
}

// docOCRChars: this much recognized text makes a photo look like a document;
// docOCRSome along with a tag of a clear kind (a receipt, a letter …).
const (
	docOCRChars = 300
	docOCRSome  = 80
)

// weakDocWords are tags that alone say little (a drawing on paper, a page
// of a picture book); they count only along with another kind.
var weakDocWords = map[string]bool{"paper": true, "page": true, "scan": true, "form": true}

// docWhy tells why a photo looks like a document ("" when it does not).
// Photos with faces (people, not a passport photo on a card the model
// called a document) are photos.
func (l *Library) docWhy(it *Item, ci *checkInfo) string {
	if l.faces != nil && !it.FacesDone {
		return "" // its faces are not known yet
	}
	faces := l.realFaces(it)
	if ci != nil && ci.Err == "" { // the model looked at it: its answer counts, besides much text
		if ci.Doc && (ci.DocAsked && ci.DocSure >= l.opt.Cleanup.docSure() || !ci.DocAsked && faces == 0) {
			return cmpStr(ci.Kind, "document")
		}
		return l.docText(it, faces)
	}
	if faces > 0 {
		return ""
	}
	if a := l.AIOf(it); a != nil {
		// one language (the same tag in both would count twice), each kind once
		tags := a.TagsEn
		if len(tags) == 0 {
			tags = a.TagsDe
		}
		kinds := map[string]bool{}
		var strong string
		for _, t := range tags {
			w, ok := docWords[strings.ToLower(strings.TrimSpace(t))]
			if !ok || kinds[w] {
				continue
			}
			kinds[w] = true
			if strong == "" && !weakDocWords[w] {
				strong = w
			}
		}
		if strong != "" && (len(kinds) >= 2 || l.ocrChars(it) >= docOCRSome) {
			return strong
		}
	}
	return l.docText(it, faces)
}

// ocrChars counts the text recognized in a photo.
func (l *Library) ocrChars(it *Item) int {
	if o := l.ocrOf(it); o != nil && o.Err == "" {
		return len([]rune(o.Text))
	}
	return 0
}

// docText: much recognized text and no faces make a photo look like a document.
func (l *Library) docText(it *Item, faces int) string {
	if o := l.ocrOf(it); faces == 0 && o != nil && o.Err == "" && len([]rune(o.Text)) >= docOCRChars {
		return "text"
	}
	return ""
}

// realFaces counts the faces found in a photo (not those marked missing,
// twins of others, or marked as no face by somebody).
func (l *Library) realFaces(it *Item) int {
	n := 0
	for i, f := range it.Faces {
		if !f.Missing && !f.Twin && !f.Cut() && !l.IsNoFace(it.ID, i) {
			n++
		}
	}
	return n
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// docTarget is the folder a photo moves to as a document: the first
// documents folder with the photo's folder below it.
func (l *Library) docTarget(it *Item) (root, dir string) {
	names := l.opt.DocFolders
	if names == nil {
		names = DefaultDocFolders
	}
	top := "Dokumente"
	if len(names) > 0 {
		top = names[0]
	}
	dir = top
	if it.Album != "" && it.Album != "." {
		dir = path.Join(top, it.Album)
	}
	return l.opt.Roots[it.Root].Name, dir
}

// FileDocuments hands files just moved to the documents to the filing
// rules (when they file after edits): the rules for documents take them on.
// It returns how many went to the rules.
func (l *Library) FileDocuments(ids []string, by string) int {
	c := l.rules.Load()
	if c == nil || !c.Auto || len(c.List) == 0 {
		return 0
	}
	var in []string
	for _, id := range ids {
		if it := l.Get(id); it != nil && l.IsDocument(it) {
			in = append(in, id)
		}
	}
	if len(in) > 0 {
		l.queueRules(in, by)
	}
	return len(in)
}

// docsOn tells whether documents can be told apart at all (documents
// folders exist).
func (l *Library) docsOn() bool { return l.opt.DocFolders == nil || len(l.opt.DocFolders) > 0 }

// DocsOn tells whether documents folders exist.
func (l *Library) DocsOn() bool { return l.docsOn() }

// CheckOn tells whether the picture check runs (it finds documents).
func (l *Library) CheckOn() bool { return l.checkJob.client != nil }

// CleanupList returns the files of one kind of cleanup, newest first.
func (l *Library) CleanupList(kind string) ([]CleanupItem, error) {
	return l.cleanupList(kind, true)
}

// Counts only need to know whether a prompt exists. Skip the optional
// alternatives, especially cross-folder face comparisons, for those calls.
func (l *Library) cleanupList(kind string, alternatives bool) ([]CleanupItem, error) {
	if !slices.Contains(CleanupKinds, kind) {
		return nil, fmt.Errorf("unknown kind %q", kind)
	}
	sw, sh := l.opt.Cleanup.small()
	out := []CleanupItem{}
	add := func(it *Item, c CleanupItem) {
		c.ID, c.W, c.H, c.Size = it.ID, it.W, it.H, it.Size
		c.Name, c.Album, c.Taken, c.Root = path.Base(it.Rel), it.Album, it.Taken, l.opt.Roots[it.Root].Name
		if len(c.Hints) > 0 {
			c.Taken = c.Hints[0].Taken
		}
		if kind == CleanDates {
			c.Base, c.BaseSrc = it.Taken, it.TakenSrc
			if it.TakenSrc == SrcNumber {
				// Rejecting a stamp also rejects interpolation for this file.
				c.Base, c.BaseSrc = it.dateBase, it.dateBaseSrc
			}
			if it.MTime > 0 {
				c.ModTime = time.Unix(it.MTime, 0).Format("15:04")
			}
		}
		out = append(out, c)
	}
	items := l.reviewItems()
	// Avoid building absolute NAS paths for every item on a healthy share.
	haveBad := unreadableSig() != ""
	switch kind {
	case CleanPlace:
		l.placeList(items, add, haveBad)
		return out, nil
	case CleanDates:
		var idx *dateIndex
		var numbers numberIndex
		for _, it := range items {
			if it.LivePhoto != "" || it.TakenSrc != SrcNumber && !stampEligible(it) || l.kept(kind, it) {
				continue
			}
			var c CleanupItem
			if stampEligible(it) && !l.IsDocument(it) {
				st := l.currentStamp(it)
				if st.Time != 0 && (!sameDay(st.Time, it.Taken) || st.Clock && st.Time/60 != it.Taken/60 || ApproxDate(it.TakenSrc)) {
					c.Stamp, c.Clock, c.Alternative, c.AltClock, c.Agreed = st.Time, st.Clock, st.Alternative, st.AltClock, st.Agreed
					c.Hints = stampHints(st)
				}
				if ApproxDate(it.TakenSrc) {
					if idx == nil {
						idx = l.dateIndex(items)
					}
					c.Hints = append(c.Hints, l.sceneHints(idx, idx.photo(l, it), false)...)
				}
			}
			if it.TakenSrc == SrcNumber {
				h := DateHint{Source: "near", Taken: it.Taken, Clock: true}
				if alternatives {
					if numbers == nil {
						numbers = indexNumbers(items)
					}
					// Never illustrate an old estimate with a different result.
					if d, ok := numbers.estimate(it); ok && d.taken == h.Taken {
						h.Photos = d.photos()
					}
				}
				if c.Stamp == 0 {
					c.Hints = append([]DateHint{h}, c.Hints...)
				} else {
					c.Hints = append(c.Hints, h)
				}
			}
			if len(c.Hints) > 0 {
				if alternatives && l.pendingPhoto(it) {
					if idx == nil {
						idx = l.dateIndex(items)
					}
					if h := idx.faceYear(idx.photo(l, it)); h.Year != 0 {
						c.Hints = append(c.Hints, h)
					}
					c.Hints = l.withDateReading(it, c.Hints)
				}
				add(it, c)
			}
		}
		return out, nil
	}
	var rotating map[string]bool
	if kind == CleanOrient {
		rotating = l.pendingIDs(OpRotate)
	}
	for _, it := range items {
		if it.Kind != Photo || haveBad && l.unreadable(it) != nil {
			continue
		}
		switch kind {
		case CleanOrient:
			ci := l.checkOf(it)
			if ci == nil || ci.Err != "" || ci.Turn == 0 || !ci.TurnChecked || ci.Sure < orientSure || ci.Shown != shownOrient(it) || l.kept(kind, it) || rotating[it.ID] {
				continue
			}
			add(it, CleanupItem{Turn: ci.Turn, Sure: ci.Sure})
		case CleanSmall:
			if it.W <= 0 || it.H <= 0 || it.W >= sw || it.H >= sh || l.kept(kind, it) {
				continue
			}
			add(it, CleanupItem{})
		case CleanDocs:
			if !l.docsOn() || l.IsDocument(it) || l.kept(kind, it) {
				continue
			}
			why := l.docWhy(it, l.checkOf(it))
			if why == "" {
				continue
			}
			_, dir := l.docTarget(it)
			add(it, CleanupItem{Why: why, Dir: dir})
		}
	}
	return out, nil
}

// placeList: the files without a place and a position that the photos of
// the same time give a place (as GeoGroups offers them), and the imported
// files whose place is only their folder's name (the position does not say
// the same), not decided yet.
func (l *Library) placeList(items []*Item, add func(*Item, CleanupItem), haveBad bool) {
	var nx, gx *nearIndex // made when needed
	near := func(it *Item) (string, *Item) {
		if nx == nil {
			nx = l.nearIndex(items)
		}
		return nx.near(it)
	}
	// for a folder's place: the photos of the same time by their position
	// only (the others in the folder say the same as the folder)
	byPosition := func(it *Item) (string, *Item) {
		if gx == nil {
			gx = l.nearIndexBy(items, l.GeoPlace)
		}
		return gx.near(it)
	}
	for _, it := range items {
		if it.LivePhoto != "" || l.IsDocument(it) || l.kept(CleanPlace, it) || haveBad && l.unreadable(it) != nil {
			continue
		}
		switch {
		case l.nearCandidate(it):
			p, n := near(it)
			if p == "" || fold(p) == fold(it.Place) {
				continue
			}
			add(it, CleanupItem{From: "near", Place: p, NearID: n.ID, NearDiff: n.Taken - it.Taken, NearSame: sameCamera(n, it)})
		case it.placeFolder:
			if !it.Imported {
				continue
			}
			c := CleanupItem{From: "folder", Place: it.Place}
			if g := l.GeoPlace(it); g != "" {
				if fold(g) == fold(it.Place) {
					continue // the position says the same
				}
				c.Alt, c.AltFrom = g, "gps"
			} else if !it.GPS {
				if p, n := byPosition(it); p != "" && fold(p) != fold(it.Place) {
					c.Alt, c.AltFrom = p, "near"
					c.NearID, c.NearDiff, c.NearSame = n.ID, n.Taken-it.Taken, sameCamera(n, it)
				}
			}
			add(it, c)
		}
	}
}

type cleanupKey struct {
	items, decisions, ai, ocr, geo int64
	unreadable                     string
}

// CleanupCounts shares one pass across concurrent sidebar, quick menu and
// dashboard requests. Take generations first so a racing edit invalidates it.
func (l *Library) CleanupCounts() map[string]int {
	c := &l.clean
	c.countMu.Lock()
	defer c.countMu.Unlock()
	key := cleanupKey{l.Version(), c.ver.Load(), l.ai.ver.Load(), l.ocr.ver.Load(), l.geo.ver.Load(), unreadableSig()}
	if c.counts != nil && c.countKey == key {
		return maps.Clone(c.counts)
	}
	out := map[string]int{}
	for _, k := range CleanupKinds {
		list, _ := l.cleanupList(k, false)
		out[k] = len(list)
	}
	c.counts, c.countKey = maps.Clone(out), key
	return out
}

// reviewItems leaves the shared library slice intact. The original files
// stay available to the worker until it actually moves them to the trash.
func (l *Library) reviewItems() []*Item {
	gone := l.pendingIDs(OpDelete)
	items := l.Items()
	if len(gone) == 0 {
		return items
	}
	out := make([]*Item, 0, len(items))
	for _, it := range items {
		if !gone[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// --- the picture check ------------------------------------------------------------

// checkEligible: photos without faces found (with faces the photo is
// upright and no document), once their faces were looked for.
func (l *Library) checkEligible(it *Item) bool {
	if it.Kind != Photo {
		return false
	}
	if l.faces != nil && !it.FacesDone {
		return false
	}
	for _, f := range it.Faces {
		if !f.Manual && !f.Missing && !f.Twin && !f.Cut() && f.Score >= 0.9 {
			return false
		}
	}
	return true
}

func (l *Library) checkTask() jobTask {
	return jobTask{
		workers:  max(1, l.opt.AI.Workers/2),
		eligible: l.checkEligible,
		state: func(it *Item, now time.Time) (handled, failed bool) {
			ci := l.checkOf(it)
			switch {
			case ci == nil:
				return false, false
			case ci.Err != "" && now.Sub(time.Unix(ci.At, 0)) >= l.retryFailed():
				return false, false
			case ci.Err == "" && l.checkAgain(it, ci):
				return false, false
			}
			return true, ci.Err != ""
		},
		one:   l.checkOne,
		save:  l.saveCleanup,
		first: l.haveThumb,
	}
}

// haveThumb returns a test for photos whose thumbnail exists (read in a moment).
func (l *Library) haveThumb(ctx context.Context) func(*Item) bool {
	has := l.haveCached(ctx)
	return func(it *Item) bool { return has(it, VarSmall) }
}

func (l *Library) checkLoop(ctx context.Context) { l.jobLoop(ctx, &l.checkJob, l.checkTask()) }

func (l *Library) kickCheck() { l.checkJob.kick() }

// checkAgain tells whether a check needs another look: a turn suggested
// not looked at twice yet (unless turned or decided meanwhile), or a
// document found before the model was asked how sure it is.
func (l *Library) checkAgain(it *Item, ci *checkInfo) bool {
	if ci.Again {
		return true
	}
	if ci.Turn != 0 && !ci.TurnChecked && ci.Shown == shownOrient(it) && !l.kept(CleanOrient, it) {
		return true
	}
	return ci.Doc && !ci.DocAsked && !l.kept(CleanDocs, it) && !l.IsDocument(it)
}

// checkOne checks one photo; an error only when the whole pass has to stop.
// A photo checked before gets only what is missing: the second look at a
// turn, or the whole check again for a document asked about before.
func (l *Library) checkOne(ctx context.Context, it *Item) error {
	j := &l.checkJob
	shown := shownOrient(it) // what the model sees; turned meanwhile, the answer is dropped
	crop := l.cropNow(it)    // cropped meanwhile: dropped too
	var ci *checkInfo
	if old := l.checkOf(it); old != nil && old.Err == "" && !(old.Doc && !old.DocAsked) && !old.Again && old.Shown == shown {
		cp := *old // replaced, not changed: readers keep the copy they took
		ci = &cp
	}
	img, err := l.checkImage(ctx, it)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isUnreadable(err) {
			j.handled(true, 0)
			return nil
		}
		l.setCheck(it, &checkInfo{Err: err.Error(), At: time.Now().Unix(), Shown: shownOrient(it)})
		j.handled(true, 0)
		return nil
	}
	fail := func(err error) error {
		if stop := jobStop(ctx, err); stop != nil {
			return stop
		}
		l.logf("check %s: %v", it.Rel, err)
		l.setCheck(it, &checkInfo{Err: err.Error(), At: time.Now().Unix(), Model: j.client.opt.Model, Shown: shownOrient(it)})
		j.handled(true, 0)
		return nil
	}
	tokens := 0
	if ci == nil {
		var n int
		if ci, n, err = j.client.checkPicture(ctx, img); err != nil {
			return fail(err)
		}
		tokens += n
	}
	if ci.Turn != 0 && !ci.TurnChecked {
		ok, n, err := j.client.checkTurn(ctx, img, ci.Turn, turnFirst(it.ID))
		tokens += n
		if err != nil {
			return fail(err)
		}
		ci.TurnChecked = true
		if !ok {
			ci.First, ci.Turn = ci.Turn, 0
		}
	}
	if shownOrient(it) != shown || l.cropNow(it) != crop {
		j.handled(false, tokens) // checked again in the next pass
		return nil
	}
	ci.Shown = shown
	l.setCheck(it, ci)
	j.handled(false, tokens)
	return nil
}

// shownOrient tells how a photo is turned: its orientation (written into
// the file by a rotation) with an admin rotation (kept beside it).
func shownOrient(it *Item) int { return composeOrient(it.Orient, it.Rot) }

// checkSide is the long edge of the copies the model gets.
const checkSide = 320

// checkImage is the photo as shown, small (its thumbnail when there is one).
func (l *Library) checkImage(ctx context.Context, it *Item) (image.Image, error) {
	var b []byte
	if p, _ := l.cached(it, VarSmall, true); p != "" {
		b, _ = os.ReadFile(p)
	}
	if b == nil {
		var err error
		if b, err = l.jobImage(ctx, it, 640, false); err != nil {
			return nil, err
		}
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return resizeFit(img, checkSide, checkSide), nil
}

// turnCW turns an image clockwise by 90 degrees.
func turnCW(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dy(), b.Dx()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(b.Max.Y-1-y, x-b.Min.X, img.At(x, y))
		}
	}
	return out
}

func jpegBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const checkPrompt = `These are four copies of one picture from a family photo library, each turned differently: A is the picture as it is now, B is A turned 90° clockwise, C is A turned 180°, D is A turned 90° counter-clockwise.
1. Which copy is upright, the way the scene was seen or the page is read? Judge by people, faces, animals, the sky, the horizon, buildings, trees, furniture and text. Answer A when A is upright or when nobody could tell: an abstract pattern, or a picture taken from above (food or things on a table, toys or a mat on the floor, people lying on a sofa or a bed, an open book lying flat).
2. Is the picture a document rather than a photo: a scan or close-up photo of a flat paper or card that fills most of the picture and is its only subject (a letter, form, receipt, invoice, ticket, certificate, contract, ID card, manual, a page of a book, a handwritten note)? Not a document: any picture with people, children or animals in it (also a child drawing or writing on paper), food, products and packaging, objects, rooms, maps, signs, screenshots, drawings, paintings, puzzles, crafts. When in doubt it is no document.
Return JSON: {"upright": "A", "sure": 0.9, "document": false, "document_sure": 0.9, "kind": ""}
- upright: A, B, C or D.
- sure: how sure you are of upright, 0 to 1.
- document_sure: how sure you are of document, 0 to 1.
- kind: for a document, what kind it is in one or two lowercase English words (receipt, letter, invoice …); else "".`

// checkPicture asks which way a picture is upright and whether it is a
// document.
func (c *aiClient) checkPicture(ctx context.Context, img image.Image) (*checkInfo, int, error) {
	parts := []ai.Part{ai.TextPart(checkPrompt)}
	cur := img
	for i, label := range []string{"A", "B", "C", "D"} {
		if i > 0 {
			cur = turnCW(cur)
		}
		b, err := jpegBytes(cur)
		if err != nil {
			return nil, 0, err
		}
		parts = append(parts, ai.TextPart(label+":"), imagePart(b))
	}
	var m map[string]any
	tokens, err := c.askJSON(ctx, "You check pictures of a private family photo library. Reply with one JSON object only, without markdown.", parts, 300, &m)
	if err != nil {
		return nil, tokens, err
	}
	ci := &checkInfo{Model: c.opt.Model, At: time.Now().Unix(), DocAsked: true}
	up, _ := m["upright"].(string)
	switch strings.ToUpper(strings.TrimSpace(up)) {
	case "B":
		ci.Turn = 90
	case "C":
		ci.Turn = 180
	case "D":
		ci.Turn = 270
	}
	switch v := m["sure"].(type) {
	case float64:
		ci.Sure = min(1, max(0, v))
	case string:
		fmt.Sscanf(v, "%g", &ci.Sure)
	}
	switch v := m["document_sure"].(type) {
	case float64:
		ci.DocSure = min(1, max(0, v))
	case string:
		fmt.Sscanf(v, "%g", &ci.DocSure)
	}
	switch v := m["document"].(type) {
	case bool:
		ci.Doc = v
	case string:
		ci.Doc = strings.EqualFold(strings.TrimSpace(v), "true") || strings.EqualFold(strings.TrimSpace(v), "yes")
	}
	if k, ok := m["kind"].(string); ok && ci.Doc {
		ci.Kind = strings.ToLower(strings.TrimSpace(k))
		if len([]rune(ci.Kind)) > 40 {
			ci.Kind = string([]rune(ci.Kind)[:40])
		}
	}
	return ci, tokens, nil
}

const turnPrompt = `These are two copies of one picture from a family photo library, turned differently. Is one of them clearly upright, the way the scene was seen, and the other one clearly not?
Judge only by clear signs: standing people and their faces, animals, the sky, the horizon, buildings, trees, furniture standing on the floor, lamps hanging down, text to read.
A picture taken from above has no up: food or things on a table, toys or a mat on the floor, people lying on a sofa or a bed, a baby lying down, an open book lying flat. For those, and whenever you are not sure, answer "same".
Return JSON: {"upright": "same", "sure": 0.9}
- upright: "1" or "2" for the copy that is upright, or "same".
- sure: how sure you are, 0 to 1.`

// turnSure: a turn holds up when the second look picks it this surely.
const turnSure = 0.8

// turnFirst tells whether the turned copy comes first in the second look:
// by the photo, so the model cannot learn a side.
func turnFirst(id string) bool {
	h := fnv.New32a()
	h.Write([]byte(id))
	return h.Sum32()%2 == 0
}

// checkTurn looks a second time at a turn suggested: the picture as it is
// and turned that way side by side. It holds up only when the turned copy
// is picked as upright, surely.
func (c *aiClient) checkTurn(ctx context.Context, img image.Image, turn int, turnedFirst bool) (bool, int, error) {
	turned := img
	for range turn / 90 {
		turned = turnCW(turned)
	}
	pics := []image.Image{img, turned}
	if turnedFirst {
		pics[0], pics[1] = turned, img
	}
	parts := []ai.Part{ai.TextPart(turnPrompt)}
	for i, p := range pics {
		b, err := jpegBytes(p)
		if err != nil {
			return false, 0, err
		}
		parts = append(parts, ai.TextPart(fmt.Sprintf("%d:", i+1)), imagePart(b))
	}
	var m map[string]any
	tokens, err := c.askJSON(ctx, "You check pictures of a private family photo library. Reply with one JSON object only, without markdown.", parts, 100, &m)
	if err != nil {
		return false, tokens, err
	}
	up := strings.Trim(strings.TrimSpace(fmt.Sprint(m["upright"])), `"'`)
	var sure float64
	switch v := m["sure"].(type) {
	case float64:
		sure = v
	case string:
		fmt.Sscanf(v, "%g", &sure)
	}
	want := "2"
	if turnedFirst {
		want = "1"
	}
	return up == want && sure >= turnSure, tokens, nil
}

// askJSON sends one user message (text and pictures) and reads a JSON
// object from the answer into out; it returns the tokens used.
func (c *aiClient) askJSON(ctx context.Context, system string, parts []ai.Part, maxTokens int, out any) (int, error) {
	if c.opt.Thinking {
		maxTokens += 4000
	}
	resp, err := c.chat(ctx, ai.Request{System: system, Messages: []ai.Message{ai.UserWith("", parts...)}, MaxTokens: maxTokens, Temperature: new(0.1)}, !c.opt.Thinking)
	if err != nil {
		return 0, err
	}
	s := reThink.ReplaceAllString(resp.Text, "")
	if i := strings.Index(s, "</think>"); i >= 0 {
		s = s[i+len("</think>"):]
	}
	s = reFence.ReplaceAllString(s, "")
	if err := lenientUnmarshal(s, out); err != nil {
		return resp.Usage.Total(), &aiError{msg: "Antwort ist kein gültiges JSON: " + err.Error(), badAnswer: true}
	}
	return resp.Usage.Total(), nil
}

// CleanupStatus is the progress of the picture check for the UI.
type CleanupStatus struct {
	On     bool           `json:"on"` // the picture check runs (descriptions are on)
	Done   int64          `json:"done"`
	Todo   int64          `json:"todo"`
	Fail   int64          `json:"fail"`
	Error  string         `json:"error,omitempty"`
	Paused int64          `json:"pausedUntil,omitempty"`
	Counts map[string]int `json:"counts"`
	// SmallW, SmallH: photos below both count as small; Docs: documents
	// folders exist
	SmallW int  `json:"smallW"`
	SmallH int  `json:"smallH"`
	Docs   bool `json:"docs"`
}

// Cleanup returns the counts and the progress of the picture check.
func (l *Library) Cleanup() CleanupStatus {
	j := &l.checkJob
	s := CleanupStatus{On: j.client != nil, Counts: l.CleanupCounts(), Docs: l.docsOn()}
	s.SmallW, s.SmallH = l.opt.Cleanup.small()
	if s.On {
		s.Done, s.Todo, s.Fail = j.done.Load(), j.todo.Load(), j.fail.Load()
		s.Error, _ = j.err.Load().(string)
		s.Paused = j.paused.Load()
	}
	return s
}
