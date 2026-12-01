package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sharex/internal/config"
	"sharex/internal/testutil"
)

// minimal files with the right magic bytes for each type
var samples = map[string][]byte{
	"webp":  []byte("RIFF\x24\x00\x00\x00WEBPVP8 " + strings.Repeat("\x00", 20)),
	"bmp":   append([]byte("BM"), make([]byte, 60)...),
	"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
	"mp4":   append([]byte("\x00\x00\x00\x18ftypisom"), make([]byte, 40)...),
	"webm":  append([]byte("\x1A\x45\xDF\xA3"), make([]byte, 40)...),
	"tiff":  append([]byte("II*\x00"), make([]byte, 40)...),
	"mpeg":  append([]byte{0, 0, 1, 0xBA}, make([]byte, 40)...),
	"psd":   append([]byte("8BPS\x00\x01"), make([]byte, 40)...),
	"xcf":   append([]byte("gimp xcf v011\x00"), make([]byte, 40)...),
	"blend": []byte("BLENDER-v300 custom bytes"),
}

type listed struct {
	ID   int64  `json:"id"`
	UUID string `json:"uuid"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

func TestUploadTypes(t *testing.T) {
	e := newEnv(t, nil)
	e.login()
	want := map[string]string{
		"webp": "image", "bmp": "image", "svg": "image", "mp4": "video", "webm": "video",
		"tiff": "file", "mpeg": "file", "psd": "file", "xcf": "file", "blend": "file",
	}
	mimes := map[string]string{
		"webp": "image/webp", "bmp": "image/bmp", "svg": "image/svg+xml", "mp4": "video/mp4", "webm": "video/webm",
		"tiff": "image/tiff", "mpeg": "video/mpeg", "psd": "image/vnd.adobe.photoshop", "xcf": "image/x-xcf", "blend": "application/octet-stream",
	}
	ids := map[string]listed{}
	for ext, data := range samples {
		res := e.upload("file", "sample."+strings.ToUpper(ext), data, testutil.UploadKey)
		if res.StatusCode != 200 {
			t.Fatalf("%s: upload %d %s", ext, res.StatusCode, body(res))
		}
		var u listed
		json.NewDecoder(res.Body).Decode(&u)
		if u.Kind != want[ext] {
			t.Errorf("%s: kind %q want %q", ext, u.Kind, want[ext])
		}
		if (want[ext] == "file") != strings.HasPrefix(u.URL, "/file/") {
			t.Errorf("%s: url %s", ext, u.URL)
		}
		ids[ext] = u
	}

	// images and videos are served inline with their real type and the sandbox CSP
	for _, ext := range []string{"webp", "bmp", "svg", "mp4", "webm"} {
		res := e.do("GET", ids[ext].URL, nil, nil)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != mimes[ext] || res.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s inline: %d %v", ext, res.StatusCode, res.Header)
		}
		if !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: no sandbox CSP, a script in an SVG would run on our origin", ext)
		}
	}
	// videos support Range requests (seeking)
	res := e.do("GET", ids["mp4"].URL, nil, map[string]string{"Range": "bytes=0-3"})
	if res.StatusCode != http.StatusPartialContent {
		t.Errorf("mp4 range: %d", res.StatusCode)
	}

	// files are downloads under /file/, with the original name
	for _, ext := range []string{"tiff", "mpeg", "psd", "xcf", "blend"} {
		res := e.do("GET", ids[ext].URL, nil, nil)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != mimes[ext] || !strings.Contains(res.Header.Get("Content-Disposition"), `attachment; filename=sample.`) {
			t.Errorf("%s download: %d %v", ext, res.StatusCode, res.Header)
		}
		// the inline URL redirects to the download link
		inline := strings.TrimPrefix(ids[ext].URL, "/file")
		if res := e.do("GET", inline, nil, nil); res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != ids[ext].URL {
			t.Errorf("%s inline redirect: %d %s", ext, res.StatusCode, res.Header.Get("Location"))
		}
		// admin proxy also downloads
		if res := e.do("GET", "/api/proxy/"+strings.TrimPrefix(inline, "/"), nil, nil); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s proxy should download", ext)
		}
	}
	// any upload can be downloaded from /file/
	if res := e.do("GET", "/file"+ids["svg"].URL, nil, nil); !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Error("svg via /file/ should be a download")
	}

	// a private file keeps its key through the redirect
	priv := decode[map[string]interface{}](t, e.csrfDo("POST", "/api/privacy/"+itoa(ids["psd"].ID), strings.NewReader(`{"isPrivate":true}`)))
	privURL := priv["url"].(string)
	if !strings.HasPrefix(privURL, "/file/") || priv["kind"] != "file" {
		t.Fatalf("private file url %v", priv)
	}
	inline := strings.TrimPrefix(privURL, "/file")
	if res := e.do("GET", inline, nil, nil); res.Header.Get("Location") != privURL {
		t.Errorf("redirect dropped the key: %s", res.Header.Get("Location"))
	}
	if res := e.do("GET", strings.Split(privURL, "?")[0], nil, nil); res.StatusCode != 404 {
		t.Errorf("private file without key: %d", res.StatusCode)
	}
	if res := e.do("GET", privURL, nil, nil); res.StatusCode != 200 {
		t.Errorf("private file with key: %d", res.StatusCode)
	}

	// list filters by kind
	count := func(typ string) int {
		l := decode[map[string][]listed](t, e.do("GET", "/api/list?type="+typ, nil, nil))
		return len(l["images"])
	}
	for typ, n := range map[string]int{"": 10, "media": 5, "image": 3, "video": 2, "file": 5, "gif": 0, "psd": 1} {
		if got := count(typ); got != n {
			t.Errorf("type=%q: %d want %d", typ, got, n)
		}
	}

	stats := decode[struct {
		Image listed `json:"image"`
	}](t, e.do("GET", "/api/stats/"+itoa(ids["mp4"].ID), nil, nil))
	if stats.Image.Kind != "video" || stats.Image.URL != ids["mp4"].URL {
		t.Errorf("stats image: %+v", stats.Image)
	}
	conf := decode[map[string]interface{}](t, e.do("GET", "/api/config", nil, nil))
	if exts, _ := conf["allowed_extensions"].([]interface{}); len(exts) != 16 || exts[15] != "blend" {
		t.Errorf("allowed_extensions not normalised/exposed: %v", conf["allowed_extensions"])
	}
}

func TestUploadContentMismatch(t *testing.T) {
	e := newEnv(t, nil)
	for ext := range samples {
		if ext == "blend" {
			continue // custom types have no signature
		}
		if res := e.upload("file", "fake."+ext, []byte("<html><script>alert(1)</script></html>"), testutil.UploadKey); res.StatusCode != 400 {
			t.Errorf("%s with HTML content: %d", ext, res.StatusCode)
		}
	}
	// a PNG renamed to .mp4 is rejected too
	if res := e.upload("file", "png.mp4", pngBytes(), testutil.UploadKey); res.StatusCode != 400 {
		t.Errorf("png as mp4: %d", res.StatusCode)
	}
}

func TestDefaultAllowedExtensions(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.Storage.AllowedExtensions = []string{"png"} })
	if res := e.upload("file", "a.webp", samples["webp"], testutil.UploadKey); res.StatusCode != 400 {
		t.Errorf("type not in allowed_extensions accepted: %d", res.StatusCode)
	}
	if res := e.upload("file", "a.PNG", pngBytes(), testutil.UploadKey); res.StatusCode != 200 {
		t.Errorf("extension check should ignore case: %d", res.StatusCode)
	}
}
