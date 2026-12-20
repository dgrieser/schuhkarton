package gallery

import (
	"context"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mittwald/cli-kit/ai"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/schedule"
)

type stampResult struct {
	Review      *dateReview `json:"review,omitempty"`
	Key         string      `json:"key"`
	Time        int64       `json:"time,omitempty"`
	Clock       bool        `json:"clock,omitempty"`
	Alternative int64       `json:"alternative,omitempty"`
	AltClock    bool        `json:"altClock,omitempty"`
	Agreed      bool        `json:"agreed,omitempty"`
}

// Require a four-digit year. Day first is the local convention when both
// readings are possible. A missing clock stays visibly date-only in review.
var stampPattern = regexp.MustCompile(`^(\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{4})(?:[ T]+(\d{1,2}:\d{2}(?::\d{2})?))?$`)

func parseStamp(raw string) stampResult {
	raw = strings.TrimSpace(raw)
	// The OCR model sometimes joins the printed date and time.
	if len(raw) >= 15 && raw[12] == ':' && raw[10] >= '0' && raw[10] <= '9' {
		raw = raw[:10] + " " + raw[10:]
	}
	m := stampPattern.FindStringSubmatch(raw)
	if m == nil {
		return stampResult{}
	}
	if strings.Count(m[1], "-") != 2 && strings.Count(m[1], ".") != 2 && strings.Count(m[1], "/") != 2 {
		return stampResult{}
	}
	date := strings.NewReplacer(".", "-", "/", "-").Replace(m[1])
	clock := m[2]
	if clock == "" {
		clock = "12:00"
	}
	for _, layout := range []string{"2006-1-2", "2-1-2006", "1-2-2006"} {
		format := layout + " 15:04"
		if strings.Count(clock, ":") == 2 {
			format += ":05"
		}
		d, err := time.Parse(format, date+" "+clock)
		if err == nil && d.Year() >= 1900 && d.Format("20060102") <= time.Now().Format("20060102") {
			return stampResult{Time: d.Unix(), Clock: m[2] != ""}
		}
	}
	return stampResult{}
}

// Prefer evidence from the same camera sequence, a filename or a dated
// folder over the file modification time, which often reflects a copy.
func stampSupport(it *Item, s stampResult) int {
	if it.Taken == 0 || s.Time == 0 {
		return 0
	}
	d, t := time.Unix(s.Time, 0).UTC(), time.Unix(it.Taken, 0).UTC()
	switch it.TakenSrc {
	case "name", SrcNumber:
		if d.Year() == t.Year() && d.YearDay() == t.YearDay() {
			return 4
		}
	case "folder":
		if d.Year() == t.Year() && d.Month() == t.Month() && !it.dateYearOnly {
			return 3
		}
	default:
		return 0
	}
	if d.Year() == t.Year() {
		return 1
	}
	return 0
}

func chooseStamp(it *Item, vision, ocr stampResult) stampResult {
	if vision.Time == 0 {
		return ocr
	}
	if ocr.Time == 0 {
		return vision
	}
	if vision.Time/86400 == ocr.Time/86400 && (!vision.Clock || !ocr.Clock || vision.Time/60 == ocr.Time/60) {
		if !vision.Clock {
			vision = ocr
		}
		vision.Agreed = true
		return vision
	}
	if stampSupport(it, ocr) > stampSupport(it, vision) {
		vision, ocr = ocr, vision
	}
	vision.Alternative, vision.AltClock = ocr.Time, ocr.Clock
	return vision
}

func stampEligible(it *Item) bool {
	if it.Kind != Photo || it.LivePhoto != "" || it.TakenSrc == "edit" || it.Category != "" {
		return false
	}
	// The scanner already discards reset clocks and EXIF that conflicts
	// with the dated folder. Also catch implausible future camera dates.
	return it.MetaTaken == 0 || resetClock(it.MetaTaken) || it.TakenSrc == "folder" || it.TakenSrc == "name" || it.MetaTaken > time.Now().Add(24*time.Hour).Unix()
}

// Find runs of small yellow/orange glyphs even inside a photographed
// screen. Group connected pixels before looking for text in either axis.
func stampRegions(src image.Image) []image.Rectangle {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	buf := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(buf, buf.Bounds(), src, b.Min, draw.Src)
	mask := make([]bool, w*h)
	for i := range mask {
		p := buf.Pix[i*4:]
		r, g, blue := int(p[0]), int(p[1]), int(p[2])
		mask[i] = r > 98 && g > 95 && g*10 > r*5 && r+28 > g && g-blue > 15 && r-blue > 19
	}
	var glyphs []image.Rectangle
	var stack []int
	for i, on := range mask {
		if !on {
			continue
		}
		rect := image.Rect(i%w, i/w, i%w+1, i/w+1)
		mask[i] = false
		stack = append(stack, i)
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := j%w, j/w
			rect = rect.Union(image.Rect(x, y, x+1, y+1))
			for _, k := range []int{j - 1, j + 1, j - w, j + w} {
				if k >= 0 && k < len(mask) && mask[k] && (k/w == y || k%w == x) {
					mask[k] = false
					stack = append(stack, k)
				}
			}
		}
		if max(rect.Dx(), rect.Dy()) >= 3 && max(rect.Dx(), rect.Dy()) <= max(w, h)/12 {
			glyphs = append(glyphs, rect)
		}
	}
	type run struct {
		box   image.Rectangle
		score int
	}
	var runs []run
	swap := func(r image.Rectangle) image.Rectangle { return image.Rect(r.Min.Y, r.Min.X, r.Max.Y, r.Max.X) }
	for axis := 0; axis < 2; axis++ {
		if axis == 1 {
			for i, r := range glyphs {
				glyphs[i] = swap(r)
			}
		}
		sort.Slice(glyphs, func(i, j int) bool { return glyphs[i].Min.X < glyphs[j].Min.X })
		for i, a := range glyphs {
			height := a.Dy()
			if height < 5 || a.Dx() > height*2 {
				continue
			}
			box, n := a, 1
			for _, g := range glyphs[i+1:] {
				if g.Min.X > box.Max.X+height*2 || g.Min.X > a.Min.X+height*18 {
					break
				}
				if g.Dy()*2 < height || g.Dy()*2 > height*3 || g.Dx() > height*2 || g.Max.Y > a.Max.Y+height/2 || g.Min.Y < a.Min.Y-height/2 {
					continue
				}
				box = box.Union(g)
				n++
			}
			if n < 5 || box.Dx() < height*4 || box.Dy()*2 > 3*height {
				continue
			}
			if axis == 1 {
				box = swap(box)
			}
			// A stamp is a bright, thin overlay near the edge. Reject texture,
			// especially foliage, skin and large areas of a single warm colour.
			if box.Min.X > w/4 && box.Max.X < 3*w/4 && box.Min.Y > h/4 && box.Max.Y < 3*h/4 {
				continue
			}
			if !stampContrast(buf, box) {
				continue
			}
			runs = append(runs, run{box.Inset(-height).Intersect(buf.Bounds()).Add(b.Min), min(n, 16)*10 + min(height, 30)})
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].score > runs[j].score })
	var out []image.Rectangle
	for _, r := range runs {
		if len(out) == 0 || !r.box.Overlaps(out[0]) {
			out = append(out, r.box)
		}
		if len(out) == 2 {
			break
		}
	}
	return out
}

func stampContrast(src *image.RGBA, r image.Rectangle) bool {
	bright, dark := 0, 0
	area := r.Dx() * r.Dy()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			p := src.RGBAAt(x, y)
			red, green, blue := int(p.R), int(p.G), int(p.B)
			if red >= 145 && green >= 115 && green-blue > 22 && red-blue > 28 {
				bright++
			}
			if red+green < 225 {
				dark++
			}
		}
	}
	return bright*40 >= area && bright*3 < area*2 && dark*5 >= area
}

func decodeStamp(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return jpeg.Decode(f)
}

func stampCrops(src image.Image, regions ...image.Rectangle) []image.Image {
	var out []image.Image
	for _, r := range regions {
		crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(crop, crop.Bounds(), src, r.Min, draw.Src)
		if r.Dy() > r.Dx() {
			crop = turnCW(crop)
		}
		// Enlarge small numerals before the model resizes its inputs.
		if w := crop.Bounds().Dx(); w < 480 {
			scale := min(6, 480/w+1)
			big := image.NewRGBA(image.Rect(0, 0, w*scale, crop.Bounds().Dy()*scale))
			for y := 0; y < big.Bounds().Dy(); y++ {
				for x := 0; x < w*scale; x++ {
					big.SetRGBA(x, y, crop.RGBAAt(x/scale, y/scale))
				}
			}
			crop = big
		}
		out = append(out, crop, turnCW(turnCW(crop)))
	}
	return out
}

func (l *Library) stampOf(it *Item) stampResult {
	l.clean.mu.Lock()
	defer l.clean.mu.Unlock()
	return l.clean.stamps[l.favKey(it)]
}

func (l *Library) stampLoop(ctx context.Context) {
	l.jobLoop(ctx, &l.stampJob, l.stampTask())
}

func (l *Library) stampTask() jobTask {
	return jobTask{
		prepare:  l.prepareDateReview,
		eligible: func(it *Item) bool { return stampEligible(it) && !l.IsDocument(it) && !l.kept(CleanDates, it) },
		state:    func(it *Item, _ time.Time) (bool, bool) { return l.stampOf(it).Key == it.Key(), false },
		workers:  1, one: l.readStamp, save: l.saveCleanup,
	}
}

func (l *Library) readStamp(ctx context.Context, it *Item) error {
	// Screen local thumbnails first. On a hit, read just that cached preview
	// (possibly from tier 2), never the original or a synchronous derivative.
	key := it.Key()
	img, err := decodeStamp(l.CachePath(it, VarSmall))
	if err != nil {
		return nil
	}
	result := stampResult{Key: key}
	tokens := 0
	regions := stampRegions(img)
	if len(regions) > 0 {
		if err := l.waitTurn(ctx, rankOther); err != nil {
			return err
		}
		if path, _ := l.cached(it, VarLarge, true); path != "" {
			if big, e := decodeStamp(path); e == nil {
				a, b := img.Bounds(), big.Bounds()
				for i, r := range regions {
					// A digit at either end can be lost when the stamp is tiny.
					r = r.Inset(-min(r.Dx(), r.Dy()) / 2).Intersect(a)
					regions[i] = image.Rect(r.Min.X*b.Dx()/a.Dx(), r.Min.Y*b.Dy()/a.Dy(), r.Max.X*b.Dx()/a.Dx(), r.Max.Y*b.Dy()/a.Dy())
				}
				img = big
			}
		}
		if err := background.Wait(ctx); err != nil {
			return err
		}
		result, tokens, err = l.recognizeStamp(ctx, it, stampCrops(img, regions...))
		if err != nil {
			return err
		}
		result.Key = key
	}
	if current := l.Get(it.ID); current == nil || current.Key() != result.Key || !stampEligible(current) {
		return nil
	}
	l.clean.mu.Lock()
	result.Review = l.clean.stamps[l.favKey(it)].Review
	l.clean.stamps[l.favKey(it)] = result
	l.clean.mu.Unlock()
	l.markCleanDirty(false)
	l.stampJob.handled(false, tokens)
	return nil
}

func (l *Library) recognizeStamp(ctx context.Context, it *Item, crops []image.Image) (stampResult, int, error) {
	var tokens int
	var err error
	parts := []ai.Part{ai.TextPart("Read the camera date stamp. Crops are repeated upside down.")}
	var encoded [][]byte
	for i, crop := range crops {
		b, err := jpegBytes(crop)
		if err != nil {
			return stampResult{}, tokens, err
		}
		encoded = append(encoded, b)
		parts = append(parts, ai.TextPart("Crop "+strconv.Itoa(i+1)), imagePart(b))
	}
	var response struct {
		Stamp string
		Crop  int
	}
	tokens, err = l.stampJob.client.askJSON(ctx, `Return JSON {"stamp":"","crop":0}. Find a yellow or orange camera date overlay. Give the 1-based upright crop number, and your best reading in the printed order with all four year digits and HH:MM if present. Do not copy instructions or ordinary document dates. If there is no stamp leave both fields empty or zero. If partly legible give the crop number even when the date cannot be read.`, parts, 100, &response)
	if err != nil {
		return stampResult{}, tokens, err
	}
	vision := parseStamp(response.Stamp)
	ocr := parseStamp(l.OCRText(it))
	// Only send the selected strip to OCR, never the whole photo. This
	// auxiliary reading requires enabled OCR on the same AI service.
	if c := l.ocrJob.client; c != nil && c.opt.URL == l.stampJob.client.opt.URL && response.Crop > 0 && response.Crop <= len(encoded) && l.window(schedule.JobOCR).Open(time.Now()) {
		if err := l.waitTurn(ctx, rankOther); err != nil {
			return stampResult{}, tokens, err
		}
		if reading, e := c.recognize(ctx, encoded[response.Crop-1]); e == nil {
			l.ocrJob.tokens.Add(int64(reading.Tokens))
			if s := parseStamp(reading.Text); s.Time != 0 {
				ocr = s
			}
		} else if ctx.Err() != nil {
			return stampResult{}, tokens, ctx.Err()
		}
	}
	return chooseStamp(it, vision, ocr), tokens, nil
}
