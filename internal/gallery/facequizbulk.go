package gallery

import (
	"errors"
	"strings"
)

// ErrReviewChanged tells the client to refresh and ask for confirmation again.
var ErrReviewChanged = errors.New("face selection changed")

// ApplyQuizSelection answers the exact questions from the confirmation
// dialog. A single save, regroup and history entry cover the entire edit.
func (l *Library) ApplyQuizSelection(mode, name string, faces []QuizFace) (map[string]string, error) {
	name = strings.TrimSpace(name)
	if len(faces) == 0 || (mode != "name" && mode != "approve") ||
		(mode == "approve" && name != "") ||
		(mode == "name" && (!approvedLabel(name) || name == labelNoFace || name == labelHidden)) {
		return nil, errors.New("invalid selection or name")
	}
	before, err := l.applyQuizLabels(mode, name, faces)
	if err != nil {
		return nil, err
	}
	l.promoteNow.Store(true)
	if mode == "name" {
		l.kickKindsSoon()
	}
	if len(before) > len(faces) {
		l.markDirty() // group hints live in the item cache
	}
	if err := l.people.save(); err != nil {
		return nil, err
	}
	l.regroup()
	return before, nil
}

// Validate every face under the same locks as the edit. Never approve a
// changed assignment or extend a name to new members of an old group.
func (l *Library) applyQuizLabels(mode, name string, faces []QuizFace) (map[string]string, error) {
	s := l.people
	l.mu.Lock()
	defer l.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	labels := make(map[string]string, len(faces))
	hints := map[*Item][]int{}
	groups := map[string]bool{}
	for _, q := range faces {
		it := l.byID[q.Item]
		if it == nil || !quizKind(it) || q.Idx < 0 || q.Idx >= len(it.Faces) ||
			!sameQuizFace(q, quizFace(it, q.Idx)) {
			return nil, ErrReviewChanged
		}
		self := FaceRef{q.Item, q.Idx}
		key := self.key()
		f, label := it.Faces[q.Idx], s.labels[key]
		p := s.byID[s.byFace[key]]
		if labels[key] != "" || f.Twin {
			return nil, ErrReviewChanged
		}
		if mode == "approve" {
			if p == nil || p.ID != q.Person || p.Name != q.Name || !quizApproval(it, f, label, p.Name) {
				return nil, ErrReviewChanged
			}
			labels[key] = p.Name
			continue
		}

		labels[key] = name
		if p == nil {
			if q.Person != "" || !quizLone(it, f, label) {
				return nil, ErrReviewChanged
			}
			continue
		}
		if p.Name != "" || p.ID != q.Person || groups[p.ID] || !quizGroupFace(f, label) ||
			q.GroupKey != l.quizGroupKey(p.refs) {
			return nil, ErrReviewChanged
		}
		groups[p.ID] = true
		// As in HintGroup, the representative is named. The other
		// undecided faces receive a suggestion and stay unapproved.
		found := false
		for _, r := range p.refs {
			if r == self {
				found = true
				continue
			}
			other := l.byID[r.Item]
			if other == nil || r.Idx < 0 || r.Idx >= len(other.Faces) || s.byFace[r.key()] != p.ID {
				continue
			}
			of := other.Faces[r.Idx]
			if !other.FacesOK && !of.OK && !of.Manual && quizGroupFace(of, s.labels[r.key()]) {
				hints[other] = append(hints[other], r.Idx)
			}
		}
		if !found {
			return nil, ErrReviewChanged
		}
	}

	before := make(map[string]string, len(labels))
	for k, value := range labels {
		before[k] = s.labels[k]
		s.setLabel(k, value)
	}
	for it, indices := range hints {
		updated := append([]Face(nil), it.Faces...)
		for _, i := range indices {
			before[HintUndoPrefix+FaceRef{it.ID, i}.key()] = updated[i].Hint
			updated[i].Hint = name
		}
		it.Faces = updated
	}
	return before, nil
}
