package gallery

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Learn changes in one person's appearance from their own camera photos.
// The fit lives only for this date index, so corrections take effect on the
// next request. The result is a review hint and never supplies a day or time.
type yearSample struct {
	face Face
	date float64 // fractional calendar year
}

type yearTrend struct {
	samples []yearSample
	weights []float64
	offset  float64
	spread  int
}

func (idx *dateIndex) estimateFaceYear(p *datePhoto) DateHint {
	var hint DateHint
	lo, hi := 0, 0
	for _, f := range p.faces {
		if len(f.face.Emb) == 0 || len(f.face.Emb2) == 0 {
			continue
		}
		// A manual check may itself be a reference. Omit it from
		// training and never share that fit with another target.
		camera := p.it.TakenSrc == "exif"
		model, cached := idx.trends[f.name]
		if !cached || camera {
			model = fitYearTrend(idx.people[f.name], f.name, p.it.ID)
			if !camera {
				if idx.trends == nil {
					idx.trends = make(map[string]*yearTrend)
				}
				idx.trends[f.name] = model
			}
		}
		if model == nil {
			continue
		}
		y := model.predict(f.face)
		if y == 0 {
			continue
		}
		if hint.Year == 0 {
			lo, hi = y, y
		}
		lo, hi = min(lo, y), max(hi, y)
		if hi-lo > 3 {
			return DateHint{}
		}
		if hint.Year == 0 || model.spread < hint.YearError {
			hint = DateHint{Source: "faces", Year: y, YearError: model.spread}
		}
	}
	return hint
}

// Use one clear face per camera day. A burst, a file copy, or accepting
// a previous estimate must never teach the model a new year.
func yearSamples(photos []*datePhoto, name, omit string) []yearSample {
	type choice struct {
		yearSample
		score float64
		id    string
	}
	days := map[int64]choice{}
	for _, p := range photos {
		it := p.it
		if it.ID == omit || it.TakenSrc != "exif" || it.Make == "" || it.MetaTaken != it.Taken {
			continue
		}
		day := time.Unix(it.Taken, 0).UTC().Truncate(24 * time.Hour)
		for _, f := range p.faces {
			b := f.face
			if f.name != name || len(b.Emb) == 0 || len(b.Emb2) == 0 {
				continue
			}
			score := min(float64(b.W)*float64(it.W), float64(b.H)*float64(it.H)) * float64(b.Score)
			prev := days[day.Unix()]
			if score <= 0 || score < prev.score || score == prev.score && it.ID >= prev.id {
				continue
			}
			if cos2(b.Emb2, b.Emb2) < 0 {
				continue
			}
			date := float64(day.Year()) + float64(day.YearDay()-1)/365.25
			days[day.Unix()] = choice{yearSample{b, date}, score, it.ID}
		}
	}
	const limit = 400 // bound quadratic fitting work on the Pi
	var samples []yearSample
	for _, d := range days {
		samples = append(samples, d.yearSample)
	}
	slices.SortFunc(samples, func(a, b yearSample) int { return cmp.Compare(a.date, b.date) })
	if len(samples) > limit {
		for i := range limit {
			samples[i] = samples[i*(len(samples)-1)/(limit-1)]
		}
		samples = samples[:limit]
	}
	return samples
}

// Equal weight for the two normalized face descriptors. A change of model
// dimensions or an invalid vector makes the comparison unusable.
func yearSimilarity(a, b Face) float64 {
	if len(a.Emb) != len(b.Emb) || len(a.Emb) == 0 {
		return math.NaN()
	}
	c := cos2(a.Emb2, b.Emb2)
	if c < -1 {
		return math.NaN()
	}
	return (float64(dot(a.Emb, b.Emb)) + float64(c)) / 2
}

func (m *yearTrend) predict(f Face) int {
	y := m.offset
	for i, s := range m.samples {
		y += m.weights[i] * yearSimilarity(f, s.face)
	}
	if math.IsNaN(y) || y < math.Floor(m.samples[0].date) || y >= math.Floor(m.samples[len(m.samples)-1].date)+1 {
		return 0
	}
	return int(y)
}

func fitYearTrend(photos []*datePhoto, name, omit string) *yearTrend {
	if len(photos) < 40 {
		return nil
	}
	s := yearSamples(photos, name, omit)
	n := len(s)
	if n < 40 {
		return nil
	}

	// Alternate entire years between folds. Compare out-of-sample errors
	// with guessing the training median, including years with many photos.
	var folds [2][]int
	years := 0
	all := make([]int, n)
	for i, x := range s {
		if i == 0 || int(x.date) != int(s[i-1].date) {
			years++
		}
		folds[years%2] = append(folds[years%2], i)
		all[i] = i
	}
	if years < 6 || min(len(folds[0]), len(folds[1])) < 10 {
		return nil
	}
	k := make([][]float64, n)
	for i, x := range s {
		k[i] = make([]float64, n)
		for j := 0; j <= i; j++ {
			v := yearSimilarity(x.face, s[j].face)
			if math.IsNaN(v) {
				return nil
			}
			k[i][j], k[j][i] = v, v
		}
	}
	var errors []int
	var total, baseline int
	for fold, train := range folds {
		w, b := yearRidge(s, k, train)
		for _, i := range folds[1-fold] {
			y := b
			for j, col := range train {
				y += w[j] * k[i][col]
			}
			if math.IsNaN(y) || math.IsInf(y, 0) {
				return nil
			}
			e := int(math.Abs(math.Floor(y) - math.Floor(s[i].date)))
			errors = append(errors, e)
			total += e
			baseline += int(math.Abs(math.Floor(s[train[len(train)/2]].date) - math.Floor(s[i].date)))
		}
	}
	slices.Sort(errors)
	// Report a rough margin even for a short history with small errors.
	spread := max(3, errors[(4*n-1)/5])
	if total >= baseline || spread > 6 {
		return nil
	}
	w, b := yearRidge(s, k, all)
	return &yearTrend{samples: s, weights: w, offset: b, spread: spread}
}

// Dual ridge regression with an unpenalized intercept. Solve
// (H K H + 0.5 I) w = H dates by conjugate gradients, where H subtracts
// the mean. Centering each product keeps the search directions centered.
func yearRidge(s []yearSample, k [][]float64, train []int) ([]float64, float64) {
	n := len(train)
	avg := 0.
	for _, i := range train {
		avg += s[i].date
	}
	avg /= float64(n)
	w, r, p, q := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	rr := 0.
	for j, i := range train {
		r[j] = s[i].date - avg
		p[j] = r[j]
		rr += r[j] * r[j]
	}
	for step := 0; step < 24 && rr > 1e-8; step++ {
		mean := 0.
		for j, i := range train {
			row := k[i]
			v := .5 * p[j]
			for a, col := range train {
				v += row[col] * p[a]
			}
			q[j] = v
			mean += v
		}
		mean /= float64(n)
		den := 0.
		for j := range p {
			q[j] -= mean
			den += q[j] * p[j]
		}
		alpha := rr / den
		next := 0.
		for j := range w {
			w[j] += alpha * p[j]
			r[j] -= alpha * q[j]
			next += r[j] * r[j]
		}
		for j := range p {
			p[j] = r[j] + next/rr*p[j]
		}
		rr = next
	}
	for j, i := range train {
		sum := 0.
		for _, col := range train {
			sum += k[i][col]
		}
		avg -= w[j] * sum / float64(n)
	}
	return w, avg
}
