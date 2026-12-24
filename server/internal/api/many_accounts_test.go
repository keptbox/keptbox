package api_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many accounts at once, each with several devices, all writing, moving, throwing away and bringing back (threat model, open
// point 4). Nothing may fail on the server's side, every file has to hold what was sent, no account may see another's, and what
// each is said to use has to be what is there. KEPT_LOAD=60 keeps it going for a minute.
func TestManyAccountsAtOnce(t *testing.T) {
	t.Parallel()
	const accounts, devices = 6, 4
	d := 3 * time.Second
	if s, _ := strconv.Atoi(os.Getenv("KEPT_LOAD")); s > 0 {
		d = time.Duration(s) * time.Second
	}
	admin := newClient(t)
	admin.setup()
	type account struct {
		*client
		name, root, shared string
		sync.Mutex
		files map[string]string // what each holds: only this test changes them
	}
	all := make([]*account, accounts)
	for i := range all {
		name := fmt.Sprintf("user%d", i)
		_, c, root := admin.addUser(name, `,"quota_bytes":1048576`)
		all[i] = &account{client: c, name: name, root: root, shared: c.mkdir(root, name+" folder").ID, files: map[string]string{}}
	}
	var asked, bad, slowest atomic.Int64
	began := time.Now()
	end := began.Add(d)
	var wg sync.WaitGroup
	for i, a := range all {
		for dev := range devices {
			wg.Go(func() {
				rnd := rand.New(rand.NewPCG(uint64(i), uint64(dev)))
				check := func(r resp, may ...int) bool {
					asked.Add(1)
					for _, s := range may {
						if r.StatusCode == s {
							return true
						}
					}
					if bad.Add(1) < 10 {
						t.Errorf("%s %s: %d %.160s", r.Request.Method, r.Request.URL.Path, r.StatusCode, r.body)
					}
					return false
				}
				for n := 0; time.Now().Before(end); n++ {
					name := fmt.Sprintf("%s-%d-%d.txt", a.name, dev, n)
					text := strings.Repeat(name+" ", 1+rnd.IntN(40))
					status, body, from := 0, "", time.Now()
					up := a.do("POST", "/api/v1/uploads", "", "Tus-Resumable", "1.0.0", "Upload-Length", fmt.Sprint(len(text)), "Upload-Metadata", meta("filename", name, "parent_id", a.shared))
					if !check(up, 201, 413, 507) {
						continue
					}
					if up.StatusCode != 201 { // the account's own limit: room is made
						check(a.do("DELETE", "/api/v1/trash", ""), 200, 202, 204)
						continue
					}
					done := a.do("PATCH", up.Header.Get("Location"), text, "Tus-Resumable", "1.0.0", "Upload-Offset", "0", "Content-Type", "application/offset+octet-stream")
					if !check(done, 200, 204, 413, 507) || done.StatusCode >= 400 {
						continue
					}
					var f node
					var kids struct {
						Items []node `json:"items"`
					}
					list := a.do("GET", "/api/v1/nodes/"+a.shared+"/children?limit=1000", "")
					if !check(list, 200) {
						continue
					}
					list.json(&kids)
					for _, k := range kids.Items {
						if !strings.HasPrefix(k.Name, a.name) {
							t.Errorf("%s sees %s", a.name, k.Name)
						}
						if k.Name == name {
							f = k
						}
					}
					if f.ID == "" {
						t.Errorf("%s was sent and is not there", name)
						continue
					}
					got := a.do("GET", "/api/v1/nodes/"+f.ID+"/content", "")
					if status, body = got.StatusCode, string(got.body); status != 200 || body != text {
						t.Errorf("%s: %d, %d bytes of %d", name, status, len(body), len(text))
					}
					other := all[(i+1)%accounts]
					check(other.do("GET", "/api/v1/nodes/"+f.ID+"/content", ""), 404)
					for took := int64(time.Since(from)); ; { // sent, listed and read back
						was := slowest.Load()
						if took <= was || slowest.CompareAndSwap(was, took) {
							break
						}
					}
					switch rnd.IntN(4) {
					case 0: // thrown away and brought back
						if check(a.do("DELETE", "/api/v1/nodes/"+f.ID, "", "If-Match", fmt.Sprint(f.Rev)), 200, 204) {
							check(a.do("POST", "/api/v1/trash/"+f.ID+"/restore", ""), 200, 404) // 404: another device emptied the trash
						}
						a.Lock()
						delete(a.files, f.ID)
						a.Unlock()
					case 1:
						check(a.do("PATCH", "/api/v1/nodes/"+f.ID, fmt.Sprintf(`{"name":"%s renamed %s"}`, a.name, name), "If-Match", fmt.Sprint(f.Rev)), 200)
						fallthrough
					default:
						a.Lock()
						a.files[f.ID] = text
						a.Unlock()
					}
				}
			})
		}
	}
	wg.Wait()
	for _, a := range all {
		var bytes int64
		for id, text := range a.files {
			if got := a.do("GET", "/api/v1/nodes/"+id+"/content", ""); got.StatusCode != 200 || string(got.body) != text {
				t.Errorf("%s after it all: %d, %d bytes of %d", id, got.StatusCode, len(got.body), len(text))
			}
			bytes += int64(len(text))
		}
		var me struct {
			Used  int64 `json:"used_bytes"`
			Quota int64 `json:"quota_bytes"`
		}
		a.expect(a.do("GET", "/api/v1/me", ""), 200).json(&me)
		if me.Used < bytes || me.Used > 1<<20 {
			t.Errorf("%s uses %d of %d, and has at least %d", a.name, me.Used, me.Quota, bytes)
		}
	}
	t.Logf("%d requests in %v, %d refused wrongly, the slowest file took %v", asked.Load(), time.Since(began).Round(time.Millisecond), bad.Load(), time.Duration(slowest.Load()).Round(time.Millisecond))
}
