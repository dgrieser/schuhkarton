package gallery

import (
	"path"
	"strings"
)

// DocMove is where files go to become documents: a documents folder with
// their own folder below it.
type DocMove struct {
	Root string   `json:"root"`
	Dir  string   `json:"dir"`
	IDs  []string `json:"ids"`
}

// DocTargets groups files by the documents folder they move to (as the
// cleanup suggests it). Files that are documents already are left out.
func (l *Library) DocTargets(ids []string) []DocMove {
	if !l.docsOn() {
		return nil
	}
	var out []DocMove
	at := map[[2]string]int{}
	for _, id := range ids {
		it := l.Get(id)
		if it == nil || it.LivePhoto != "" || l.IsDocument(it) {
			continue
		}
		root, dir := l.docTarget(it)
		k := [2]string{root, dir}
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, DocMove{Root: root, Dir: dir})
		}
		out[i].IDs = append(out[i].IDs, id)
	}
	return out
}

// RecheckDocs has the picture check look at every photo again that it
// looked at before and that is no document (nor left a photo on purpose):
// documents are searched anew. The answers so far count until then. It
// returns how many photos are looked at again.
func (l *Library) RecheckDocs() int {
	if !l.CheckOn() || !l.docsOn() {
		return 0
	}
	n := 0
	for _, it := range l.Items() {
		if !l.checkEligible(it) || l.IsDocument(it) || l.kept(CleanDocs, it) {
			continue
		}
		key := l.favKey(it)
		l.clean.mu.Lock()
		if ci := l.clean.check[key]; ci != nil && ci.Err == "" && !ci.Again {
			cp := *ci // replaced, not changed: readers keep the copy they took
			cp.Again = true
			l.clean.check[key] = &cp
			n++
		}
		l.clean.mu.Unlock()
	}
	if n > 0 {
		l.markCleanDirty(true)
		l.kickCheck()
	}
	return n
}

// DefaultDocFolders are the folder names whose files count as documents
// when none are configured.
var DefaultDocFolders = []string{"Dokumente", "Documents", "Scans", "Belege"}

// IsDocument reports whether an item lies below a documents folder (the
// root's own name counts too). Galleries hide documents unless asked for.
func (l *Library) IsDocument(it *Item) bool {
	if !l.docsOn() {
		return false
	}
	// The folder, never the filename, decides. Folding every component and
	// every configured name per photo dominated both cleanup and /api/items.
	k := documentDir{it.Root, path.Dir(it.Rel)}
	if v, ok := l.documentDirs.Load(k); ok {
		return v.(bool)
	}
	doc := l.isDocumentAt(it.Root, it.Rel)
	l.documentDirs.Store(k, doc)
	return doc
}

type documentDir struct {
	root int
	dir  string
}

// isDocumentAt reports whether a file at rel in root ri counts as a document.
func (l *Library) isDocumentAt(ri int, rel string) bool {
	names := l.opt.DocFolders
	if names == nil {
		names = DefaultDocFolders
	}
	if len(names) == 0 {
		return false
	}
	parts := []string{l.opt.Roots[ri].Name}
	if dir := path.Dir(rel); dir != "." {
		parts = append(parts, strings.Split(dir, "/")...)
	}
	for _, p := range parts {
		fp := fold(p)
		for _, n := range names {
			if fp == fold(n) {
				return true
			}
		}
	}
	return false
}
