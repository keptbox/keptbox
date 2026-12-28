package api_test

import (
	"fmt"
	"strings"
	"testing"
)

// Two files are let out in every way there is: in a shared folder, in an album, by a link of their own, of their folder, of several, and to
// one person. Then they are locked away, or put in the trash. No way may lead to them any more, nor say their names.
func TestWhatIsPutAwayIsReachedByNobody(t *testing.T) {
	const secret = "a very secret line of words"
	for _, put := range []string{"nothing", "lock", "trash", "lock and bring back"} {
		t.Run(put, func(t *testing.T) {
			o := newClient(t)
			root := o.setup()
			_, m, _ := o.addUser("member", "")
			team := o.mkdir(root, "Team")
			sub := o.mkdir(team.ID, "Sub")
			pic := o.tusUpload(sub.ID, "pic.jpg", secret)
			txt := o.tusUpload(sub.ID, "note.txt", secret)
			o.tusUpload(sub.ID, "other.txt", "other")
			o.expect(o.do("POST", "/api/v1/nodes/"+team.ID+"/members", `{"username":"member"}`), 204)
			var a albumJSON
			o.expect(o.do("POST", "/api/v1/albums", fmt.Sprintf(`{"name":"A","items":[%q]}`, pic)), 201).json(&a)
			o.expect(o.do("POST", "/api/v1/albums/"+a.ID+"/members", `{"username":"member"}`), 204)
			link := func(path, body string) string {
				var l struct{ Token string }
				o.expect(o.do("POST", path, body), 201).json(&l)
				return l.Token
			}
			ofFile := link("/api/v1/nodes/"+txt+"/links", `{"allow_download":true}`)
			ofPic := link("/api/v1/nodes/"+pic+"/links", `{"allow_download":true}`)
			ofFolder := link("/api/v1/nodes/"+sub.ID+"/links", `{"allow_download":true}`)
			ofSeveral := link("/api/v1/links", fmt.Sprintf(`{"allow_download":true,"items":[%q,%q]}`, txt, pic))
			var one struct{ Token string }
			o.expect(o.do("POST", "/api/v1/nodes/"+txt+"/shares", `{"username":"member"}`), 201).json(&one)
			// It is in the caches, too.
			m.do("GET", "/api/v1/albums/"+a.ID+"/items/"+pic+"/thumbnail", "")
			switch put {
			case "lock":
				o.lockItems(pic, txt)
			case "trash":
				for _, id := range []string{pic, txt} {
					o.expect(o.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", o.rev(id)), 204)
				}
			case "lock and bring back":
				o.lockItems(pic, txt)
				o.expect(o.do("POST", "/api/v1/locked/open", goodPassword), 200)
				o.expect(o.do("POST", "/api/v1/locked/restore", fmt.Sprintf(`{"ids":[%q,%q]}`, pic, txt)), 200)
			}
			stranger := o.anon()
			type way struct {
				who  *client
				path string
			}
			ways := []way{}
			for _, id := range []string{pic, txt} {
				for _, p := range []string{"", "/content", "/thumbnail", "/details", "/sha256", "/versions", "/text", "/path", "/archive"} {
					ways = append(ways, way{m, "/api/v1/nodes/" + id + p})
				}
				for _, l := range []string{ofFile, ofPic, ofFolder, ofSeveral, one.Token} {
					for _, p := range []string{"/content", "/thumbnail", "/text", "/path"} {
						ways = append(ways, way{stranger, "/api/v1/public/" + l + "/nodes/" + id + p}, way{m, "/api/v1/public/" + l + "/nodes/" + id + p})
					}
				}
				for _, p := range []string{"/content", "/thumbnail", "/details"} {
					ways = append(ways, way{m, "/api/v1/albums/" + a.ID + "/items/" + id + p})
				}
			}
			for _, l := range []string{ofFile, ofPic, ofFolder, ofSeveral} {
				ways = append(ways, way{stranger, "/api/v1/public/" + l}, way{stranger, "/api/v1/public/" + l + "/zip"}, way{stranger, "/s/" + l})
			}
			ways = append(ways, way{stranger, "/api/v1/public/" + ofFolder + "/nodes/" + sub.ID + "/children"}, way{stranger, "/api/v1/public/" + ofSeveral + "/nodes/" + txt + "/children"},
				way{m, "/api/v1/nodes/" + sub.ID + "/children"}, way{m, "/api/v1/nodes/" + team.ID + "/trash"}, way{m, "/api/v1/search?q=note"}, way{m, "/api/v1/search?q=secret"}, way{m, "/api/v1/shared-with-me"},
				way{m, "/api/v1/albums"}, way{m, "/api/v1/albums/" + a.ID}, way{m, "/api/v1/albums/" + a.ID + "/items"}, way{m, "/api/v1/me/timeline"}, way{m, "/api/v1/me/arrivals"}, way{m, "/api/v1/zip?ids=" + txt + "," + pic}, way{m, "/api/v1/zip?ids=" + sub.ID},
				way{m, "/api/v1/nodes/" + sub.ID + "/at?at=1"}, way{m, "/api/v1/activity"}, way{m, "/api/v1/recent"}, way{m, "/api/v1/me/recent"})
			short := strings.NewReplacer(ofFile, "OFFILE", ofPic, "OFPIC", ofFolder, "OFFOLDER", ofSeveral, "OFSEVERAL", one.Token, "ONE", txt, "TXT", pic, "PIC", sub.ID, "SUB", team.ID, "TEAM", a.ID, "ALBUM")
			open := 0
			for _, w := range ways {
				r := w.who.do("GET", w.path, "")
				b, path := string(r.body), short.Replace(w.path)
				if r.StatusCode >= 300 || !strings.Contains(b, secret) && !strings.Contains(b, "note.txt") && !strings.Contains(b, "pic.jpg") && !strings.Contains(b, pic) && !strings.Contains(b, txt) {
					continue
				}
				open++
				switch put {
				case "nothing":
					continue
				case "trash": // who may delete in a folder sees what was deleted there
					if w.who == m && path == "/api/v1/nodes/TEAM/trash" {
						continue
					}
				case "lock and bring back": // it is in its folder again, for whom the folder is; what showed it alone stays gone
					if !strings.Contains(path, "/public/OFFILE") && !strings.Contains(path, "/public/OFPIC") && !strings.Contains(path, "/public/OFSEVERAL") && !strings.Contains(path, "/public/ONE") && !strings.Contains(path, "/albums") {
						continue
					}
				}
				t.Errorf("%s: still open: %s: %d %.200q", put, path, r.StatusCode, b)
			}
			if put == "nothing" && open < 50 { // the test would show nothing
				t.Errorf("only %d of %d ways were open to begin with", open, len(ways))
			}
		})
	}
}
