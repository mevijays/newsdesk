package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"

	"golang.org/x/image/webp"
)

// Types of the pictures this package knows, always found by content.
const (
	typeJPEG = "image/jpeg"
	typePNG  = "image/png"
	typeGIF  = "image/gif"
	typeWebP = "image/webp"
)

// maxMemory bounds what decoding one picture may take. It admits a 200 megapixel
// phone photo, but not a small file that unfolds to gigabytes.
const maxMemory = 512 << 20

// Problem is a refusal explained for the user.
type Problem struct {
	Message  string
	TooLarge bool
}

func (p *Problem) Error() string { return p.Message }

var (
	errDamaged = &Problem{Message: "This picture is damaged or incomplete. Open it in another program, save it again as JPEG or PNG, and add that file."}
	errUnknown = &Problem{Message: "This is not a picture NewsDesk can use. Save it as JPEG, PNG, GIF or WebP and add that file."}
	errHEIC    = &Problem{Message: "HEIC photos do not work on websites. On a Mac, open the photo in Preview and choose File, Export, JPEG. " +
		"On Windows, open it in Photos and choose Save as, JPEG. To let an iPhone take JPEG photos, choose Settings, Camera, Formats, Most Compatible."}
	errAVIF = &Problem{Message: "NewsDesk cannot use AVIF pictures. Open it in a browser or picture program, save it as JPEG or PNG, and add that file."}
)

// picture is a file that has been looked at but not decoded.
type picture struct {
	mime          string
	data          []byte // without metadata, except for animated GIFs
	width, height int    // before turning
	orientation   int    // EXIF value, 1 to 8
	icc           []byte // colour profile
	animated      bool
	still         []byte // first frame of an animated WebP
	memory        int64  // needed to decode
}

func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return typeJPEG
	case bytes.HasPrefix(b, []byte(pngSignature)):
		return typePNG
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return typeGIF
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return typeWebP
	}
	return ""
}

// inspect recognises a picture, separates it from its metadata and refuses what
// would take too much memory to decode.
func inspect(b []byte) (p *picture, err error) {
	switch sniff(b) {
	case typeJPEG:
		p, err = inspectJPEG(b)
	case typePNG:
		p, err = inspectPNG(b)
	case typeGIF:
		p, err = inspectGIF(b)
	case typeWebP:
		p, err = inspectWebP(b)
	default:
		return nil, unknown(b)
	}
	if err != nil {
		return nil, err
	}
	if p.width <= 0 || p.height <= 0 {
		return nil, errDamaged
	}
	if p.memory > maxMemory {
		return nil, &Problem{TooLarge: true, Message: fmt.Sprintf("This picture is too large: %d × %d pixels. Make it smaller in a picture program and add it again.", p.width, p.height)}
	}
	return p, nil
}

func unknown(b []byte) error {
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		brands := b[8:min(len(b), 64, max(12, int(binary.BigEndian.Uint32(b))))]
		for brand := range slices.Chunk(brands, 4) {
			switch string(brand) {
			case "avif", "avis":
				return errAVIF
			case "heic", "heix", "heim", "heis", "hevc", "hevx":
				return errHEIC
			}
		}
		if string(brands[:4]) == "mif1" {
			return errHEIC
		}
	}
	return errUnknown
}

// decode returns the first frame, not turned yet.
func (p *picture) decode() (img image.Image, err error) {
	switch p.mime {
	case typeJPEG:
		img, err = jpeg.Decode(bytes.NewReader(p.data))
	case typePNG:
		img, err = png.Decode(bytes.NewReader(p.data))
	case typeGIF:
		img, err = p.decodeGIF()
	case typeWebP:
		data := p.data
		if p.still != nil {
			data = p.still
		}
		img, err = webp.Decode(bytes.NewReader(data))
		fullRange(img)
	}
	var unsupported jpeg.UnsupportedError
	if errors.As(err, &unsupported) {
		return nil, &Problem{Message: "This is an unusual kind of JPEG. Open it in another program, save it again as a normal JPEG, and add that file."}
	}
	if err != nil {
		return nil, errDamaged
	}
	return img, nil
}

// inspectGIF counts the frames without decoding them.
func inspectGIF(b []byte) (*picture, error) {
	if len(b) < 13 {
		return nil, errDamaged
	}
	p := &picture{mime: typeGIF, data: b, orientation: 1,
		width: int(binary.LittleEndian.Uint16(b[6:])), height: int(binary.LittleEndian.Uint16(b[8:]))}
	p.memory = int64(p.width) * int64(p.height) * 5 // indexes and the RGBA canvas
	colours := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (1 + flags&7)
	}
	frames := 0
	for i := 13 + colours(b[10]); i < len(b); {
		switch b[i] {
		case 0x3b: // end
			p.animated = frames > 1
			if frames == 0 {
				return nil, errDamaged
			}
			return p, nil
		case 0x21: // extension
			i += 2
		case 0x2c: // frame
			if i+10 > len(b) {
				return nil, errDamaged
			}
			frames++
			i += 11 + colours(b[i+9])
		default:
			return nil, errDamaged
		}
		for i < len(b) && b[i] != 0 {
			i += 1 + int(b[i])
		}
		i++
	}
	return nil, errDamaged
}

func (p *picture) decodeGIF() (image.Image, error) {
	frame, err := gif.Decode(bytes.NewReader(p.data))
	if err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, p.width, p.height))
	draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Src)
	return canvas, nil
}

// cleanGIF writes a GIF with one frame again, which leaves comments and XMP behind.
func cleanGIF(b []byte) ([]byte, error) {
	g, err := gif.DecodeAll(bytes.NewReader(b))
	if err != nil {
		return nil, errDamaged
	}
	var out bytes.Buffer
	err = gif.EncodeAll(&out, g)
	return out.Bytes(), err
}

// exifOrientation reads tag 0x0112 of a TIFF structure. Anything odd means upright.
func exifOrientation(b []byte) int {
	var order binary.ByteOrder = binary.LittleEndian
	switch {
	case len(b) < 8:
		return 1
	case string(b[:2]) == "MM":
		order = binary.BigEndian
	case string(b[:2]) != "II":
		return 1
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	entries := b[at+2:]
	for range order.Uint16(b[at:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}
