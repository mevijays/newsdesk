package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"io"
)

const (
	pngSignature = "\x89PNG\r\n\x1a\n"
	pngHeaderEnd = 8 + 25 // signature and IHDR
)

// inspectPNG keeps only the chunks that affect how the picture looks.
func inspectPNG(b []byte) (*picture, error) {
	p := &picture{mime: typePNG, orientation: 1}
	out := append(make([]byte, 0, len(b)), pngSignature...)
	for i := 8; i+12 <= len(b); {
		n := int64(binary.BigEndian.Uint32(b[i:]))
		end := int64(i) + 12 + n
		if end > int64(len(b)) {
			return nil, errDamaged
		}
		body := b[i+8 : end-4]
		kind := string(b[i+4 : i+8])
		if (i == 8) != (kind == "IHDR") {
			return nil, errDamaged
		}
		switch kind {
		case "IHDR":
			if n != 13 {
				return nil, errDamaged
			}
			w, h := int64(binary.BigEndian.Uint32(body)), int64(binary.BigEndian.Uint32(body[4:]))
			if w == 0 || h == 0 || w > 1<<24 || h > 1<<24 {
				return nil, errDamaged
			}
			p.width, p.height = int(w), int(h)
			bytesPerPixel := map[byte]int64{0: 1, 3: 1}[body[9]]
			if bytesPerPixel == 0 || body[8] == 16 {
				bytesPerPixel = 4 * max(1, int64(body[8])/8)
			}
			if body[12] != 0 { // interlaced: decoded in parts first
				bytesPerPixel *= 2
			}
			p.memory = w * h * bytesPerPixel
		case "iCCP":
			p.icc = pngProfile(body)
		case "acTL":
			p.animated = true
		case "eXIf":
			p.orientation = exifOrientation(body)
		}
		switch kind {
		case "IHDR", "PLTE", "IDAT", "IEND", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "cICP", "mDCV", "cLLI", "sBIT", "bKGD", "pHYs", "acTL", "fcTL", "fdAT":
			out = append(out, b[i:end]...)
		}
		if kind == "IEND" {
			p.data = out
			return p, nil
		}
		i = int(end)
	}
	return nil, errDamaged
}

func pngProfile(body []byte) []byte {
	_, rest, ok := bytes.Cut(body, []byte{0})
	if !ok || len(rest) < 2 {
		return nil
	}
	z, err := zlib.NewReader(bytes.NewReader(rest[1:]))
	if err != nil {
		return nil
	}
	icc, err := io.ReadAll(io.LimitReader(z, 1<<20+1))
	if err != nil {
		return nil
	}
	return icc
}

func encodePNG(img image.Image, icc []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil || !usable(icc, img) {
		return b.Bytes(), err
	}
	chunk := bytes.NewBufferString("iCCPicc\x00\x00")
	z := zlib.NewWriter(chunk)
	z.Write(icc) // a bytes.Buffer does not fail
	z.Close()
	out := append(make([]byte, 0, b.Len()+chunk.Len()+8), b.Bytes()[:pngHeaderEnd]...)
	out = binary.BigEndian.AppendUint32(out, uint32(chunk.Len()-4))
	out = append(out, chunk.Bytes()...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk.Bytes()))
	return append(out, b.Bytes()[pngHeaderEnd:]...), nil
}
