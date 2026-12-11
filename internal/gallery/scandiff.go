package gallery

import "sort"

// A scan reads the folders, then the metadata of new files, and only then
// sets its list of items: that takes from seconds to many minutes. What
// changes the list meanwhile (a file put in the trash, moved, renamed,
// restored, imported) would be undone by that list: a deleted video came
// back without its file. itemDiff records those changes while a scan runs,
// and the scan's list takes them over.
type itemDiff struct {
	gone  map[string]bool  // ids taken out of the list
	added map[string]*Item // items put in (the newest by id)
}

func newItemDiff() *itemDiff {
	return &itemDiff{gone: map[string]bool{}, added: map[string]*Item{}}
}

// record notes the change from the list old (by id) to items (m by id).
func (d *itemDiff) record(old map[string]*Item, items []*Item, m map[string]*Item) {
	for id := range old {
		if m[id] == nil {
			d.gone[id] = true
			delete(d.added, id)
		}
	}
	for _, it := range items {
		if old[it.ID] != it {
			d.added[it.ID] = it
			delete(d.gone, it.ID)
		}
	}
}

// apply puts the changes into a scan's list (m by id) and tells whether
// it changed.
func (d *itemDiff) apply(items []*Item, m map[string]*Item) ([]*Item, bool) {
	changed := false
	// an item moved again after it was recorded has a new id by now: its
	// old one is gone, the item counts under the new one
	var moved []*Item
	for k, it := range d.added {
		if it.ID != k {
			delete(d.added, k)
			d.gone[k] = true
			moved = append(moved, it)
		}
	}
	for _, it := range moved {
		d.added[it.ID] = it
		delete(d.gone, it.ID)
	}
	if len(d.gone) > 0 {
		out := items[:0]
		for _, it := range items {
			if d.gone[it.ID] {
				delete(m, it.ID)
				changed = true
				continue
			}
			out = append(out, it)
		}
		items = out
	}
	for id, it := range d.added {
		cur, ok := m[id]
		if ok && cur == it {
			continue
		}
		changed = true
		m[id] = it
		if !ok {
			items = append(items, it)
			continue
		}
		for i := range items {
			if items[i].ID == id {
				items[i] = it
				break
			}
		}
	}
	// one entry per id (the scan may hold the moved item itself)
	seen := make(map[string]bool, len(items))
	out := items[:0]
	for _, it := range items {
		if seen[it.ID] {
			changed = true
			continue
		}
		seen[it.ID] = true
		if m[it.ID] != it {
			if d.added[it.ID] != nil {
				it = d.added[it.ID]
			}
			m[it.ID] = it
		}
		out = append(out, it)
	}
	items = out
	for id, it := range m {
		if !seen[id] || it.ID != id {
			delete(m, id)
		}
	}
	if changed {
		sortItems(items)
	}
	return items, changed
}

// sortItems orders the list as the gallery shows it: newest first.
func sortItems(items []*Item) {
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].Taken != items[b].Taken {
			return items[a].Taken > items[b].Taken
		}
		return items[a].Rel > items[b].Rel
	})
}
