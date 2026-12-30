package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// Immich must bound the total metadata kept across all pages (timeline + archive combined),
// not only each answer and each asset. Album names over drive's 200-rune limit are dropped,
// and total album metadata is bounded too.
func TestImmichBoundsTotalAssetsAndAlbumNames(t *testing.T) {
	wasAssets, wasAlbums := maxAssetBytes, maxAlbumBytes
	t.Cleanup(func() { maxAssetBytes, maxAlbumBytes = wasAssets, wasAlbums })
	maxAssetBytes = 256 << 10 // 256 KiB budget
	maxAlbumBytes = 64 << 10  // 64 KiB budget

	pad := strings.Repeat("x", 8<<10) // 8 KiB per asset, well under 32 KiB sane limit
	var pagesServed atomic.Int32
	bigAlbumName := strings.Repeat("a", 10<<10) // 10 KiB, well over drive's 200-rune limit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/me":
			w.Write([]byte(`{"id":"u1"}`))
		case "/api/albums":
			fmt.Fprintf(w, `[{"id":"al1","albumName":%q},{"id":"al2","albumName":"Trip"}]`, bigAlbumName)
		case "/api/search/metadata":
			p := pagesServed.Add(1)
			var items []string
			for i := range 20 { // ~160 KiB per page
				items = append(items, fmt.Sprintf(`{"id":"p%d-%d","originalFileName":"%s.jpg","type":"IMAGE","visibility":"timeline"}`, p, i, pad))
			}
			next := fmt.Sprintf(`"%d"`, p+1)
			if p >= 5 {
				next = "null"
			}
			fmt.Fprintf(w, `{"assets":{"items":[%s],"nextPage":%s}}`, strings.Join(items, ","), next)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m, d, user, root := setup(t)
	if err := m.Immich(context.Background(), user, root, srv.URL, "k", ImmichAll); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "failed" || !strings.Contains(j.Error, "more than") {
		t.Fatalf("expected ErrTooMany from unbounded asset pages, got state=%q err=%q (pages=%d)", j.State, j.Error, pagesServed.Load())
	}
	if pagesServed.Load() > 3 {
		t.Errorf("kept paging after exceeding budget: %d pages", pagesServed.Load())
	}

	// Normal asset listing within budget, with an over-long album name beside a valid one:
	// the over-long album name is dropped rather than kept in memory.
	pagesServed.Store(0)
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/me":
			w.Write([]byte(`{"id":"u1"}`))
		case "/api/albums":
			fmt.Fprintf(w, `[{"id":"al1","albumName":%q},{"id":"al2","albumName":"Trip"}]`, bigAlbumName)
		case "/api/search/metadata":
			var in map[string]any
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body := "[]"
			if in["albumIds"] != nil {
				body = `[{"id":"a1","originalFileName":"ok.jpg","type":"IMAGE","visibility":"timeline"}]`
			} else if pagesServed.Add(1) == 1 {
				body = `[{"id":"a1","originalFileName":"ok.jpg","type":"IMAGE","visibility":"timeline"}]`
			}
			fmt.Fprintf(w, `{"assets":{"items":%s,"nextPage":null}}`, body)
		case "/api/assets/a1/original":
			w.Write([]byte("photo"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer okSrv.Close()

	if err := m.Immich(context.Background(), user, root, okSrv.URL, "k", ImmichAll); err != nil {
		t.Fatal(err)
	}
	if j2 := wait(t, m, user); j2.State != "done" || j2.Files != 1 {
		t.Fatalf("ok import: %+v", j2)
	}
	gotAlbums, err := d.Albums(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotAlbums) != 1 || gotAlbums[0].Name != "Trip" {
		t.Fatalf("expected only sane album 'Trip', got %+v", gotAlbums)
	}

	// Timeline + archive combined must share the same asset budget (each alone fits, together they exceed it).
	var phase atomic.Int32
	splitSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := phase.Add(1)
		var items []string
		for i := range 20 {
			items = append(items, fmt.Sprintf(`{"id":"s%d-%d","originalFileName":"%s.jpg","type":"IMAGE","visibility":"timeline"}`, n, i, pad))
		}
		fmt.Fprintf(w, `{"assets":{"items":[%s],"nextPage":null}}`, strings.Join(items, ","))
	}))
	defer splitSrv.Close()
	if _, err := (&immich{client: splitSrv.Client(), api: splitSrv.URL + "/api", key: "k"}).assets(context.Background()); err == nil {
		t.Fatal("expected ErrTooMany when timeline + archive together exceed maxAssetBytes")
	}
}

// WebDAV must bound the entries kept in one listing and the pending folder queue in walk.
func TestWebDAVBoundsListingAndQueueMemory(t *testing.T) {
	was := maxListBytes
	t.Cleanup(func() { maxListBytes = was })
	maxListBytes = 64 << 10 // 64 KiB

	// One folder returning 500 entries of ~400 bytes each (~200 KiB > 64 KiB).
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
	longName := strings.Repeat("f", 200)
	for i := range 500 {
		fmt.Fprintf(&body, `<d:response><d:href>/dav/%04d-%s.txt</d:href><d:propstat><d:prop><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, i, longName)
	}
	body.WriteString(`</d:multistatus>`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
			w.Write([]byte(body.String()))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	m, _, user, root := setup(t)
	if err := m.WebDAV(context.Background(), user, root, srv.URL+"/dav/", "u", "p"); err == nil {
		t.Fatal("expected ErrTooMany on huge WebDAV listing")
	}

	// Tree of folders: each folder has 100 subfolders (~20 KiB per listing, under 64 KiB),
	// but across folders the pending queue exceeds 64 KiB -> walk must stop with ErrTooMany.
	srvTree := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			var b strings.Builder
			b.WriteString(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">`)
			dirName := strings.Repeat("d", 180)
			for i := range 100 {
				fmt.Fprintf(&b, `<d:response><d:href>%s%03d-%s/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, r.URL.Path, i, dirName)
			}
			b.WriteString(`</d:multistatus>`)
			w.WriteHeader(http.StatusMultiStatus)
			w.Write([]byte(b.String()))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srvTree.Close()

	if err := m.WebDAV(context.Background(), user, root, srvTree.URL+"/dav/", "u", "p"); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "failed" || !strings.Contains(j.Error, "more than") {
		t.Fatalf("expected ErrTooMany from unbounded folder queue, got state=%q err=%q folders=%d", j.State, j.Error, j.Folders)
	}

	// Hostile deeply nested XML in WebDAV PROPFIND (well-formed, closed properly) must be refused by depth limit.
	xmlBomb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
			w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">` + strings.Repeat("<a>", 200) + strings.Repeat("</a>", 200) + `</d:multistatus>`))
		}
	}))
	defer xmlBomb.Close()
	m3, _, user3, root3 := setup(t)
	if err := m3.WebDAV(context.Background(), user3, root3, xmlBomb.URL+"/dav/", "u", "p"); !errors.Is(err, ErrNotWebDAV) {
		t.Fatalf("deeply nested XML PROPFIND: got %v, want ErrNotWebDAV", err)
	}
}

// WebDAV PROPFIND XML must bound depth, tokens, propstat count, per-element attributes,
// and attribute bytes even through non-response elements, inside <response>, and inside token #1.
func TestWebDAVBoundsXMLSkipDecodeAndAttributes(t *testing.T) {
	webDAVBounds(t, []boundCase{
		{
			name: "deep_nest_in_skipped_element",
			body: `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><x>` + strings.Repeat("<a>", 500_000) + `</x></d:multistatus>`,
		},
		{
			name: "deep_nest_in_response",
			body: `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><x>` + strings.Repeat("<a>", 500_000) + `</x></d:response></d:multistatus>`,
		},
		{
			name: "propstat_flood_in_response",
			body: `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/a.txt</d:href>` + strings.Repeat(`<d:propstat/>`, 200_000) + `</d:response></d:multistatus>`,
		},
		{
			name: "attr_flood_single_tag",
			body: `<?xml version="1.0"?><d:multistatus ` + strings.Repeat(`a="" `, 500_000) + `></d:multistatus>`,
		},
		{
			name: "xmlns_flood_single_tag",
			body: `<?xml version="1.0"?><d:multistatus ` + strings.Repeat(`xmlns="" `, 500_000) + `></d:multistatus>`,
		},
		{
			name: "too_many_attrs_on_element",
			body: `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response` + strings.Repeat(` a="1"`, 300) + `></d:response></d:multistatus>`,
		},
		{
			name: "total_attr_bytes_over_limit",
			body: `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">` + strings.Repeat(`<x a="`+strings.Repeat("v", 4096)+`"/>`, 400) + `</d:multistatus>`,
		},
	})
}

type boundCase struct{ name, body string }

func webDAVBounds(t *testing.T, cases []boundCase) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "PROPFIND" {
					w.WriteHeader(http.StatusMultiStatus)
					io.WriteString(w, tc.body) // no copy of it here, which would count
				}
			}))
			defer srv.Close()

			m, _, user, root := setup(t)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := m.WebDAV(context.Background(), user, root, srv.URL+"/dav/", "u", "p")
			runtime.ReadMemStats(&after)
			if !errors.Is(err, ErrNotWebDAV) {
				t.Fatalf("%s: got %v (allocated %d MB), want ErrNotWebDAV", tc.name, err, (after.TotalAlloc-before.TotalAlloc)>>20)
			}
			if took := after.TotalAlloc - before.TotalAlloc; took > 16<<20 {
				t.Fatalf("%s: allocated %d MB, want <= 16 MB", tc.name, took>>20)
			}
		})
	}
}

// Importing from this server's own LAN address and port must be refused, while other services on this
// machine (such as Immich on another port) and other hosts on the LAN stay reachable.
func TestImportRefusesOwnListenAddress(t *testing.T) {
	was := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = was })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("fd00::10"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}

	m := &Manager{AllowLocal: true, Listen: ":8080"}
	// Check that selfAddrs covers every local interface address (IPv4, IPv6, loopback) on KeptBox's port.
	got := m.selfAddrs()
	want := []netip.AddrPort{
		netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 8080),
		netip.AddrPortFrom(netip.MustParseAddr("192.168.1.10"), 8080),
		netip.AddrPortFrom(netip.MustParseAddr("fd00::10"), 8080),
	}
	if len(got) != len(want) {
		t.Fatalf("selfAddrs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("selfAddrs[%d] = %v, want %v", i, got[i], want[i])
		}
	}

	// Bound to a specific address: only that address+port is refused.
	m.Listen = "192.168.1.10:8080"
	if got := m.selfAddrs(); len(got) != 1 || got[0] != netip.AddrPortFrom(netip.MustParseAddr("192.168.1.10"), 8080) {
		t.Fatalf("specific bind selfAddrs: %v", got)
	}

	// End-to-end: a WebDAV import pointing at this server's own address (non-loopback LAN IP)
	// is refused with ErrForbidden, while another port (Immich) on the same IP is not in selfAddrs.
	lanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"></d:multistatus>`))
	}))
	defer lanSrv.Close()
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(lanSrv.URL, "http://"))
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)}}, nil
	}
	_, d, user, root := setup(t)
	m2 := &Manager{Drive: d, AllowLocal: true, Listen: ":" + portStr}
	if err := m2.WebDAV(context.Background(), user, root, lanSrv.URL+"/dav/", "u", "p"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self WebDAV import: got %v, want ErrForbidden", err)
	}
	// Same host on a different listen port (e.g. Immich on 2283 while KeptBox is on 8080): allowed.
	otherPort := "2283"
	if portStr == otherPort {
		otherPort = "2284"
	}
	m2.Listen = ":" + otherPort
	if err := m2.WebDAV(context.Background(), user, root, lanSrv.URL+"/dav/", "u", "p"); err != nil {
		t.Fatalf("other service on same host: %v", err)
	}
	if j := wait(t, m2, user); j.State != "done" {
		t.Fatalf("other service import: %+v", j)
	}
	// Check Control directly against IPv4-mapped IPv6 and another service on the same host (Immich on port 2283).
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	m.Listen = ":8080"
	self := m.selfAddrs()
	isBlocked := func(addr string) bool {
		ap, err := netip.ParseAddrPort(addr)
		if err != nil {
			return true
		}
		clean := netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		for _, own := range self {
			if own == clean {
				return true
			}
		}
		return false
	}
	if !isBlocked("[::ffff:192.168.1.10]:8080") {
		t.Error("IPv4-mapped IPv6 own address was not blocked")
	}
	if isBlocked("192.168.1.10:2283") {
		t.Error("Immich on same host (different port) was blocked")
	}
}

// A single Immich search page with nested people arrays must not allocate hundreds of MB
// before sane() or maxAssetBytes runs.
func TestImmichBoundsSinglePageNestedPeople(t *testing.T) {
	wasAssets := maxAssetBytes
	t.Cleanup(func() { maxAssetBytes = wasAssets })
	maxAssetBytes = 256 << 10

	// 1. 40 assets each with 20,000 empty people objects (~2.4 MB JSON -> previously ~50+ MB live).
	people20k := strings.Repeat("{},", 19_999) + "{}"
	var items1 []string
	for i := range 40 {
		items1 = append(items1, fmt.Sprintf(`{"id":"a%d","originalFileName":"p%d.jpg","type":"IMAGE","people":[%s]}`, i, i, people20k))
	}
	page1 := `{"assets":{"items":[` + strings.Join(items1, ",") + `],"nextPage":null}}`

	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(page1))
	}))
	defer srv1.Close()

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := (&immich{client: srv1.Client(), api: srv1.URL + "/api", key: "k"}).assets(context.Background())
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Fatalf("nested people bomb: got nil error (allocated %d MB), want error", (after.TotalAlloc-before.TotalAlloc)>>20)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 16<<20 {
		t.Fatalf("nested people bomb allocated %d MB, want <= 16 MB", took>>20)
	}

	// 2. 3,000 assets each with 200 empty people objects (~1.8 MB JSON, each under per-asset cap):
	// streaming budget enforcement must stop as soon as maxAssetBytes (256 KiB) is exceeded.
	people200 := strings.Repeat("{},", 199) + "{}"
	var items2 []string
	for i := range 3000 {
		items2 = append(items2, fmt.Sprintf(`{"id":"b%d","originalFileName":"p%d.jpg","type":"IMAGE","people":[%s]}`, i, i, people200))
	}
	page2 := `{"assets":{"items":[` + strings.Join(items2, ",") + `],"nextPage":null}}`

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(page2))
	}))
	defer srv2.Close()

	runtime.ReadMemStats(&before)
	_, err = (&immich{client: srv2.Client(), api: srv2.URL + "/api", key: "k"}).assets(context.Background())
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("many assets with 200 people: got %v, want ErrTooMany", err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 16<<20 {
		t.Fatalf("many assets with 200 people allocated %d MB, want <= 16 MB", took>>20)
	}

	// 3. Large unknown JSON field beside a valid asset is streamed and skipped cleanly.
	junk := strings.Repeat("{},", 99_999) + "{}"
	page3 := `{"junk":[` + junk + `],"assets":{"items":[{"id":"ok1","originalFileName":"ok.jpg","type":"IMAGE","visibility":"timeline"}],"nextPage":null}}`
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(page3))
	}))
	defer srv3.Close()

	runtime.ReadMemStats(&before)
	got, err := (&immich{client: srv3.Client(), api: srv3.URL + "/api", key: "k"}).assets(context.Background())
	runtime.ReadMemStats(&after)
	if err != nil || len(got) != 1 || got[0].ID != "ok1" {
		t.Fatalf("unknown field skip: got %+v, %v", got, err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 16<<20 {
		t.Fatalf("unknown field skip allocated %d MB, want <= 16 MB", took>>20)
	}
}

// A live photo's moving clip whose own date is missing still lands in its photo's year folder
// with its photo's timestamp, and follows NoPhotos rather than NoVideos.
func TestImmichLivePhotoClipFollowsPhoto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/users/me":
			w.Write([]byte(`{"id":"u1"}`))
		case "/api/search/metadata":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["visibility"] == "archive" {
				w.Write([]byte(`{"assets":{"items":[],"nextPage":null}}`))
				return
			}
			// Moving clip listed BEFORE its photo, with empty dates and type VIDEO.
			w.Write([]byte(`{"assets":{"items":[` +
				`{"id":"clip1","originalFileName":"IMG_9.mov","type":"VIDEO","visibility":"timeline","exifInfo":{"fileSizeInByte":4}},` +
				`{"id":"still1","originalFileName":"IMG_9.heic","fileCreatedAt":"2024-07-04T12:00:00Z","localDateTime":"2024-07-04T12:00:00Z","type":"IMAGE","visibility":"timeline","livePhotoVideoId":"clip1","exifInfo":{"fileSizeInByte":5}}` +
				`],"nextPage":null}}`))
		case "/api/assets/clip1/original":
			w.Write([]byte("clip"))
		case "/api/assets/still1/original":
			w.Write([]byte("still"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Photos only (NoVideos: true): both still and moving clip come, both in 2024.
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.Immich(ctx, user, root, srv.URL, "k", ImmichWhat{NoVideos: true}); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, m, user); j.State != "done" || j.Files != 2 {
		t.Fatalf("photos only: %+v", j)
	}
	years, _ := d.List(ctx, user, m.Status(user).Folder)
	if len(years) != 1 || years[0].Name != "2024" {
		t.Fatalf("expected single 2024 folder, got %+v", years)
	}
	in2024, _ := d.List(ctx, user, years[0].ID)
	if len(in2024) != 2 {
		t.Fatalf("expected both photo and clip in 2024, got %+v", in2024)
	}
	for _, n := range in2024 {
		if n.Mtime == 0 {
			t.Errorf("%s has zero mtime", n.Name)
		}
	}

	// Videos only (NoPhotos: true): neither comes.
	m2, _, user2, root2 := setup(t)
	if err := m2.Immich(ctx, user2, root2, srv.URL, "k", ImmichWhat{NoPhotos: true}); err != nil {
		t.Fatal(err)
	}
	if j := wait(t, m2, user2); j.State != "done" || j.Files != 0 {
		t.Fatalf("videos only: expected 0 files, got %+v", j)
	}
}
