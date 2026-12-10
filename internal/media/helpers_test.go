package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"newsdesk/internal/core"
)

// Test pictures are made here; only WebP files come from testdata (made with cwebp).

const secret = "NEWSDESK-SECRET-28.6139N-77.2090E"

func newLibrary(t *testing.T) *Library {
	t.Helper()
	l, err := Open(filepath.Join(t.TempDir(), "media"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// quadrants is red, green / blue, white.
func quadrants(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}}[2*(2*y/h)+2*x/w]
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encJPEG(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encPNG(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tiff is an EXIF block with an orientation and a GPS directory holding secret.
func tiff(orientation int) []byte {
	b := []byte("MM\x00\x2a\x00\x00\x00\x08")
	b = binary.BigEndian.AppendUint16(b, 2)
	b = append(b, 0x01, 0x12, 0, 3, 0, 0, 0, 1)
	b = binary.BigEndian.AppendUint16(b, uint16(orientation))
	b = append(b, 0, 0)
	gpsAt := uint32(len(b) + 12 + 4)
	b = append(b, 0x88, 0x25, 0, 4, 0, 0, 0, 1)
	b = binary.BigEndian.AppendUint32(b, gpsAt)
	b = append(b, 0, 0, 0, 0)
	b = binary.BigEndian.AppendUint16(b, 1)
	b = append(b, 0, 2, 0, 2, 0, 0, 0, byte(len(secret)))
	b = binary.BigEndian.AppendUint32(b, gpsAt+18)
	b = append(b, 0, 0, 0, 0)
	return append(b, secret...)
}

func segment(marker byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2)), body...)
}

// withMetadata adds EXIF, XMP, a comment and an ICC profile after SOI, and a
// second "photo" after EOI, all of which carry secret except the profile.
func withMetadata(jpg []byte, orientation int, icc []byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	out = append(out, segment(0xe1, append([]byte("Exif\x00\x00"), tiff(orientation)...))...)
	out = append(out, segment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00<x>"+secret+"</x>"))...)
	out = append(out, segment(0xfe, []byte(secret))...)
	if icc != nil {
		out = append(out, segment(0xe2, append([]byte(iccHeader+"\x01\x01"), icc...))...)
	}
	out = append(out, jpg[2:]...)
	return append(out, []byte(secret)...)
}

// fakeICC is a display RGB profile header, as phones write for Display P3.
func fakeICC() []byte {
	icc := make([]byte, 200)
	binary.BigEndian.PutUint32(icc, 200)
	copy(icc[12:], "mntrRGB XYZ ")
	copy(icc[36:], "acsp")
	copy(icc[100:], "Display P3")
	return icc
}

func pngChunk(kind string, body []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	b = append(append(b, kind...), body...)
	return binary.BigEndian.AppendUint32(b, crc(append([]byte(kind), body...)))
}

// pngWith adds chunks after IHDR.
func pngWith(p []byte, chunks ...[]byte) []byte {
	out := append([]byte{}, p[:pngHeaderEnd]...)
	for _, c := range chunks {
		out = append(out, c...)
	}
	return append(out, p[pngHeaderEnd:]...)
}

func animatedGIF(t testing.TB) []byte {
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{}}
	var frames []*image.Paletted
	for i := range 3 {
		f := image.NewPaletted(image.Rect(0, 0, 40, 30), pal)
		for j := range f.Pix {
			f.Pix[j] = uint8((i + j) % 3)
		}
		frames = append(frames, f)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: frames, Delay: []int{10, 10, 10}}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testdata(t testing.TB, name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// add stores data as media "m1" of profile "p1" and returns what was kept.
func add(t *testing.T, l *Library, data []byte) (Info, []byte, error) {
	t.Helper()
	up, err := l.Receive(bytes.NewReader(data))
	if err != nil {
		return Info{}, nil, err
	}
	defer up.Discard()
	info, err := l.Add(context.Background(), "p1", "m1", up)
	if err != nil {
		return info, nil, err
	}
	f, _, err := l.Open(core.Media{ID: "m1", ProfileID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b bytes.Buffer
	b.ReadFrom(f)
	return info, b.Bytes(), nil
}

func decodeAny(t *testing.T, b []byte) image.Image {
	t.Helper()
	p, err := inspect(b)
	if err != nil {
		t.Fatal(err)
	}
	img, err := p.decode()
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func near(c color.Color, want color.RGBA, tolerance int) bool {
	r, g, b, _ := c.RGBA()
	d := func(a uint32, b uint8) bool { return abs(int(a>>8)-int(b)) <= tolerance }
	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

func abs(n int) int { return max(n, -n) }
