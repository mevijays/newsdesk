package media

import (
	"image"
	"image/draw"
	"math"
	"runtime"
	"sync"
)

// Pictures are scaled and turned plane by plane, so that a JPEG is never
// expanded to RGB. The library scaler in x/image/draw needs more than 300 MB for
// a 24 megapixel photo; this one needs a few rows.

// plane is a rectangle of samples with n interleaved channels.
type plane struct {
	pix             []uint8
	stride, w, h, n int
}

func (p plane) row(y int) []uint8 { return p.pix[y*p.stride:][:p.w*p.n] }

// planes returns the samples of the three kinds of picture that blank makes, and
// of any other YCbCr picture.
func planes(img image.Image) []plane {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	switch p := img.(type) {
	case *image.YCbCr:
		first, last := p.COffset(b.Min.X, b.Min.Y), p.COffset(b.Max.X-1, b.Max.Y-1)
		cw, ch := (last-first)%p.CStride+1, (last-first)/p.CStride+1
		return []plane{
			{p.Y[p.YOffset(b.Min.X, b.Min.Y):], p.YStride, w, h, 1},
			{p.Cb[first:], p.CStride, cw, ch, 1},
			{p.Cr[first:], p.CStride, cw, ch, 1},
		}
	case *image.Gray:
		return []plane{{p.Pix[p.PixOffset(b.Min.X, b.Min.Y):], p.Stride, w, h, 1}}
	case *image.RGBA:
		return []plane{{p.Pix[p.PixOffset(b.Min.X, b.Min.Y):], p.Stride, w, h, 4}}
	}
	return nil
}

// blank returns an empty picture for the colours of img: 4:2:0 YCbCr, which is
// what the JPEG encoder writes anyway, grey, or RGBA.
func blank(img image.Image, w, h int) image.Image {
	r := image.Rect(0, 0, w, h)
	switch img.(type) {
	case *image.YCbCr:
		return image.NewYCbCr(r, image.YCbCrSubsampleRatio420)
	case *image.Gray:
		return image.NewGray(r)
	}
	return image.NewRGBA(r)
}

// shrink returns img with at most side pixels on its longest side.
func shrink(img image.Image, side int) image.Image {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if long := max(w, h); long > side {
		w, h = max(1, (w*side+long/2)/long), max(1, (h*side+long/2)/long)
	}
	out := blank(img, w, h)
	from, to := planes(img), planes(out)
	if from == nil {
		scale(to[0], img.Bounds().Dx(), img.Bounds().Dy(), func() func(int) []uint8 { return rgbaRows(img) })
		return out
	}
	for i := range to {
		scale(to[i], from[i].w, from[i].h, func() func(int) []uint8 { return from[i].row })
	}
	return out
}

// rgbaRows converts one row at a time.
func rgbaRows(img image.Image) func(y int) []uint8 {
	b := img.Bounds()
	line := image.NewRGBA(image.Rect(0, 0, b.Dx(), 1))
	return func(y int) []uint8 {
		draw.Draw(line, line.Rect, img, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		return line.Pix
	}
}

// span holds the source samples that make up one result sample.
type span struct {
	from    int
	weights []float32
}

// spans is the Catmull-Rom filter, widened when shrinking.
func spans(dst, src int) []span {
	ratio := float64(src) / float64(dst)
	widen := max(ratio, 1)
	out := make([]span, dst)
	for i := range out {
		centre := (float64(i)+0.5)*ratio - 0.5
		from, to := max(0, int(math.Ceil(centre-2*widen))), min(src-1, int(math.Floor(centre+2*widen)))
		weights, sum := make([]float32, to-from+1), float32(0)
		for j := range weights {
			x := math.Abs(float64(from+j)-centre) / widen
			if x < 1 {
				weights[j] = float32((1.5*x-2.5)*x*x + 1)
			} else {
				weights[j] = float32(((-0.5*x+2.5)*x-4)*x + 2)
			}
			sum += weights[j]
		}
		for j := range weights {
			weights[j] /= sum
		}
		out[i] = span{from, weights}
	}
	return out
}

// scale fills dst from a source of sw by sh samples. Each goroutine gets its own
// row reader from rows.
func scale(dst plane, sw, sh int, rows func() func(y int) []uint8) {
	xs, ys := spans(dst.w, sw), spans(dst.h, sh)
	bands := min(runtime.GOMAXPROCS(0), 8, dst.h/64+1)
	var wg sync.WaitGroup
	for b := range bands {
		wg.Go(func() { scaleBand(dst, xs, ys, b*dst.h/bands, (b+1)*dst.h/bands, rows()) })
	}
	wg.Wait()
}

func scaleBand(dst plane, xs, ys []span, first, end int, row func(y int) []uint8) {
	line := make([]float32, dst.w*dst.n)
	var sums, spare [][]float32 // sums are the unfinished result rows first, first+1, ...
	last := ys[end-1]
	for y := ys[first].from; y < last.from+len(last.weights); y++ {
		scaleRow(line, row(y), xs, dst.n)
		for next := first + len(sums); next < end && ys[next].from <= y; next++ {
			if len(spare) == 0 {
				spare = append(spare, make([]float32, len(line)))
			}
			sum := spare[len(spare)-1]
			spare = spare[:len(spare)-1]
			clear(sum)
			sums = append(sums, sum)
		}
		for i, sum := range sums {
			s := ys[first+i]
			if k := y - s.from; k < len(s.weights) {
				weight := s.weights[k]
				for x, v := range line {
					sum[x] += v * weight
				}
			}
		}
		for len(sums) > 0 && y >= ys[first].from+len(ys[first].weights)-1 {
			finish(dst.row(first), sums[0], dst.n)
			spare = append(spare, sums[0])
			sums = sums[1:]
			first++
		}
	}
}

func scaleRow(out []float32, in []uint8, xs []span, n int) {
	if n == 1 {
		for x, s := range xs {
			var sum float32
			for k, v := range in[s.from:][:len(s.weights)] {
				sum += float32(v) * s.weights[k]
			}
			out[x] = sum
		}
		return
	}
	for x, s := range xs {
		var r, g, b, a float32
		part := in[4*s.from:][:4*len(s.weights)]
		for k, weight := range s.weights {
			px := part[4*k:][:4]
			r += float32(px[0]) * weight
			g += float32(px[1]) * weight
			b += float32(px[2]) * weight
			a += float32(px[3]) * weight
		}
		o := out[4*x:][:4]
		o[0], o[1], o[2], o[3] = r, g, b, a
	}
}

func finish(out []uint8, sum []float32, n int) {
	for x, v := range sum {
		out[x] = clamp(v)
	}
	if n == 4 { // colours are multiplied by alpha, so they cannot exceed it
		for x := 0; x < len(out); x += 4 {
			a := out[x+3]
			out[x], out[x+1], out[x+2] = min(out[x], a), min(out[x+1], a), min(out[x+2], a)
		}
	}
}

func clamp(v float32) uint8 { return uint8(max(0, min(255, v+0.5))) }

// turn applies an EXIF orientation to a picture made by shrink.
func turn(img image.Image, orientation int) image.Image {
	if orientation <= 1 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if orientation >= 5 {
		w, h = h, w
	}
	out := blank(img, w, h)
	from, to := planes(img), planes(out)
	for i := range to {
		turnPlane(to[i], from[i], orientation)
	}
	return out
}

func turnPlane(dst, src plane, orientation int) {
	for y := range dst.h {
		out := dst.row(y)
		for x := range dst.w {
			sx, sy := x, y
			if orientation >= 5 {
				sx, sy = y, x
			}
			switch orientation {
			case 2, 3, 7, 8:
				sx = src.w - 1 - sx
			}
			switch orientation {
			case 3, 4, 6, 7:
				sy = src.h - 1 - sy
			}
			copy(out[x*dst.n:][:dst.n], src.pix[sy*src.stride+sx*src.n:])
		}
	}
}

func opaque(img image.Image) bool {
	o, ok := img.(interface{ Opaque() bool })
	return ok && o.Opaque()
}
