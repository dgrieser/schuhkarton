package gallery

// What is known about a named person besides the name: a nickname ("Spitzname")
// and what they are (male, female, a dog, a cat …). Both go to the
// description model with the faces of a photo. What they are is guessed by
// the model from the name and some faces when nobody said it; anybody with
// an account can change both. Kept in people.json by name.

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mittwald/cli-kit/ai"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// The kinds of people and animals.
const (
	KindMale   = "male"
	KindFemale = "female"
	KindDog    = "dog"
	KindCat    = "cat"
	KindHorse  = "horse"
	KindBird   = "bird"
	KindAnimal = "animal" // another animal
)

// PersonKinds lists them in the order shown.
var PersonKinds = []string{KindMale, KindFemale, KindDog, KindCat, KindHorse, KindBird, KindAnimal}

// kindWords are the words the description model gets after a name.
var kindWords = map[string]string{KindMale: "männlich", KindFemale: "weiblich", KindDog: "Hund", KindCat: "Katze",
	KindHorse: "Pferd", KindBird: "Vogel", KindAnimal: "Tier"}

// MaxNick is the longest nickname.
const MaxNick = 60

// PersonInfo is what is known about a named person.
type PersonInfo struct {
	Nick string `json:"nick,omitempty"`
	Kind string `json:"kind,omitempty"`
	// Auto: Kind was guessed (not set by somebody); Set: somebody set
	// Kind, also to nothing (never guessed then); Tried: when a guess
	// was last asked for (unix seconds)
	Auto  bool  `json:"auto,omitempty"`
	Set   bool  `json:"set,omitempty"`
	Tried int64 `json:"tried,omitempty"`
}

func (p *PersonInfo) empty() bool {
	return p == nil || p.Nick == "" && p.Kind == "" && !p.Set && p.Tried == 0
}

// PeopleInfo returns what is known about the named people, by name.
func (l *Library) PeopleInfo() map[string]PersonInfo {
	s := l.people
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]PersonInfo, len(s.info))
	for n, p := range s.info {
		if p.Nick != "" || p.Kind != "" {
			out[n] = *p
		}
	}
	return out
}

// InfoOf returns what is known about one name.
func (l *Library) InfoOf(name string) PersonInfo {
	s := l.people
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p := s.info[name]; p != nil {
		return *p
	}
	return PersonInfo{}
}

// SetPersonInfo sets the nickname and the kind of a named person (nil: left
// as it is; kind "": not known, and not guessed again). It returns what was
// there before.
func (l *Library) SetPersonInfo(name string, nick, kind *string) (PersonInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" || !approvedLabel(name) || name == labelHidden || name == labelNoFace {
		return PersonInfo{}, errBadName
	}
	if kind != nil && *kind != "" && !slices.Contains(PersonKinds, *kind) {
		return PersonInfo{}, errBadKind
	}
	if nick != nil {
		n := strings.Join(strings.Fields(*nick), " ")
		if utf8.RuneCountInString(n) > MaxNick {
			return PersonInfo{}, errLongNick
		}
		nick = &n
	}
	s := l.people
	s.mu.Lock()
	p := s.info[name]
	var was PersonInfo
	if p == nil {
		p = &PersonInfo{}
	} else {
		was = *p
	}
	if nick != nil {
		p.Nick = *nick
	}
	if kind != nil {
		p.Kind, p.Auto, p.Set = *kind, false, true
	}
	if p.empty() {
		delete(s.info, name)
	} else {
		s.info[name] = p
	}
	s.mu.Unlock()
	if err := s.save(); err != nil {
		return was, err
	}
	l.bump()
	l.kickContext() // the descriptions of their photos say it
	return was, nil
}

// RestorePersonInfo puts back what SetPersonInfo returned (undo).
func (l *Library) RestorePersonInfo(name string, was PersonInfo) error {
	name = strings.TrimSpace(name)
	if name == "" || !approvedLabel(name) || name == labelHidden || name == labelNoFace {
		return errBadName
	}
	if was.Kind != "" && !slices.Contains(PersonKinds, was.Kind) {
		return errBadKind
	}
	if utf8.RuneCountInString(was.Nick) > MaxNick {
		return errLongNick
	}
	s := l.people
	s.mu.Lock()
	if was.empty() {
		delete(s.info, name)
	} else {
		cp := was
		s.info[name] = &cp
	}
	s.mu.Unlock()
	l.bump()
	l.kickContext()
	return s.save()
}

// renameInfo gives a new name (a person was renamed) what is known about
// the old one; a name that has its own already keeps it. The old name keeps
// its copy: undoing the rename brings it back with it.
func (s *peopleStore) renameInfo(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	if p := s.info[from]; p != nil && s.info[to] == nil {
		cp := *p
		s.info[to] = &cp
	}
}

// --- guessing what a person is ----------------------------------------------------

// kindRetry: a person whose kind could not be told is asked about again after this.
const kindRetry = 7 * 24 * time.Hour

// kindLoop guesses what named people are, after names were given and now
// and then, with the description model.
func (l *Library) kindLoop(ctx context.Context) {
	defer l.bg.Done()
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.kindWake:
		case <-timer.C:
		}
		// in the window of the descriptions, stopped when it closes
		wctx, cancel, ok := l.window(schedule.JobAI).Wait(ctx)
		if !ok {
			return
		}
		l.guessKinds(wctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(time.Hour)
	}
}

func (l *Library) kickKinds() {
	if l.kindWake == nil {
		return
	}
	select {
	case l.kindWake <- struct{}{}:
	default:
	}
}

// kickKindsSoon kicks once grouping caught up with a name just given.
func (l *Library) kickKindsSoon() {
	if l.kindWake != nil {
		time.AfterFunc(30*time.Second, l.kickKinds)
	}
}

// guessKinds asks about every named person nobody said the kind of.
func (l *Library) guessKinds(ctx context.Context) {
	c := l.aiJob.client
	if c == nil {
		return
	}
	type ask struct {
		name  string
		faces []FaceRef
	}
	var todo []ask
	now := time.Now()
	s := l.people
	s.mu.RLock()
	for _, p := range s.people {
		if p.Name == "" || len(p.refs) == 0 {
			continue
		}
		if in := s.info[p.Name]; in != nil && (in.Kind != "" || in.Set || now.Sub(time.Unix(in.Tried, 0)) < kindRetry) {
			continue
		}
		refs := []FaceRef{p.Cover}
		for _, r := range p.refs {
			if len(refs) >= 3 {
				break
			}
			if r != p.Cover {
				refs = append(refs, r)
			}
		}
		todo = append(todo, ask{p.Name, refs})
	}
	s.mu.RUnlock()
	if len(todo) == 0 {
		return
	}
	// what was guessed is kept also when the service stops answering halfway
	defer func() {
		if err := s.save(); err != nil {
			l.logf("people.json: %v", err)
		}
		l.kickContext()
	}()
	for _, a := range todo {
		if ctx.Err() != nil {
			return
		}
		var pics [][]byte
		for _, r := range a.faces {
			it := l.Get(r.Item)
			if it == nil {
				continue
			}
			if b, err := os.ReadFile(l.FacePath(it, r.Idx)); err == nil {
				pics = append(pics, b)
			}
		}
		kind, err := c.guessKind(ctx, a.name, pics)
		if err != nil {
			if stop := jobStop(ctx, err); stop != nil {
				l.logf("guessing kinds: %v", err)
				return
			}
			l.logf("guessing the kind of %s: %v", a.name, err)
		}
		s.mu.Lock()
		in := s.info[a.name]
		if in == nil {
			in = &PersonInfo{}
		}
		if in.Kind == "" && !in.Set { // nobody set it meanwhile
			in.Tried = time.Now().Unix()
			if kind != "" {
				in.Kind, in.Auto = kind, true
			}
			s.info[a.name] = in
		}
		s.mu.Unlock()
		if kind != "" {
			l.logf("guessed %s: %s", a.name, kind)
			l.bump()
		}
	}
}

// guessKind asks what a named person is ("" when the model cannot tell).
func (c *aiClient) guessKind(ctx context.Context, name string, faces [][]byte) (string, error) {
	prompt := `In a private family photo library, a person or pet is called "` + name + `".`
	if len(faces) > 0 {
		prompt += " The pictures are crops of their face from different photos."
	}
	prompt += `
Tell what they are from the name and the pictures: a male person, a female person, or which animal.
Return JSON: {"kind": "male", "sure": 0.9}
- kind: one of male, female, dog, cat, horse, bird, animal (another animal), unknown.
- sure: how sure you are, 0 to 1. Say unknown when you cannot tell.`
	parts := []ai.Part{ai.TextPart(prompt)}
	for _, f := range faces {
		parts = append(parts, imagePart(f))
	}
	var m map[string]any
	if _, err := c.askJSON(ctx, "You help to organize a private family photo library. Reply with one JSON object only, without markdown.", parts, 100, &m); err != nil {
		return "", err
	}
	k, _ := m["kind"].(string)
	k = strings.ToLower(strings.TrimSpace(k))
	sure, _ := m["sure"].(float64)
	if !slices.Contains(PersonKinds, k) || sure < 0.6 {
		return "", nil
	}
	return k, nil
}

var (
	errBadName  = errors.New("unbekannte Person")
	errBadKind  = errors.New("unbekannte Art")
	errLongNick = errors.New("Spitzname zu lang")
)
