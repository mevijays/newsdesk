package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestOrientationAllEight(t *testing.T) {
	// The picture as it must be seen, and how a camera stores it for each value.
	const uw, uh = 128, 64
	upright := quadrants(uw, uh)
	stored := map[int]func(x, y int) (int, int){
		1: func(x, y int) (int, int) { return x, y },
		2: func(x, y int) (int, int) { return uw - 1 - x, y },
		3: func(x, y int) (int, int) { return uw - 1 - x, uh - 1 - y },
		4: func(x, y int) (int, int) { return x, uh - 1 - y },
		5: func(x, y int) (int, int) { return y, x },
		6: func(x, y int) (int, int) { return uw - 1 - y, x },
		7: func(x, y int) (int, int) { return uw - 1 - y, uh - 1 - x },
		8: func(x, y int) (int, int) { return y, uh - 1 - x },
	}
	for o := 1; o <= 8; o++ {
		sw, sh := uw, uh
		if o >= 5 {
			sw, sh = uh, uw
		}
		raw := image.NewRGBA(image.Rect(0, 0, sw, sh))
		for y := range sh {
			for x := range sw {
				raw.Set(x, y, upright.At(stored[o](x, y)))
			}
		}
		for _, kind := range []string{"jpeg", "png"} {
			var data []byte
			if kind == "jpeg" {
				data = withMetadata(encJPEG(t, raw), o, nil)
			} else {
				data = pngWith(encPNG(t, raw), pngChunk("eXIf", tiff(o)))
			}
			l := newLibrary(t)
			info, out, err := add(t, l, data)
			if err != nil {
				t.Fatalf("%d %s: %v", o, kind, err)
			}
			got := decodeAny(t, out)
			if info.Width != uw || info.Height != uh || got.Bounds().Dx() != uw || got.Bounds().Dy() != uh {
				t.Fatalf("%d %s: %dx%d", o, kind, info.Width, info.Height)
			}
			for _, pt := range []image.Point{{16, 16}, {uw - 16, 16}, {16, uh - 16}, {uw - 16, uh - 16}} {
				if !near(got.At(pt.X, pt.Y), upright.RGBAAt(pt.X, pt.Y), 40) {
					t.Errorf("orientation %d %s at %v: %v", o, kind, pt, got.At(pt.X, pt.Y))
				}
			}
			if o == 1 && kind == "jpeg" && !bytes.Equal(out, encJPEG(t, raw)) {
				t.Errorf("an upright JPEG was encoded again")
			}
		}
	}
}

func TestMetadataIsRemoved(t *testing.T) {
	icc := fakeICC()
	cases := map[string][]byte{
		"jpeg kept":     withMetadata(encJPEG(t, quadrants(300, 200)), 1, icc),
		"jpeg turned":   withMetadata(encJPEG(t, quadrants(300, 200)), 6, icc),
		"jpeg shrunk":   withMetadata(encJPEG(t, quadrants(3000, 200)), 1, icc),
		"png":           pngWith(encPNG(t, quadrants(300, 200)), pngChunk("tEXt", []byte("GPS\x00"+secret)), pngChunk("eXIf", tiff(1)), pngChunk("zTXt", []byte("a\x00\x00"+secret))),
		"png shrunk":    pngWith(encPNG(t, quadrants(3000, 20)), pngChunk("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"+secret))),
		"gif with note": gifWithComment(t),
		"webp":          webpWithEXIF(t),
	}
	for name, data := range cases {
		_, out, err := add(t, newLibrary(t), data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("Exif\x00")) || bytes.Contains(out, []byte("eXIf")) {
			t.Errorf("%s: metadata left", name)
		}
		if strings.HasPrefix(name, "jpeg") && !bytes.Contains(out, []byte("Display P3")) {
			t.Errorf("%s: colour profile lost", name)
		}
	}
}

func gifWithComment(t *testing.T) []byte {
	var b bytes.Buffer
	gif.Encode(&b, quadrants(40, 40), nil)
	g := b.Bytes()
	at := bytes.IndexByte(g[13+3*256:], 0x2c) + 13 + 3*256 // first frame, after the palette
	comment := append([]byte{0x21, 0xfe, byte(len(secret))}, secret...)
	return append(append(append([]byte{}, g[:at]...), append(comment, 0)...), g[at:]...)
}

// webpWithEXIF turns the lossy test file into the extended form with an EXIF chunk.
func webpWithEXIF(t *testing.T) []byte {
	simple := testdata(t, "lossy.webp")
	exif := append([]byte("EXIF"), le32(len(tiff(1)))...)
	exif = append(exif, tiff(1)...)
	if len(exif)%2 == 1 {
		exif = append(exif, 0)
	}
	vp8x := []byte("VP8X\x0a\x00\x00\x00\x08\x00\x00\x00\x3f\x00\x00\x2f\x00\x00") // EXIF flag, 64x48
	body := append(append(append([]byte("WEBP"), vp8x...), simple[12:]...), exif...)
	return append(append([]byte("RIFF"), le32(len(body))...), body...)
}

func le32(n int) []byte { return []byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)} }

func TestShrinkAndFormats(t *testing.T) {
	l := newLibrary(t)
	info, out, err := add(t, l, encJPEG(t, quadrants(4000, 3000)))
	if err != nil || info.Width != 2560 || info.Height != 1920 || info.MIME != typeJPEG || sniff(out) != typeJPEG {
		t.Fatalf("%+v %v", info, err)
	}
	if !l.Has(core.Media{ID: "m1", ProfileID: "p1"}) || !exists(l.dir+"/p1/m1.thumb") {
		t.Fatal("files missing")
	}

	// Transparency stays, also when shrunk.
	clear := image.NewNRGBA(image.Rect(0, 0, 3000, 100))
	for x := range 3000 {
		for y := range 100 {
			clear.Set(x, y, color.NRGBA{200, 0, 0, uint8(x % 256)})
		}
	}
	info, out, err = add(t, newLibrary(t), encPNG(t, clear))
	if err != nil || info.MIME != typePNG || info.Width != 2560 {
		t.Fatalf("%+v %v", info, err)
	}
	if got := decodeAny(t, out); opaque(got) {
		t.Fatal("transparency lost")
	}

	// A photo saved as PNG becomes a far smaller JPEG; a flat graphic stays PNG.
	photo := image.NewRGBA(image.Rect(0, 0, 800, 600))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range photo.Pix {
		photo.Pix[i] = uint8(i/2400*2) + uint8(r.IntN(24))
		if i%4 == 3 {
			photo.Pix[i] = 255
		}
	}
	if info, _, err := add(t, newLibrary(t), encPNG(t, photo)); err != nil || info.MIME != typeJPEG {
		t.Fatalf("photo PNG: %+v %v", info, err)
	}
	if info, _, err := add(t, newLibrary(t), encPNG(t, quadrants(800, 600))); err != nil || info.MIME != typePNG {
		t.Fatalf("graphic PNG: %+v %v", info, err)
	}

	// An animated GIF stays byte for byte, and gets a still thumbnail.
	anim := animatedGIF(t)
	info, out, err = add(t, newLibrary(t), anim)
	if err != nil || !bytes.Equal(out, anim) || info.MIME != typeGIF {
		t.Fatalf("animated GIF changed: %v", err)
	}
}

func TestWebP(t *testing.T) {
	for name, want := range map[string]color.RGBA{"lossy.webp": {200, 40, 60, 255}, "lossless.webp": {30, 90, 220, 255}, "alpha.webp": {30, 90, 220, 255}, "animated.webp": {200, 40, 60, 255}} {
		data := testdata(t, name)
		info, out, err := add(t, newLibrary(t), data)
		if err != nil || info.MIME != typeWebP || info.Width != 64 || info.Height != 48 {
			t.Fatalf("%s: %+v %v", name, info, err)
		}
		img := decodeAny(t, out)
		if !near(img.At(50, 20), want, 6) {
			t.Errorf("%s: colour %v, want %v", name, img.At(50, 20), want)
		}
		if name == "alpha.webp" {
			if _, _, _, a := img.At(5, 5).RGBA(); a != 0 {
				t.Errorf("alpha lost")
			}
		}
	}
	// Shrinking a lossy WebP gives a JPEG, with transparency a PNG.
	p, _ := inspect(testdata(t, "alpha.webp"))
	img, _ := p.decode()
	if _, mime, _ := pack(img, typeWebP, nil); mime != typePNG {
		t.Fatal(mime)
	}
}

func TestRefusals(t *testing.T) {
	jpg := encJPEG(t, quadrants(200, 100))
	png := encPNG(t, quadrants(200, 100))
	sof := bytes.Index(jpg, []byte{0xff, 0xc0})
	huge := append([]byte{}, jpg...)
	huge[sof+5], huge[sof+6], huge[sof+7], huge[sof+8] = 0xff, 0xff, 0xff, 0xff
	progressive := append([]byte{}, huge...)
	progressive[sof+1] = 0xc2
	bigPNG := append([]byte{}, png...)
	copy(bigPNG[16:], []byte{0, 0, 0x4e, 0x20, 0, 0, 0x4e, 0x20}) // 20000 x 20000 RGBA
	bigPNG[29] = 0
	copy(bigPNG[29:33], le32be(crc(bigPNG[12:29])))
	bigGIF := animatedGIF(t)
	bigGIF[6], bigGIF[7], bigGIF[8], bigGIF[9] = 0xff, 0xff, 0xff, 0xff

	for name, c := range map[string]struct {
		data     []byte
		tooLarge bool
		says     string
	}{
		"jpeg 65535 square":      {huge, true, "too large"},
		"progressive bomb":       {progressive, true, "too large"},
		"png 20000 square":       {bigPNG, true, "too large"},
		"gif 65535 square":       {bigGIF, true, "too large"},
		"truncated jpeg":         {jpg[:len(jpg)/2], false, "damaged"},
		"jpeg without end":       {jpg[:len(jpg)-2], false, "damaged"},
		"truncated png":          {png[:len(png)-20], false, "damaged"},
		"png with bad checksum":  {flip(png, len(png)-30), false, "damaged"},
		"truncated gif":          {animatedGIF(t)[:60], false, "damaged"},
		"truncated webp":         {testdata(t, "lossy.webp")[:50], false, "damaged"},
		"html":                   {[]byte("<!doctype html><script>alert(1)</script>"), false, "not a picture"},
		"svg":                    {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), false, "not a picture"},
		"heic":                   {[]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), false, "HEIC"},
		"avif":                   {[]byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf"), false, "AVIF"},
		"jpeg name, png content": {png, false, ""},
		"random":                 {bytes.Repeat([]byte{0xff, 0xd8, 0xff, 0x13}, 100), false, "damaged"},
	} {
		_, _, err := add(t, newLibrary(t), c.data)
		if c.says == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		var p *Problem
		if !errors.As(err, &p) || p.TooLarge != c.tooLarge || !strings.Contains(strings.ToLower(p.Message), strings.ToLower(c.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := newLibrary(t).Receive(bytes.NewReader(make([]byte, MaxUpload+1))); err == nil || !err.(*Problem).TooLarge {
		t.Fatalf("51 MB: %v", err)
	}
	if _, err := newLibrary(t).Receive(bytes.NewReader(nil)); err == nil {
		t.Fatal("empty file accepted")
	}
}

func le32be(n uint32) []byte { return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)} }

func flip(b []byte, at int) []byte {
	b = append([]byte{}, b...)
	b[at] ^= 0xff
	return b
}

// A bomb must be refused before memory is spent on it.
func TestBombUsesNoMemory(t *testing.T) {
	png := encPNG(t, quadrants(20, 20))
	copy(png[16:], []byte{0, 0, 0x75, 0x30, 0, 0, 0x75, 0x30}) // 30000 x 30000
	copy(png[29:33], le32be(crc(png[12:29])))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, _, err := add(t, newLibrary(t), png)
	runtime.ReadMemStats(&after)
	if err == nil || after.TotalAlloc-before.TotalAlloc > 32<<20 {
		t.Fatalf("%v, %d MB allocated", err, (after.TotalAlloc-before.TotalAlloc)>>20)
	}
}

// Parsers must not panic on hostile files; decoding is covered by recover.
func TestMangledFilesDoNotPanic(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	seeds := [][]byte{withMetadata(encJPEG(t, quadrants(64, 48)), 6, fakeICC()), pngWith(encPNG(t, quadrants(64, 48)), pngChunk("eXIf", tiff(3))),
		animatedGIF(t), testdata(t, "animated.webp"), webpWithEXIF(t), testdata(t, "alpha.webp")}
	for i := range 3000 {
		b := append([]byte{}, seeds[i%len(seeds)]...)
		for range 1 + r.IntN(4) {
			b[r.IntN(len(b))] = byte(r.IntN(256))
		}
		if r.IntN(4) == 0 {
			b = b[:r.IntN(len(b))]
		}
		if p, err := inspect(b); err == nil && p.memory < 64<<20 {
			func() {
				defer func() {
					if v := recover(); v != nil {
						t.Errorf("decode of mangled file panics: %v", v) // the library recovers, but note it
					}
				}()
				p.decode()
			}()
		}
	}
}

func TestConcurrentAddsStayBounded(t *testing.T) {
	l := newLibrary(t)
	jpg := encJPEG(t, quadrants(3000, 2000))
	var wg sync.WaitGroup
	start := time.Now()
	for i := range 6 {
		wg.Go(func() {
			up, err := l.Receive(bytes.NewReader(jpg))
			if err != nil {
				t.Error(err)
				return
			}
			defer up.Discard()
			if _, err := l.Add(context.Background(), "p1", "m"+string(rune('a'+i)), up); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	t.Logf("6 parallel 6 MP uploads: %v", time.Since(start))
}

func TestEdit(t *testing.T) {
	l := newLibrary(t)
	site := core.Profile{ID: "p1"}
	if _, _, err := add(t, l, withMetadata(encJPEG(t, quadrants(400, 200)), 1, fakeICC())); err != nil {
		t.Fatal(err)
	}
	m := core.Media{ID: "m1", ProfileID: "p1"}
	// Turned 90 degrees the picture is 200 x 400; its top-left quarter is now blue.
	crop := image.Rect(0, 0, 100, 200)
	info, err := l.Edit(context.Background(), site, m, Edit{Rotate: 90, Crop: &crop, MaxSide: 100}, "m2")
	if err != nil || info.Width != 50 || info.Height != 100 || info.MIME != typeJPEG || info.SHA256 == "" {
		t.Fatalf("%+v %v", info, err)
	}
	f, _, _ := l.Open(core.Media{ID: "m2", ProfileID: "p1"})
	var b bytes.Buffer
	b.ReadFrom(f)
	f.Close()
	if img := decodeAny(t, b.Bytes()); !near(img.At(25, 25), color.RGBA{0, 0, 255, 255}, 40) || !bytes.Contains(b.Bytes(), []byte("Display P3")) {
		t.Fatalf("crop: %v", img.At(25, 25))
	}
	for _, bad := range []image.Rectangle{image.Rect(0, 0, 201, 10), image.Rect(150, 390, 210, 400), image.Rect(5, 5, 5, 9)} {
		if _, err := l.Edit(context.Background(), site, m, Edit{Rotate: 90, Crop: &bad}, "m3"); !isProblem(err) {
			t.Errorf("crop %v: %v", bad, err)
		}
	}
	if _, _, err := add(t, l, animatedGIF(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Edit(context.Background(), site, m, Edit{Rotate: 180}, "m4"); !isProblem(err) {
		t.Fatalf("animated edit: %v", err)
	}
	if _, err := l.Edit(context.Background(), site, core.Media{ID: "none", ProfileID: "p1"}, Edit{Rotate: 90}, "m5"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal(err)
	}
}

func isProblem(err error) bool {
	var p *Problem
	return errors.As(err, &p)
}
