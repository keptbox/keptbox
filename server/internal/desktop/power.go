package desktop

import (
	"context"
	"time"
)

// power is what is known of the computer's battery, with Client.mu held.
type power struct {
	onBattery func() bool   // the system's answer
	every     time.Duration // between looks
	resting   bool          // nothing goes for now
	anyway    bool          // the person said to go on; until it is plugged in again
}

// HasBattery says whether this computer can run on a battery.
func HasBattery() bool { has, _ := battery(); return has }

func (p *power) goOn() {
	if p.resting {
		p.resting, p.anyway = false, true
	}
}

// held says whether nothing is to go: the person paused it, or it rests on battery. With mu held.
func (c *Client) held() bool { return c.s.Paused || c.power.resting }

// SetRestOnBattery keeps whether nothing goes while the computer runs on its battery.
func (c *Client) SetRestOnBattery(on bool) error {
	c.mu.Lock()
	was := c.s.RestOnBattery
	c.s.RestOnBattery = on
	err := c.save()
	if err != nil {
		c.s.RestOnBattery = was
	}
	c.power.anyway = false
	c.mu.Unlock()
	c.lookAtPower()
	return err
}

// lookAtPower rests or goes on, as the setting and the battery say.
func (c *Client) lookAtPower() {
	c.mu.Lock()
	wanted, ask := c.s.RestOnBattery, c.power.onBattery
	c.mu.Unlock()
	on := wanted && ask()
	c.mu.Lock()
	if !on {
		c.power.anyway = false
	}
	rest := on && !c.power.anyway && c.s.RestOnBattery
	changed := rest != c.power.resting
	c.power.resting = rest
	if changed && rest && c.cancelPass != nil {
		c.cancelPass() // a big file goes on later from where it was
	}
	c.mu.Unlock()
	if !changed {
		return
	}
	c.set(func(s *Status) { s.State = c.stateNow() })
	c.marksChanged(c.roots()...)
	if !rest {
		c.SyncNow()
	}
}

// watchPower looks now and then, and asks the system only while the person wants it.
func (c *Client) watchPower(ctx context.Context) {
	tick := time.NewTicker(c.power.every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.lookAtPower()
		}
	}
}
