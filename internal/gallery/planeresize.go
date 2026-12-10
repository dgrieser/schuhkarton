package gallery

import (
	"image"
	"math"
)

// shrinkImage scales img down to w x h. A decoded JPEG (YCbCr or gray) is
// averaged plane by plane, without turning every source pixel into RGBA
// first: on a Raspberry Pi that turning took most of the time of the
// scaling (0.7 s of a 12 MP photo). The result is a YCbCr 4:4:4 (or gray)
// picture, which the JPEG encoder takes as it is. Anything else, and
// growing, goes to areaResize.
func shrinkImage(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	if w <= 0 || h <= 0 || w > b.Dx() || h > b.Dy() {
		return areaResize(img, w, h)
	}
	fx, fy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	switch src := img.(type) {
	case *image.YCbCr:
		sx, sy, ok := chromaStep(src.SubsampleRatio)
		if !ok {
			break
		}
		dst := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
		// luma: the plane starts at src.Rect.Min
		planeShrink(src.Y, src.YStride, src.Rect.Dx(), src.Rect.Dy(),
			float64(b.Min.X-src.Rect.Min.X), float64(b.Min.Y-src.Rect.Min.Y), fx, fy, w, h, dst.Y)
		// chroma: sample i covers luma columns [i*sx, (i+1)*sx), counted from
		// the multiple of sx at or below src.Rect.Min (image.YCbCr.COffset)
		cx0, cy0 := floorDiv(src.Rect.Min.X, sx), floorDiv(src.Rect.Min.Y, sy)
		if src.CStride <= 0 {
			break
		}
		cpw := min(src.CStride, floorDiv(src.Rect.Max.X+sx-1, sx)-cx0)
		// the rows that hold cpw samples (a cut-out part's last row ends
		// there, without the rest of the stride)
		cph := min((len(src.Cb)-cpw)/src.CStride+1, floorDiv(src.Rect.Max.Y+sy-1, sy)-cy0)
		if cpw <= 0 || cph <= 0 || len(src.Cr) < len(src.Cb) {
			break
		}
		ox, oy := float64(b.Min.X)/float64(sx)-float64(cx0), float64(b.Min.Y)/float64(sy)-float64(cy0)
		cfx, cfy := fx/float64(sx), fy/float64(sy)
		planeShrink(src.Cb, src.CStride, cpw, cph, ox, oy, cfx, cfy, w, h, dst.Cb)
		planeShrink(src.Cr, src.CStride, cpw, cph, ox, oy, cfx, cfy, w, h, dst.Cr)
		return dst
	case *image.Gray:
		dst := image.NewGray(image.Rect(0, 0, w, h))
		planeShrink(src.Pix, src.Stride, src.Rect.Dx(), src.Rect.Dy(),
			float64(b.Min.X-src.Rect.Min.X), float64(b.Min.Y-src.Rect.Min.Y), fx, fy, w, h, dst.Pix)
		return dst
	}
	return areaResize(img, w, h)
}

// chromaStep is how many luma pixels one chroma sample covers.
func chromaStep(r image.YCbCrSubsampleRatio) (sx, sy int, ok bool) {
	switch r {
	case image.YCbCrSubsampleRatio444:
		return 1, 1, true
	case image.YCbCrSubsampleRatio422:
		return 2, 1, true
	case image.YCbCrSubsampleRatio420:
		return 2, 2, true
	case image.YCbCrSubsampleRatio440:
		return 1, 2, true
	case image.YCbCrSubsampleRatio411:
		return 4, 1, true
	case image.YCbCrSubsampleRatio410:
		return 4, 2, true
	}
	return 0, 0, false
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// planeShrink averages one 8-bit plane (pw x ph samples) into w x h: target
// pixel (x, y) covers [ox+x*fx, ox+(x+1)*fx) x [oy+y*fy, oy+(y+1)*fy) in
// plane samples, each sample weighted by how much of it lies inside (box
// filter). A footprint smaller than a sample (chroma of a slightly shrunk
// 4:2:0 photo) takes the sample under it. Memory: a few rows of w floats.
func planeShrink(pix []byte, stride, pw, ph int, ox, oy, fx, fy float64, w, h int, dst []byte) {
	if pw <= 0 || ph <= 0 {
		return
	}
	// Shrinking by 2 or more: whole blocks of kx x ky samples are averaged
	// first, in integers (cheap), and only the rest of the factor below 2
	// is weighted. The blocks start at the region's corner, so the result
	// differs from one box filter by at most a fraction of a block.
	kx, ky := max(1, int(fx+1e-9)), max(1, int(fy+1e-9))
	if (kx > 1 || ky > 1) && ox == math.Trunc(ox) && oy == math.Trunc(oy) && ox >= 0 && oy >= 0 {
		x0, y0 := int(ox), int(oy)
		bw, bh := (pw-x0+kx-1)/kx, (ph-y0+ky-1)/ky
		if bw > 0 && bh > 0 {
			blocks := make([]byte, bw*bh)
			blockAverage(pix, stride, x0, y0, pw, ph, kx, ky, blocks, bw, bh)
			planeShrink(blocks, bw, bw, bh, 0, 0, fx/float64(kx), fy/float64(ky), w, h, dst)
			return
		}
	}
	// per target column and row: the samples it covers and their weights,
	// in fixed point (they add up to 1<<hBits, 1<<vBits)
	hs := boxWeights(ox, fx, w, pw, hBits)
	vs := boxWeights(oy, fy, h, ph, vBits)
	n := 0
	for _, t := range hs {
		n = max(n, len(t.w))
	}
	// each source row is filtered once while the target rows using it are
	// made (a few at a time: the factor left here is below 2, or the plane
	// grows)
	cache := [4]struct {
		row int
		v   []int32
	}{}
	for i := range cache {
		cache[i].row, cache[i].v = -1, make([]int32, w)
	}
	filtered := func(r int) []int32 {
		c := &cache[r%len(cache)]
		if c.row == r {
			return c.v
		}
		c.row = r
		row := pix[r*stride : r*stride+pw]
		out := c.v
		if n == 2 {
			for x, t := range hs {
				p := row[t.i : t.i+2]
				out[x] = t.w[0]*int32(p[0]) + t.w[1]*int32(p[1])
			}
			return out
		}
		for x, t := range hs {
			var v int32
			p := row[t.i : int(t.i)+len(t.w)]
			for k, wt := range t.w {
				v += wt * int32(p[k])
			}
			out[x] = v
		}
		return out
	}
	acc := make([]int32, w)
	const half = 1 << (hBits + vBits - 1)
	for y, t := range vs {
		clear(acc)
		for k, wt := range t.w {
			for x, v := range filtered(int(t.i) + k) {
				acc[x] += wt * v
			}
		}
		out := dst[y*w : y*w+w]
		for x, v := range acc {
			out[x] = uint8(min((v+half)>>(hBits+vBits), 255))
		}
	}
}

// The fixed point of the weights: 255<<hBits<<vBits fits an int32.
const hBits, vBits = 14, 8

// taps are the samples a target pixel covers from i on, with their weights.
type taps struct {
	i int32
	w []int32
}

// boxWeights gives, per target pixel along one axis, the samples of
// [o+x*f, o+(x+1)*f) inside [0, n) and how much of each lies inside, scaled
// to add up to 1<<bits. All have the same number of taps (zeros at the end
// as needed, the start moved back at the plane's end), so the inner loops
// can be fixed.
func boxWeights(o, f float64, count, n, bits int) []taps {
	out := make([]taps, count)
	most := 1
	for x := range count {
		lo, hi := o+float64(x)*f, o+float64(x+1)*f
		i0, i1 := clampSpan(lo, hi, n)
		most = max(most, i1-i0)
	}
	most = min(most, n)
	flat := make([]int32, count*most)
	for x := range count {
		lo, hi := o+float64(x)*f, o+float64(x+1)*f
		i0, i1 := clampSpan(lo, hi, n)
		var sum float64
		for i := i0; i < i1; i++ {
			sum += overlap(lo, hi, i)
		}
		start := min(i0, n-most)
		w := flat[x*most : x*most+most : x*most+most]
		one := int32(1) << bits
		var got int32
		big := i0 - start
		for i := i0; i < i1; i++ {
			v := overlap(lo, hi, i)
			if sum == 0 { // the footprint lies outside: the edge sample
				v, sum = 1, 1
			}
			q := int32(v/sum*float64(one) + 0.5)
			w[i-start] = q
			got += q
			if q > w[big] {
				big = i - start
			}
		}
		w[big] += one - got // rounding: the sum is exact
		out[x] = taps{i: int32(start), w: w}
	}
	return out
}

// clampSpan is the samples [i0, i1) that [lo, hi) touches, inside [0, n);
// at least one.
func clampSpan(lo, hi float64, n int) (int, int) {
	i0 := int(math.Floor(lo + 1e-9))
	i1 := int(math.Ceil(hi - 1e-9))
	i0 = min(max(i0, 0), n-1)
	i1 = min(max(i1, i0+1), n)
	return i0, i1
}

// overlap is how much of sample i ([i, i+1)) lies in [lo, hi).
func overlap(lo, hi float64, i int) float64 {
	return max(0, min(hi, float64(i+1))-max(lo, float64(i)))
}

// blockAverage averages the kx x ky blocks of the plane from (x0, y0) into
// bw x bh samples; blocks cut by the plane's edge average what is there.
func blockAverage(pix []byte, stride, x0, y0, pw, ph, kx, ky int, dst []byte, bw, bh int) {
	sums := make([]uint32, bw)
	for by := range bh {
		clear(sums)
		r0 := y0 + by*ky
		r1 := min(r0+ky, ph)
		for r := r0; r < r1; r++ {
			row := pix[r*stride+x0 : r*stride+pw]
			if kx == 2 {
				n := len(row) / 2
				for i := range n {
					sums[i] += uint32(row[2*i]) + uint32(row[2*i+1])
				}
				if len(row)%2 == 1 {
					sums[n] += uint32(row[len(row)-1])
				}
				continue
			}
			full := len(row) / kx
			for i := range full {
				var v uint32
				for _, b := range row[i*kx : i*kx+kx] {
					v += uint32(b)
				}
				sums[i] += v
			}
			for _, b := range row[full*kx:] {
				sums[full] += uint32(b)
			}
		}
		rows := uint32(r1 - r0)
		out := dst[by*bw : by*bw+bw]
		for i := range out {
			cols := uint32(min(kx, pw-x0-i*kx))
			n := rows * cols
			out[i] = uint8((sums[i] + n/2) / n)
		}
	}
}
