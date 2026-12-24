package drive_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// alarmEnv is an account whose clock the test moves.
func alarmEnv(t *testing.T) (*env, *time.Time) {
	e, now := setup(t), time.Now().Add(-48*time.Hour)
	e.d.SetNow(func() time.Time { return now })
	return e, &now
}

func (e *env) alarm() *drive.Alarm {
	e.t.Helper()
	a, err := e.d.Alarm(e.ctx, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

// through does something as a program would.
func (e *env) through(what string, do func()) {
	was := e.ctx
	e.ctx = drive.Through(was, what)
	defer func() { e.ctx = was }()
	do()
}

func (e *env) trashAll(items []drive.TrashItem) {
	e.t.Helper()
	if _, refused, err := e.d.TrashMany(e.ctx, e.user.ID, items); err != nil || len(refused) > 0 {
		e.t.Fatal(err, refused)
	}
}

func TestAlarmWhenAComputerChangesMany(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, _ := e.many(300, box, "f")
	*now = now.Add(time.Hour)
	start := now.UnixMilli()
	e.through("desktop:laptop", func() {
		for i, n := range nodes[:60] {
			e.upload(box, n.Name, "scrambled", "replace")
			if i == 0 {
				e.upload(box, n.Name, "scrambled again", "replace") // the same file twice is one
			}
			*now = now.Add(time.Second)
		}
	})
	if a := e.alarm(); a != nil {
		t.Fatalf("60 of 300 is no alarm: %+v", a)
	}
	e.through("desktop:laptop", func() {
		var items []drive.TrashItem
		for _, n := range nodes[60:100] {
			items = append(items, drive.TrashItem{ID: n.ID, Rev: n.Rev})
		}
		e.trashAll(items)
	})
	a := e.alarm()
	if a == nil || a.Changed != 60 || a.Deleted != 40 || a.From != start || a.To != now.UnixMilli() ||
		len(a.Via) != 1 || a.Via[0] != (drive.AlarmVia{Kind: "desktop", Name: "laptop", Files: 100}) {
		t.Fatalf("%+v", a)
	}
	// Rewind to just before it has every file as it was.
	then, err := e.d.ListAt(e.ctx, e.user.ID, box.ID, a.From-1)
	if err != nil || len(then) != 300 || then[0].Version == "" {
		t.Fatalf("%v: %d items, %+v", err, len(then), then[0])
	}
}

func TestAlarmIsNotForWhatOneDoesByHand(t *testing.T) {
	e, _ := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, items := e.many(300, box, "f")
	for _, n := range nodes[:250] {
		e.upload(box, n.Name, "edited", "replace")
	}
	e.trashAll(items[250:])
	if a := e.alarm(); a != nil {
		t.Fatalf("%+v", a)
	}
	// New files are no harm, however many and through whatever they come.
	e.through("webdav", func() { e.many(250, e.mkdir(e.root, "New"), "n") })
	if a := e.alarm(); a != nil {
		t.Fatalf("%+v", a)
	}
}

func TestAlarmCountsWhatIsInAFolder(t *testing.T) {
	e, _ := alarmEnv(t)
	outer := e.mkdir(e.root, "Outer")
	inner := e.mkdir(outer, "Inner")
	e.many(70, inner, "f")
	e.many(5, outer, "g")
	e.many(100, e.mkdir(e.root, "Else"), "h")
	e.through("webdav", func() { e.trash(outer) })
	a := e.alarm()
	if a == nil || a.Deleted != 75 || a.Changed != 0 || a.Via[0].Kind != "webdav" {
		t.Fatalf("%+v", a)
	}
	// Back from the trash, there is nothing to warn of.
	if _, err := e.d.Restore(e.ctx, e.user.ID, outer.ID); err != nil {
		t.Fatal(err)
	}
	if a := e.alarm(); a != nil {
		t.Fatalf("%+v", a)
	}
}

// A folder that went takes its files along, and they are not counted twice among all one has: 75 of 240 are 31 %.
func TestAlarmForAFolderIsAPartOfWhatThereWas(t *testing.T) {
	e, _ := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	e.many(75, box, "f")
	e.many(165, e.mkdir(e.root, "Else"), "h")
	e.through("webdav", func() { e.trash(box) })
	if a := e.alarm(); a == nil || a.Deleted != 75 {
		t.Fatalf("%+v", a)
	}
}

func TestAlarmOnlyWhenItIsFast(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, _ := e.many(120, box, "f")
	e.through("desktop:laptop", func() {
		for _, n := range nodes {
			e.upload(box, n.Name, "edited", "replace")
			*now = now.Add(2 * time.Minute) // 30 in an hour, of 120
		}
	})
	if a := e.alarm(); a != nil {
		t.Fatalf("%+v", a)
	}
}

func TestAlarmSpeaksOfWhatBelongsToItOnly(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, items := e.many(120, box, "f")
	e.through("desktop:laptop", func() {
		e.trashAll(items[:3]) // an ordinary day
		*now = now.Add(5 * time.Hour)
		for _, n := range nodes[3:83] {
			e.upload(box, n.Name, "scrambled", "replace")
		}
		*now = now.Add(5 * time.Hour)
		e.trashAll(items[100:102])
	})
	a := e.alarm()
	if a == nil || a.Deleted != 0 || a.Changed != 80 || a.From != a.To {
		t.Fatalf("%+v", a)
	}
	// Seen, it is gone; the next one is another.
	if err := e.d.AlarmSeen(e.ctx, e.user.ID, a.To); err != nil {
		t.Fatal(err)
	}
	if a := e.alarm(); a != nil {
		t.Fatalf("%+v", a)
	}
	*now = now.Add(time.Hour)
	e.through("desktop:laptop", func() {
		for _, n := range nodes[3:63] {
			e.upload(box, n.Name, "again", "replace")
		}
	})
	if a := e.alarm(); a == nil || a.Changed != 60 {
		t.Fatalf("%+v", a)
	}
	// Seen cannot be set ahead, which would keep the next ones silent.
	if err := e.d.AlarmSeen(e.ctx, e.user.ID, now.Add(1000*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Hour)
	e.through("desktop:laptop", func() {
		for _, n := range nodes[3:63] {
			e.upload(box, n.Name, "once more", "replace")
		}
	})
	if a := e.alarm(); a == nil || a.Changed != 60 {
		t.Fatalf("%+v", a)
	}
	*now = now.Add(8 * 24 * time.Hour)
	if a := e.alarm(); a != nil {
		t.Fatalf("a week later: %+v", a)
	}
}

func TestAlarmForAMemberAndForTheDisk(t *testing.T) {
	e, _ := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, items := e.many(120, box, "f")
	bob := addUser(t, e, "bob")
	was := e.ctx
	e.ctx = drive.WithActor(context.Background(), bob.ID)
	e.trashAll(items[:60])
	e.ctx = was
	a := e.alarm()
	if a == nil || a.Deleted != 60 || a.Via[0].Kind != "member" || a.Via[0].Name != "bob" {
		t.Fatalf("%+v", a)
	}
	if other, err := e.d.Alarm(e.ctx, bob.ID); err != nil || other != nil {
		t.Fatalf("bob is told of someone else's files: %+v %v", other, err)
	}
	if err := e.d.AlarmSeen(e.ctx, e.user.ID, a.To); err != nil {
		t.Fatal(err)
	}
	real := time.Now().Add(-time.Hour)
	e.d.SetNow(func() time.Time { return real })
	for i, n := range nodes[60:] {
		if err := os.WriteFile(e.disk("Box", n.Name), []byte(fmt.Sprint("scrambled on the disk ", i)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if a := e.alarm(); a == nil || a.Changed != 60 || a.Via[0].Kind != "disk" {
		t.Fatalf("%+v", a)
	}
}

func TestUndoAlarmTouchesOnlyWhatItSpokeOf(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	sub := e.mkdir(e.root, "Sub")
	nodes, items := e.many(120, box, "f")
	e.many(20, sub, "s")
	*now = now.Add(time.Hour)
	e.through("desktop:laptop", func() {
		e.upload(box, nodes[5].Name, "an honest change", "replace") // long before: not what is undone
		*now = now.Add(24 * time.Hour)
		for _, n := range nodes[:60] {
			e.upload(box, n.Name, "scrambled", "replace")
		}
		e.upload(box, nodes[6].Name, "scrambled twice", "replace")
		e.trashAll(items[60:90])
		e.trash(sub)
	})
	*now = now.Add(time.Hour)
	photo := e.upload(e.root, "photo.jpg", "came since", "")
	e.upload(box, nodes[0].Name, "written by hand since", "replace")
	e.trashAll(items[100:101]) // by hand
	a := e.alarm()
	if a == nil || a.Changed != 59 || a.Deleted != 50 {
		t.Fatalf("%+v", a)
	}
	plan, err := e.d.UndoAlarm(e.ctx, e.user.ID, a.To, false)
	if err != nil || len(plan.Items) != 59+30+1 {
		t.Fatalf("%d items, %v", len(plan.Items), err)
	}
	if got := e.read(nodes[1].ID); got != "scrambled" {
		t.Fatalf("looking changed it: %q", got)
	}
	if none, err := e.d.UndoAlarm(e.ctx, e.user.ID, a.From-1, true); err != nil || len(none.Items) != 0 {
		t.Fatalf("beyond what was shown: %+v %v", none, err)
	}
	done, err := e.d.UndoAlarm(e.ctx, e.user.ID, a.To, true)
	if err != nil || done.Failed != 0 {
		t.Fatalf("%+v %v", done, err)
	}
	for i, n := range nodes[1:90] {
		want := fmt.Sprintf("f %d", i+1)
		if n.ID == nodes[5].ID {
			want = "an honest change"
		}
		if got := e.read(n.ID); got != want {
			t.Fatalf("%s: %q", n.Name, got)
		}
	}
	if got := e.read(nodes[0].ID); got != "written by hand since" {
		t.Fatalf("a file changed by hand since: %q", got)
	}
	if got := e.read(photo.ID); got != "came since" {
		t.Fatalf("a photo that came since: %q", got)
	}
	if len(e.names(sub)) != 20 || len(e.names(box)) != 119 {
		t.Fatalf("%d in Sub, %d in Box", len(e.names(sub)), len(e.names(box)))
	}
	if a := e.alarm(); a != nil {
		t.Fatalf("put right, and still: %+v", a)
	}
	// What the files held meanwhile is a version.
	if v, err := e.d.Versions(e.ctx, e.user.ID, nodes[1].ID); err != nil || len(v) != 2 {
		t.Fatalf("%+v %v", v, err)
	}
}

// What went, came back and went again is warned of once more, and put away whole; and what the person then deletes by
// hand is not the program's doing.
func TestAlarmOfFilesThatWentTwice(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, _ := e.many(60, box, "f")
	*now = now.Add(time.Hour)
	fresh := func() (items []drive.TrashItem) {
		for _, n := range nodes {
			got, err := e.d.Get(e.ctx, e.user.ID, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, drive.TrashItem{ID: got.ID, Rev: got.Rev})
		}
		return items
	}
	back := func() {
		*now = now.Add(time.Minute)
		a := e.alarm()
		if a == nil {
			t.Fatal("no warning")
		}
		if done, err := e.d.UndoAlarm(e.ctx, e.user.ID, a.To, true); err != nil || len(done.Items) != 60 || done.Failed != 0 {
			t.Fatal(done.Failed, len(done.Items), err)
		}
		*now = now.Add(time.Minute)
	}
	e.through("desktop:laptop", func() { e.trashAll(fresh()) })
	back()
	e.through("desktop:laptop", func() { e.trashAll(fresh()) })
	second := now.UnixMilli()
	if a := e.alarm(); a == nil || a.Deleted != 60 || a.From != second || a.To != second {
		t.Fatalf("the second time: %+v, want at %d", a, second)
	}
	back()
	e.trashAll(fresh())
	if a := e.alarm(); a != nil {
		t.Fatalf("one's own hand warned of: %+v", a)
	}
}

// Files changed again and again: "That was me" puts them away with their last change.
func TestAlarmSeenTakesTheLastChange(t *testing.T) {
	e, now := alarmEnv(t)
	box := e.mkdir(e.root, "Box")
	nodes, _ := e.many(60, box, "f")
	*now = now.Add(time.Hour)
	e.through("desktop:laptop", func() {
		for _, text := range []string{"once", "twice"} {
			for _, n := range nodes {
				e.upload(box, n.Name, text, "replace")
			}
			*now = now.Add(time.Minute)
		}
	})
	a := e.alarm()
	if a == nil || a.Changed != 60 {
		t.Fatalf("%+v", a)
	}
	if err := e.d.AlarmSeen(e.ctx, e.user.ID, a.To); err != nil {
		t.Fatal(err)
	}
	if a := e.alarm(); a != nil {
		t.Fatalf("said again: %+v", a)
	}
}
