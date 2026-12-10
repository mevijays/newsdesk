package media

import (
	"bytes"
	"encoding/binary"
	"image"

	"golang.org/x/image/webp"
)

const (
	webpAlpha = 1 << 4
	webpEXIF  = 1 << 3
	webpXMP   = 1 << 2
)

// inspectWebP keeps only the chunks that affect how the picture looks.
func inspectWebP(b []byte) (*picture, error) {
	size := int64(binary.LittleEndian.Uint32(b[4:])) + 8
	if size < 12 || size > int64(len(b)) {
		return nil, errDamaged
	}
	p := &picture{mime: typeWebP, orientation: 1}
	out := append(make([]byte, 0, size), b[:12]...)
	perPixel := int64(2)
	ok := eachChunk(b[12:size], func(kind string, chunk, body []byte) {
		at := len(out)
		switch kind {
		case "VP8X", "ICCP", "ANIM", "ANMF", "ALPH", "VP8 ", "VP8L":
			out = append(out, chunk...)
		}
		switch kind {
		case "VP8X":
			if len(body) > 0 {
				out[at+8] &^= webpEXIF | webpXMP
			}
		case "ICCP":
			p.icc = body
		case "EXIF":
			p.orientation = exifOrientation(bytes.TrimPrefix(body, []byte("Exif\x00\x00")))
		case "ALPH", "VP8L":
			perPixel = 8
		case "ANMF":
			if !p.animated {
				p.still, p.animated, perPixel = firstFrame(body), true, 8
			}
		}
	})
	if !ok {
		return nil, errDamaged
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	p.data = out
	c, err := webp.DecodeConfig(bytes.NewReader(out))
	if err != nil || p.animated && p.still == nil {
		return nil, errDamaged
	}
	p.width, p.height = c.Width, c.Height
	p.memory = int64(c.Width) * int64(c.Height) * perPixel
	if p.still != nil { // a frame must not be larger than the picture says
		f, err := webp.DecodeConfig(bytes.NewReader(p.still))
		if err != nil || f.Width > c.Width || f.Height > c.Height {
			return nil, errDamaged
		}
	}
	return p, nil
}

func eachChunk(b []byte, visit func(kind string, chunk, body []byte)) bool {
	for len(b) >= 8 {
		n := int64(binary.LittleEndian.Uint32(b[4:]))
		end := 8 + n + n&1
		if 8+n > int64(len(b)) {
			return false
		}
		if end > int64(len(b)) { // the last padding byte is often missing
			b = append(b[:len(b):len(b)], 0)
		}
		visit(string(b[:4]), b[:end], b[8:8+n])
		b = b[end:]
	}
	return true
}

// firstFrame turns the frame of an animation into a picture of its own.
func firstFrame(body []byte) []byte {
	if len(body) < 16 {
		return nil
	}
	var flags byte
	var frames []byte
	ok := eachChunk(body[16:], func(kind string, chunk, _ []byte) {
		switch kind {
		case "ALPH":
			flags = webpAlpha
			frames = append(frames, chunk...)
		case "VP8 ", "VP8L":
			frames = append(frames, chunk...)
		}
	})
	if !ok || frames == nil {
		return nil
	}
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(4+18+len(frames)))
	out = append(out, "WEBPVP8X\x0a\x00\x00\x00"...)
	out = append(out, flags, 0, 0, 0)
	out = append(out, body[6:12]...) // width and height
	return append(out, frames...)
}

// fullRange spreads the colours of a lossy WebP. They use 16 to 235 (and 240),
// while image.YCbCr means 0 to 255, so the picture would look washed out.
func fullRange(img image.Image) {
	var p *image.YCbCr
	switch img := img.(type) {
	case *image.YCbCr:
		p = img
	case *image.NYCbCrA:
		p = &img.YCbCr
	default:
		return
	}
	var luma, chroma [256]uint8
	for i := range 256 {
		luma[i] = clamp(float32(i-16) * 255 / 219)
		chroma[i] = clamp(float32(i-128)*255/224 + 128)
	}
	for i, v := range p.Y {
		p.Y[i] = luma[v]
	}
	for i := range p.Cb {
		p.Cb[i], p.Cr[i] = chroma[p.Cb[i]], chroma[p.Cr[i]]
	}
}
