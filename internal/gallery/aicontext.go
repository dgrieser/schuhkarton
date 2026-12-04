package gallery

// What the description model gets besides the picture: the people whose
// faces were recognized (with their nickname, gender or animal, and where
// they are), the notes written about the file and the text recognized in
// it. A description does not wait for them: it is made from the picture
// alone at first, and made again when they change. What they were is kept
// with the description as a signature (AIInfo.Ctx); a face approved as the
// person it already was changes nothing.

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// aiPerson is one recognized face.
type aiPerson struct {
	Label  string `json:"l"`           // how to call them, with the gender or animal: "Heinzi (männlich)"
	Full   string `json:"f,omitempty"` // the full name when Label is a nickname
	Region string `json:"r,omitempty"` // where in the picture: "top left" ("" in videos)
	box    [4]float32
}

// aiFacts is what the model gets besides the picture.
type aiFacts struct {
	People []aiPerson `json:"p,omitempty"`
	Notes  []string   `json:"n,omitempty"`
	OCR    string     `json:"o,omitempty"`
}

func (f aiFacts) empty() bool { return len(f.People) == 0 && len(f.Notes) == 0 && f.OCR == "" }

// aiOCRChars: the recognized text the model gets at most.
const aiOCRChars = 1500

// personLabel is a name as the model gets it: the nickname instead of the
// name when there is one, and the gender or animal in parentheses.
func personLabel(name string, in PersonInfo) (label, full string) {
	label = name
	if in.Nick != "" {
		label, full = in.Nick, name
	}
	if w := kindWords[in.Kind]; w != "" {
		label += " (" + w + ")"
	}
	return label, full
}

// region tells where a box is, the way a person says it.
func region(x, y, w, h float32) string {
	cx, cy := x+w/2, y+h/2
	row, col := "middle", "center"
	switch {
	case cy < 1.0/3:
		row = "top"
	case cy > 2.0/3:
		row = "bottom"
	}
	switch {
	case cx < 1.0/3:
		col = "left"
	case cx > 2.0/3:
		col = "right"
	}
	switch {
	case row == "middle" && col == "center":
		return "center"
	case row == "middle":
		return col
	case col == "center":
		return row
	}
	return row + " " + col
}

// aiFacts collects what the model gets about a file.
func (l *Library) aiFacts(it *Item) aiFacts {
	var f aiFacts
	seen := map[string]bool{}
	for i, fc := range it.Faces {
		if fc.Missing || fc.Twin || (it.Kind == Photo && fc.Cut()) { // cut away by a crop: not in the picture
			continue
		}
		_, name := l.FacePerson(it.ID, i)
		if name == "" || !approvedLabel(name) || name == labelHidden || name == labelNoFace {
			continue
		}
		label, full := personLabel(name, l.InfoOf(name))
		p := aiPerson{Label: label, Full: full}
		if it.Kind == Video {
			if seen[name] { // a video has a face per moment
				continue
			}
			seen[name] = true
		} else {
			p.Region = region(fc.X, fc.Y, fc.W, fc.H)
			p.box = [4]float32{fc.X, fc.Y, fc.X + fc.W, fc.Y + fc.H}
		}
		f.People = append(f.People, p)
	}
	sort.SliceStable(f.People, func(a, b int) bool { // left to right
		return f.People[a].box[0] < f.People[b].box[0]
	})
	for _, n := range l.NotesOf(it) {
		if t := strings.TrimSpace(n.Text); t != "" {
			f.Notes = append(f.Notes, t)
		}
	}
	if o := l.ocrOf(it); o != nil && o.Err == "" {
		f.OCR = clipRunes(strings.TrimSpace(o.Text), aiOCRChars)
	}
	return f
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + " …"
}

// sig is the signature of the facts ("" without any: descriptions made
// before there were facts stay as they are).
func (f aiFacts) sig() string {
	if f.empty() {
		return ""
	}
	b, _ := json.Marshal(f)
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:8])
}

// text is the part of the prompt about the facts; w and h are the size of
// the picture sent (0: positions in words only).
func (f aiFacts) text(subject string, w, h int) string {
	var b strings.Builder
	if len(f.People) > 0 {
		if subject == "video" {
			b.WriteString("People recognized in the video by their faces (the name is how to call them):\n")
		} else {
			b.WriteString("People recognized in the " + subject + " by their faces (the name is how to call them, then where they are):\n")
		}
		for _, p := range f.People {
			b.WriteString("- " + p.Label)
			if p.Region != "" {
				b.WriteString(": " + p.Region)
				if w > 0 && h > 0 {
					fmt.Fprintf(&b, ", face at x %d–%d, y %d–%d", int(p.box[0]*float32(w)), int(p.box[2]*float32(w)),
						int(p.box[1]*float32(h)), int(p.box[3]*float32(h)))
				}
			}
			b.WriteString("\n")
		}
		if w > 0 && h > 0 && subject != "video" {
			fmt.Fprintf(&b, "(Pixel positions are in the picture you get, %d×%d pixels, from the top left corner.)\n", w, h)
		}
		for _, p := range f.People {
			if p.Full != "" {
				name, _, _ := strings.Cut(p.Label, " (")
				fmt.Fprintf(&b, "%s is the nickname of %s.\n", name, p.Full)
			}
		}
		b.WriteString("What is in parentheses after a name is the gender (männlich: male, weiblich: female) or, for a pet, the animal. " +
			"Use the gender only for articles, pronouns and grammar; never write it in the descriptions or tags. " +
			"Call these people by the names given (a nickname where there is one) in the descriptions.\n")
	}
	if len(f.Notes) > 0 {
		b.WriteString("Notes the family wrote about this " + subject + " (use what they tell, like the occasion, the place or who is who; do not copy them):\n")
		for _, n := range f.Notes {
			b.WriteString("«" + clipRunes(n, 600) + "»\n")
		}
	}
	if f.OCR != "" {
		b.WriteString("Text recognized in the picture (automatic, may contain mistakes; use it to understand the picture, do not copy it):\n«" + f.OCR + "»\n")
	}
	return b.String()
}
