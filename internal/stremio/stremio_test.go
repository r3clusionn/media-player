package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckEpisodeFile(t *testing.T) {
	cases := []struct {
		file    string
		s, e    int
		wantErr bool
	}{
		{"Frieren Beyond Journey's End - S01E01 - The Journey's End.mkv", 1, 1, false},
		{"Show.S02E05.1080p.WEB.mkv", 2, 6, true},  // explicit other episode
		{"Show.S03E05.1080p.WEB.mkv", 2, 5, true},  // explicit other season
		{"Show S01E05-E06 1080p.mkv", 1, 6, false}, // multi-episode file
		{"[aL] Sousou no Frieren (2023) - 01 (WEB 2160p).mkv", 1, 1, false},
		{"[SubsPlease] Jujutsu Kaisen - 25 (1080p).mkv", 2, 1, false}, // absolute numbering: trusted
		{"The.Movie.2019.2160p.mkv", 1, 1, false},
		{"", 1, 1, false},
	}
	for _, c := range cases {
		err := checkEpisodeFile(c.file, c.s, c.e)
		if (err != nil) != c.wantErr {
			t.Errorf("%q S%dE%d: err=%v, want error %v", c.file, c.s, c.e, err, c.wantErr)
		}
	}
}

func TestNormalize(t *testing.T) {
	s := normalize("torrentio", rawStream{
		Name:  "[RD+] Torrentio\n4k DV | HDR",
		Title: "The Shawshank Redemption 1994 2160p\n👤 12 💾 58.3 GB ⚙️ RARBG",
		URL:   "https://torrentio.strem.fun/resolve/realdebrid/KEY/hash/null/0/file.mkv",
	})
	if !s.Cached || s.Quality != "2160p" || s.HDR != "DV HDR" || s.Size != "58.3 GB" || s.SizeBytes < 58e9 {
		t.Fatalf("torrentio stream parsed as %+v", s)
	}
	c := normalize("comet", rawStream{
		Name:        "[RD⚡] Comet 1080p",
		Description: "📄 Show.S01E02.1080p.WEB.mkv\n💾 1.4 GB",
		URL:         "https://comet.elfhosted.com/playback/x",
	})
	if !c.Cached || c.Quality != "1080p" || c.Filename != "Show.S01E02.1080p.WEB.mkv" {
		t.Fatalf("comet stream parsed as %+v", c)
	}
}

func TestSyntheticIDs(t *testing.T) {
	a, b := SyntheticID("tt0111161"), SyntheticID("tt22248376")
	if a >= 0 || b >= 0 || a == b {
		t.Fatalf("synthetic ids %d %d", a, b)
	}
	if EpisodeNumber(2, 5) != 2005 || EpisodeNumber(0, 0) != 1 {
		t.Fatal("episode numbers")
	}
	id, s, e := SplitVideoID("tt22248376:1:3")
	if id != "tt22248376" || s != 1 || e != 3 {
		t.Fatal("split")
	}
}

func TestStreamOrder(t *testing.T) {
	streams := []Stream{
		{URL: "remux", Cached: true, Quality: "2160p", SizeBytes: 109e9},
		{URL: "uncached", Cached: false, Quality: "2160p", SizeBytes: 20e9},
		{URL: "dv", Cached: true, Quality: "2160p", HDR: "DV", SizeBytes: 25e9},
		{URL: "web", Cached: true, Quality: "2160p", HDR: "HDR", SizeBytes: 18e9},
		{URL: "1080", Cached: true, Quality: "1080p", SizeBytes: 12e9},
	}
	sortStreams("movie", streams)
	var got []string
	for _, s := range streams {
		got = append(got, s.URL)
	}
	want := "web dv 1080 remux uncached"
	if strings.Join(got, " ") != want {
		t.Fatalf("order %v, want %s", got, want)
	}
}

func TestResolvePlaceholder(t *testing.T) {
	// An add-on that redirects to its "downloading" clip instead of the file.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/videos/downloading_v3.mp4" {
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte{0})
			return
		}
		http.Redirect(w, r, "/videos/downloading_v3.mp4", http.StatusFound)
	}))
	defer srv.Close()
	c := NewClient(func() string { return "key" })
	if _, _, err := c.Resolve(context.Background(), Stream{URL: srv.URL + "/resolve/x"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("placeholder resolved with err=%v, want ErrNotReady", err)
	}
}

func TestParseAIOStreamsURL(t *testing.T) {
	ok := map[string]string{
		"https://aio.example/stremio/0b1c-uuid/ZW5jcnlwdGVk/manifest.json":   "https://aio.example/stremio/0b1c-uuid/ZW5jcnlwdGVk",
		"stremio://aio.example/stremio/0b1c-uuid/ZW5jcnlwdGVk/manifest.json": "https://aio.example/stremio/0b1c-uuid/ZW5jcnlwdGVk",
		" https://aio.example/stremio/u/p/ ":                                 "https://aio.example/stremio/u/p",
	}
	for in, want := range ok {
		if got, err := ParseAIOStreamsURL(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "aio.example", "https://aio.example/stremio/configure?ref=x", "https://aio.example/manifest.json", "ftp://aio.example/stremio/u/p"} {
		if got, err := ParseAIOStreamsURL(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
	if r := redact("https://aio.example/stremio/uuid/secret/stream/movie/tt1.json"); strings.Contains(r, "secret") || strings.Contains(r, "uuid") {
		t.Errorf("redact left the credentials: %s", r)
	}
}

func TestAIOStreamsCachedMarks(t *testing.T) {
	cases := []struct {
		name, text string
		want       bool
	}{
		{"[RD⚡] Torrentio 1080p", "", true},           // gdrive formatter
		{"[RD⏳] Comet 1080p", "", false},              // gdrive, uncached
		{"[RD+] Torrentio 2160p", "", true},           // torrentio formatter
		{"[RD download] MediaFusion 720p", "", false}, // torrentio formatter, uncached
		{"Comet (Instant RD) 1080p", "", true},        // torbox formatter
		{"1080p", "⚡Ready (RD) 📦 1.5 GB", true},       // tamtaro
		{"1080p", "❌ Not Ready (RD) 📦 1.5 GB", false}, // tamtaro, uncached
		{"🧿1080p 🎫", "", true},                        // prism
		{"🧿1080p 🎟️", "", false},
		{"[RD⬇️] Comet 1080p", "📄 Instant.Family.2018.1080p.mkv", false}, // a file name is not a mark
	}
	for _, c := range cases {
		if got := cachedMark(c.name, c.text); got != c.want {
			t.Errorf("%q / %q: cached=%v, want %v", c.name, c.text, got, c.want)
		}
	}
	// streamData's flag wins over the text.
	var rs rawStream
	if err := json.Unmarshal([]byte(`{"name":"[RD⏳] x 1080p","url":"https://a/b","behaviorHints":{"videoSize":1540000000,"filename":"Show.S01E01.mkv"},"streamData":{"type":"debrid","service":{"id":"realdebrid","cached":true}}}`), &rs); err != nil {
		t.Fatal(err)
	}
	s := normalize("aiostreams", rs)
	if !s.Cached || s.SizeBytes != 1540000000 || s.Filename != "Show.S01E01.mkv" || s.Quality != "1080p" {
		t.Fatalf("aiostreams stream parsed as %+v", s)
	}
}

func TestAIOStreamsStreams(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/torrentio/") {
			w.Write([]byte(`{"streams":[]}`))
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	// The Torrentio backup answers from the same server (no network in tests).
	defer func(u string) { TorrentioURL = u }(TorrentioURL)
	TorrentioURL = srv.URL + "/torrentio"
	c := NewClient(func() string { return "" })
	if _, err := c.Streams(context.Background(), "movie", "tt1", "aiostreams"); !errors.Is(err, ErrNoAIOStreams) {
		t.Fatalf("not set up: err=%v", err)
	}
	c.AIOBase = func() string { return srv.URL + "/stremio/u/p" }
	// A broken config: only an error entry (no URL) comes back.
	body = `{"streams":[{"name":"[❌] AIOStreams","description":"Invalid password","externalUrl":"https://x","streamData":{"type":"error","error":{"title":"[❌] AIOStreams","description":"Invalid password"}}}]}`
	_, err := c.Streams(context.Background(), "movie", "tt1", "aiostreams")
	if err == nil || !strings.Contains(err.Error(), "Invalid password") {
		t.Fatalf("error entry gave err=%v", err)
	}
	// Playable entries; statistic entries are skipped.
	body = `{"streams":[{"name":"[RD⚡] Torrentio 1080p","url":"https://a/1","behaviorHints":{"videoSize":2000000000}},{"name":"Stats","description":"x","externalUrl":"https://x","streamData":{"type":"statistic"}}]}`
	got, err := c.Streams(context.Background(), "movie", "tt2", "aiostreams")
	if err != nil || len(got) != 1 || got[0].Source != "aiostreams" || !got[0].Cached {
		t.Fatalf("streams %+v, err=%v", got, err)
	}
}

func TestResolveAIOStreamsClips(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/static/403.mp4", "/static/downloading.mp4", "/videos/failed_infringement_v2.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte{0})
		case "/file.mkv":
			w.Header().Set("Content-Type", "video/x-matroska")
			w.Header().Set("Content-Disposition", `attachment; filename="Movie.2019.1080p.mkv"`)
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte{0})
		case "/refused":
			http.Redirect(w, r, "/static/403.mp4", http.StatusTemporaryRedirect)
		case "/downloading":
			http.Redirect(w, r, "/static/downloading.mp4", http.StatusTemporaryRedirect)
		case "/infringing":
			http.Redirect(w, r, "/videos/failed_infringement_v2.mp4", http.StatusFound)
		default:
			http.Redirect(w, r, "/file.mkv", http.StatusTemporaryRedirect)
		}
	}))
	defer srv.Close()
	c := NewClient(func() string { return "key" })
	ctx := context.Background()
	if _, _, err := c.Resolve(ctx, Stream{Source: "aiostreams", URL: srv.URL + "/refused"}); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("403 clip: err=%v", err)
	}
	if _, _, err := c.Resolve(ctx, Stream{Source: "aiostreams", URL: srv.URL + "/downloading"}); !errors.Is(err, ErrNotReady) {
		t.Errorf("downloading clip: err=%v", err)
	}
	if _, _, err := c.Resolve(ctx, Stream{Source: "torrentio", URL: srv.URL + "/infringing"}); err == nil || !strings.Contains(err.Error(), "copyright") {
		t.Errorf("infringement clip: err=%v", err)
	}
	// AIOStreams may use another debrid service: a real file on any host plays.
	u, name, err := c.Resolve(ctx, Stream{Source: "aiostreams", URL: srv.URL + "/play"})
	if err != nil || !strings.HasSuffix(u, "/file.mkv") || name != "Movie.2019.1080p.mkv" {
		t.Errorf("real file: %q %q %v", u, name, err)
	}
}
