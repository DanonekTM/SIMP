// Package filetypes knows every upload type S.I.M.P supports: how to recognise it from its
// first bytes, what Content-Type to serve, and whether browsers can display it.
//
//   - image: shown inline at /{uuid}.{ext} and previewed in the admin grid
//   - video: played inline at /{uuid}.{ext} (Range requests work, so seeking works)
//   - file:  browsers can't render it (TIFF, PSD, XCF, MPEG, or any custom extension), so it
//     is only ever served as a download from /file/{uuid}.{ext}
//
// Which types may be uploaded is decided by storage.allowed_extensions. An extension that
// isn't built in is a custom type: accepted without a content check and always a download,
// so it can never execute in the browser.
package filetypes

import (
	"bytes"
	"strings"
)

type Kind string

const (
	Image Kind = "image"
	Video Kind = "video"
	File  Kind = "file"
)

// SniffLen is how many leading bytes Match needs (SVG may start with a long XML prolog).
const SniffLen = 4096

type Type struct {
	Ext     string
	MIME    string
	Kind    Kind
	Builtin bool
	match   func(head []byte) bool
}

// Match reports whether head (the first bytes of the file) really is this type.
// Custom types have no signature and always match.
func (t Type) Match(head []byte) bool {
	return t.match == nil || t.match(head)
}

func prefix(sigs ...string) func([]byte) bool {
	return func(b []byte) bool {
		for _, s := range sigs {
			if bytes.HasPrefix(b, []byte(s)) {
				return true
			}
		}
		return false
	}
}

func isJPEG(b []byte) bool { return bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) }

func isWebP(b []byte) bool {
	return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}

func isMP4(b []byte) bool { return len(b) >= 12 && string(b[4:8]) == "ftyp" }

// isSVG: an XML text document whose root is <svg>. No binary junk, and "<svg" must appear.
func isSVG(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	return bytes.Contains(bytes.ToLower(b), []byte("<svg"))
}

// MPEG program stream, elementary video stream, or transport stream (0x47 sync every 188 bytes)
func isMPEG(b []byte) bool {
	if bytes.HasPrefix(b, []byte{0, 0, 1, 0xBA}) || bytes.HasPrefix(b, []byte{0, 0, 1, 0xB3}) {
		return true
	}
	return len(b) > 188 && b[0] == 0x47 && b[188] == 0x47
}

var builtin = map[string]Type{}

func add(kind Kind, mime string, match func([]byte) bool, exts ...string) {
	for _, e := range exts {
		builtin[e] = Type{Ext: e, MIME: mime, Kind: kind, Builtin: true, match: match}
	}
}

func init() {
	// jfif/pjpeg/pjp are legacy JPEG names: supported, but not in the default allowed list
	add(Image, "image/jpeg", isJPEG, "jpg", "jpeg", "jfif", "pjpeg", "pjp")
	add(Image, "image/png", prefix("\x89PNG\r\n\x1a\n"), "png")
	add(Image, "image/gif", prefix("GIF87a", "GIF89a"), "gif")
	add(Image, "image/webp", isWebP, "webp")
	add(Image, "image/bmp", prefix("BM"), "bmp")
	add(Image, "image/svg+xml", isSVG, "svg")
	add(Video, "video/mp4", isMP4, "mp4")
	add(Video, "video/webm", prefix("\x1A\x45\xDF\xA3"), "webm")
	// Only Safari renders TIFF and no browser plays MPEG-1/2, so these are downloads
	add(File, "image/tiff", prefix("II*\x00", "MM\x00*"), "tiff", "tif")
	add(File, "video/mpeg", isMPEG, "mpeg", "mpg")
	add(File, "image/vnd.adobe.photoshop", prefix("8BPS"), "psd")
	add(File, "image/x-xcf", prefix("gimp xcf"), "xcf")
}

// Default is the allowed_extensions list used by the example configs.
var Default = []string{
	"jpg", "jpeg", "png", "gif", "webp", "bmp", "svg",
	"mp4", "webm",
	"tiff", "tif", "mpeg", "mpg", "psd", "xcf",
}

// Lookup returns the type for an extension (case-insensitive, with or without the dot).
// Unknown extensions are custom types: kind file, served as application/octet-stream.
func Lookup(ext string) Type {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if t, ok := builtin[ext]; ok {
		return t
	}
	return Type{Ext: ext, MIME: "application/octet-stream", Kind: File}
}
