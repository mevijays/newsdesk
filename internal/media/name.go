package media

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Extensions of the types this package stores.
var Extensions = map[string]string{typeJPEG: ".jpg", typePNG: ".png", typeGIF: ".gif", typeWebP: ".webp"}

var pictureExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".jpe": true, ".jfif": true, ".png": true, ".apng": true, ".gif": true, ".webp": true,
	".heic": true, ".heif": true, ".avif": true, ".bmp": true, ".tif": true, ".tiff": true,
}

const maxNameBytes = 150 // leaves room for an extension and a number WordPress may add

// BaseName cleans a file name given by the user for display and for the upload
// to WordPress: no folders, no extension of a picture type, no characters that
// file systems or headers refuse. Letters of every script stay; "" means none.
func BaseName(raw string) string {
	name := strings.ToValidUTF8(raw, "")
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		switch {
		case r == 0x200c || r == 0x200d: // joiners shape Indic letters
			return r
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), strings.ContainsRune(`<>:"/\|?*`, r):
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if ext := path.Ext(name); pictureExtensions[strings.ToLower(ext)] {
		name = strings.TrimSuffix(name, ext)
	}
	if len(name) > maxNameBytes {
		cut := maxNameBytes
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		// A letter whose vowel sign or virama is cut off goes too.
		if r, _ := utf8.DecodeRuneInString(name[cut:]); unicode.Is(unicode.M, r) || r == 0x200c || r == 0x200d {
			for cut > 0 {
				r, size := utf8.DecodeLastRuneInString(name[:cut])
				cut -= size
				if !unicode.Is(unicode.M, r) && r != 0x200c && r != 0x200d {
					break
				}
			}
		}
		name = name[:cut]
	}
	return strings.Trim(name, " .")
}
