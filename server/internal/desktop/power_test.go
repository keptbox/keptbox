package desktop_test

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// On battery nothing goes when the person wants it so; plugged in it goes on by itself, and Resume goes on at once.
func TestItRestsOnBattery(t *testing.T) {
	w := newWorld(t)
	var battery atomic.Bool
	c := running(t, w, nil, func(c *desktop.Client) { c.SetPower(battery.Load) })
	put := func(name string) { os.WriteFile(filepath.Join(w.local, name), []byte(name), 0o644) }
	resting := func() bool { st := c.Status(); return st.Resting && st.State == desktop.Paused }
	eventually(t, "up to date", func() bool { return c.Status().State == desktop.Idle && !c.Status().Last.IsZero() })

	battery.Store(true)
	put("a.txt")
	eventually(t, "sent on battery, not asked to rest", func() bool { return len(w.there()) == 1 })

	if err := c.SetRestOnBattery(true); err != nil || !resting() || c.Settings().Paused {
		t.Fatalf("%v %+v", err, c.Status())
	}
	put("b.txt")
	time.Sleep(2500 * time.Millisecond) // past the look two seconds after a change
	if len(w.there()) != 1 || !resting() {
		t.Fatal("sent while it rests")
	}
	battery.Store(false)
	eventually(t, "plugged in, sent", func() bool { return len(w.there()) == 2 })
	eventually(t, "up to date", func() bool { st := c.Status(); return !st.Resting && st.State == desktop.Idle })

	battery.Store(true)
	eventually(t, "resting again", resting)
	put("c.txt")
	c.Pause(false)
	eventually(t, "sent, the person wants it now", func() bool { return len(w.there()) == 3 })
	time.Sleep(100 * time.Millisecond)
	if c.Status().Resting {
		t.Fatal("rests again though told to go on")
	}
	battery.Store(false)
	time.Sleep(100 * time.Millisecond)
	battery.Store(true)
	eventually(t, "resting after the next unplugging", resting)
	if err := c.SetRestOnBattery(false); err != nil || resting() {
		t.Fatalf("%v: still resting with the setting off", err)
	}
}

func TestStartedOnBatteryItRestsAtOnce(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(filepath.Join(w.local, "a.txt"), []byte("a"), 0o644)
	c := running(t, w, nil, func(c *desktop.Client) {
		c.SetPower(func() bool { return true })
		c.SetRestOnBattery(true)
	})
	c.PauseFor(300 * time.Millisecond) // the end of a pause is not the person saying to go on
	eventually(t, "the pause is over", func() bool { return !c.Settings().Paused })
	time.Sleep(time.Second)
	if st := c.Status(); !st.Resting || st.State != desktop.Paused || len(w.there()) != 0 {
		t.Fatalf("%+v", st)
	}
	if err := c.SignOut(); err != nil || !c.Settings().RestOnBattery {
		t.Fatalf("%v: the computer's own choice went with the account", err)
	}
}
