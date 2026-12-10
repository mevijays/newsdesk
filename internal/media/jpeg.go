package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
)

const (
	iccHeader = "ICC_PROFILE\x00"
	// Each scan of a progressive JPEG costs a pass over the whole picture. Real
	// files have about ten.
	maxScans = 100
)

// inspectJPEG keeps only the segments needed to show the picture: everything
// else, and whatever follows its end, can hold a location, a name, a preview or
// a second photo.
func inspectJPEG(b []byte) (*picture, error) {
	p := &picture{mime: typeJPEG, orientation: 1}
	out := make([]byte, 0, len(b))
	out = append(out, b[:2]...)
	scans, seenEXIF := 0, false
	for i := 2; i+4 <= len(b) || (i+2 <= len(b) && b[i+1] == 0xd9); {
		marker := b[i+1]
		switch {
		case b[i] != 0xff || marker == 0xff: // padding, or junk that decoders skip
			i++
			continue
		case marker == 0 || marker >= 0xd0 && marker <= 0xd7:
			i += 2
			continue
		case marker == 0xd9:
			if scans == 0 {
				return nil, errDamaged
			}
			p.data = append(out, 0xff, 0xd9)
			return p, nil
		}
		end := i + 2 + int(binary.BigEndian.Uint16(b[i+2:]))
		if end < i+4 || end > len(b) {
			return nil, errDamaged
		}
		body := b[i+4 : end]
		switch {
		case marker == 0xda:
			if scans++; scans > maxScans {
				return nil, errDamaged
			}
			for end+1 < len(b) && (b[end] != 0xff || b[end+1] == 0 || b[end+1] >= 0xd0 && b[end+1] <= 0xd7) {
				end++
			}
			out = append(out, b[i:end]...)
		case marker == 0xe0 && bytes.HasPrefix(body, []byte("JFIF\x00")) && len(body) >= 14:
			out = append(out, 0xff, 0xe0, 0, 16)
			out = append(append(out, body[:12]...), 0, 0) // without its preview
		case marker == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00")) && len(body) > 6:
			if !seenEXIF {
				p.orientation, seenEXIF = exifOrientation(body[6:]), true
			}
		case marker == 0xe2 && bytes.HasPrefix(body, []byte(iccHeader)) && len(body) > 14:
			p.icc = append(p.icc, body[14:]...)
			out = append(out, b[i:end]...)
		case marker == 0xee && bytes.HasPrefix(body, []byte("Adobe")): // says how colours are stored
			out = append(out, b[i:end]...)
		case marker >= 0xe0 && marker <= 0xef, marker == 0xfe:
		default:
			if marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc {
				if err := p.jpegFrame(marker, body); err != nil {
					return nil, err
				}
			}
			out = append(out, b[i:end]...)
		}
		i = end
	}
	return nil, errDamaged
}

// jpegFrame reads the size and how much memory decoding takes.
func (p *picture) jpegFrame(marker byte, body []byte) error {
	if len(body) < 6 || len(body) < 6+3*int(body[5]) || p.width != 0 {
		return errDamaged
	}
	p.height, p.width = int(binary.BigEndian.Uint16(body[1:])), int(binary.BigEndian.Uint16(body[3:]))
	var largest, samples int64 = 1, 0
	for c := range int(body[5]) {
		hv := body[7+3*c]
		n := int64(hv>>4) * int64(hv&15)
		largest, samples = max(largest, n), samples+n
	}
	perSample := int64(1)
	if marker == 0xc2 {
		perSample += 4 // progressive: all coefficients are held until the end
	}
	p.memory = int64(p.width) * int64(p.height) * samples * perSample / largest
	if body[5] == 4 {
		p.memory += int64(p.width) * int64(p.height) * 4
	}
	return nil
}

func encodeJPEG(img image.Image, quality int, icc []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	if !usable(icc, img) {
		return b.Bytes(), nil
	}
	const room = 0xffff - 2 - 14
	count := (len(icc) + room - 1) / room
	out := append(make([]byte, 0, b.Len()+len(icc)+count*18), 0xff, 0xd8)
	for i := range count {
		part := icc[i*room : min((i+1)*room, len(icc))]
		out = append(out, 0xff, 0xe2)
		out = binary.BigEndian.AppendUint16(out, uint16(2+14+len(part)))
		out = append(append(out, iccHeader...), byte(i+1), byte(count))
		out = append(out, part...)
	}
	return append(out, b.Bytes()[2:]...), nil
}

// usable reports whether a colour profile describes the pixels as we write them.
// A print (CMYK) profile does not, after the conversion to RGB.
func usable(icc []byte, img image.Image) bool {
	if len(icc) < 128 || len(icc) > 1<<20 {
		return false
	}
	want := "RGB "
	if _, ok := img.(*image.Gray); ok {
		want = "GRAY"
	}
	return string(icc[16:20]) == want
}
