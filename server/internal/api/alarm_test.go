package api_test

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

type alarmAnswer struct {
	Alarm *struct {
		From, To         int64
		Changed, Deleted int
		Via              []struct {
			Kind, Name string
			Files      int
		}
	}
}

func TestAlarmSaysThroughWhatItCame(t *testing.T) {
	srv, _ := newServerDrive(t, nil)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	root := c.setup()
	_, bob, _ := c.addUser("bob", "")
	get := func(who *client) (got alarmAnswer) {
		t.Helper()
		who.expect(who.do("GET", "/api/v1/me/alarm", ""), 200).json(&got)
		return got
	}
	put := func(prefix string) string {
		var items []string
		for i := range 60 {
			items = append(items, fmt.Sprintf(`{"id":%q,"rev":1}`, c.tusUpload(root, fmt.Sprintf("%s%02d.txt", prefix, i), prefix+fmt.Sprint(i))))
		}
		return `{"items":[` + strings.Join(items, ",") + `]}`
	}
	// By hand in the web: nothing to say.
	c.expect(c.do("POST", "/api/v1/nodes/trash", put("hand")), 200)
	if a := get(c); a.Alarm != nil {
		t.Fatalf("%+v", a.Alarm)
	}
	// The same from the program on a computer.
	c.expect(c.do("POST", "/api/v1/nodes/trash", put("desk"), "User-Agent", "KeptBox-Desktop (my <laptop>; Linux)"), 200)
	a := get(c).Alarm
	if a == nil || a.Deleted != 60 || len(a.Via) != 1 || a.Via[0].Kind != "desktop" || a.Via[0].Name != "my <laptop>" || a.Via[0].Files != 60 {
		t.Fatalf("%+v", a)
	}
	if b := get(bob); b.Alarm != nil {
		t.Fatalf("someone else's: %+v", b.Alarm)
	}
	// Someone else putting it away puts away nothing of mine.
	seen := fmt.Sprintf(`{"to":%d}`, a.To)
	bob.expect(bob.do("POST", "/api/v1/me/alarm/seen", seen), 204)
	if get(c).Alarm == nil {
		t.Fatal("put away by someone else")
	}
	for _, bad := range []string{`{}`, `{"to":0}`, `{"to":-5}`, `{"to":"x"}`} {
		c.expect(c.do("POST", "/api/v1/me/alarm/seen", bad), 400)
	}
	c.expect(c.do("POST", "/api/v1/me/alarm/seen", seen), 204)
	if a := get(c); a.Alarm != nil {
		t.Fatalf("seen: %+v", a.Alarm)
	}
	// WebDAV.
	put("dav")
	user, secret, _ := c.appPassword("sync")
	d := davClient{t, srv.URL, user, secret}
	for i := range 60 {
		d.expect(204, "DELETE", fmt.Sprintf("/dav%02d.txt", i), "")
	}
	if a := get(c).Alarm; a == nil || a.Deleted != 60 || a.Via[0].Kind != "webdav" {
		t.Fatalf("%+v", a)
	}
	// Back with one press: first what it would be, then it.
	var plan struct {
		Items  []struct{ Action string }
		Failed int
	}
	undo := func(who *client, body string) int {
		t.Helper()
		who.expect(who.do("POST", "/api/v1/me/alarm/undo", body), 200).json(&plan)
		return len(plan.Items)
	}
	to := get(c).Alarm.To
	if n := undo(bob, fmt.Sprintf(`{"to":%d,"apply":true}`, to)); n != 0 || get(c).Alarm == nil {
		t.Fatalf("bob brought back %d", n)
	}
	if n := undo(c, fmt.Sprintf(`{"to":%d}`, to)); n != 60 || get(c).Alarm == nil {
		t.Fatalf("would bring back %d", n)
	}
	if n := undo(c, fmt.Sprintf(`{"to":%d,"apply":true}`, to)); n != 60 || plan.Failed != 0 || get(c).Alarm != nil {
		t.Fatalf("brought back %d: %+v", n, plan)
	}
	d.expect(200, "GET", "/dav07.txt", "")
	c.expect(c.do("POST", "/api/v1/me/alarm/undo", `{"apply":true}`), 400)
	for _, r := range [][2]string{{"POST", "/api/v1/me/alarm/undo"}, {"GET", "/api/v1/me/alarm"}, {"POST", "/api/v1/me/alarm/seen"}} {
		anon := c.anon()
		anon.expect(anon.do(r[0], r[1], ""), 401)
	}
}
