package filetypes

import (
	"slices"
	"testing"
)

func TestLookupAndMatch(t *testing.T) {
	ts := make([]byte, 200)
	ts[0], ts[188] = 0x47, 0x47
	cases := []struct {
		ext  string
		kind Kind
		mime string
		good []byte
	}{
		{"JPG", Image, "image/jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0}},
		{".jfif", Image, "image/jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0}},
		{"png", Image, "image/png", []byte("\x89PNG\r\n\x1a\nxxxx")},
		{"gif", Image, "image/gif", []byte("GIF89a..")},
		{"webp", Image, "image/webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")},
		{"bmp", Image, "image/bmp", []byte("BM\x00\x00")},
		{"svg", Image, "image/svg+xml", []byte(`<?xml version="1.0"?><!-- c --><SVG xmlns="http://www.w3.org/2000/svg"></SVG>`)},
		{"mp4", Video, "video/mp4", []byte("\x00\x00\x00\x18ftypmp42")},
		{"webm", Video, "video/webm", []byte("\x1A\x45\xDF\xA3\x00")},
		{"tif", File, "image/tiff", []byte("MM\x00*")},
		{"tiff", File, "image/tiff", []byte("II*\x00")},
		{"mpeg", File, "video/mpeg", []byte{0, 0, 1, 0xBA, 0}},
		{"mpg", File, "video/mpeg", []byte{0, 0, 1, 0xB3, 0}},
		{"mpg", File, "video/mpeg", ts},
		{"psd", File, "image/vnd.adobe.photoshop", []byte("8BPS\x00\x01")},
		{"xcf", File, "image/x-xcf", []byte("gimp xcf v011")},
	}
	html := []byte("<html><script>alert(1)</script></html>")
	for _, c := range cases {
		typ := Lookup(c.ext)
		if typ.Kind != c.kind || typ.MIME != c.mime || !typ.Builtin {
			t.Errorf("%s: %+v", c.ext, typ)
		}
		if !typ.Match(c.good) {
			t.Errorf("%s: real content rejected", c.ext)
		}
		if typ.Match(html) {
			t.Errorf("%s: HTML accepted", c.ext)
		}
	}
	if Lookup("svg").Match([]byte("<svg\x00binary")) {
		t.Error("SVG with binary content accepted")
	}
}

func TestCustomTypes(t *testing.T) {
	c := Lookup("Blend")
	if c.Builtin || c.Kind != File || c.MIME != "application/octet-stream" || c.Ext != "blend" || !c.Match([]byte("anything")) {
		t.Errorf("custom type: %+v", c)
	}
}

func TestDefaultsAreBuiltinWithoutLegacyJPEG(t *testing.T) {
	for _, e := range Default {
		if !Lookup(e).Builtin {
			t.Errorf("default %s is not a built-in type", e)
		}
	}
	for _, legacy := range []string{"jfif", "pjpeg", "pjp"} {
		if slices.Contains(Default, legacy) {
			t.Errorf("%s should not be allowed by default", legacy)
		}
	}
}
