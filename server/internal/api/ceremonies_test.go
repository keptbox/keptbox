package api

import (
	"testing"
	"time"
)

// Anyone may ask for a passkey's question: there is an end to how many are kept, and an answered or a passed
// one does not cost a look at all the others (the review before the release, N4).
func TestPasskeyQuestionsAreBounded(t *testing.T) {
	var two ceremonies // two people at the same time: neither has to begin anew
	one, other := two.put(ceremony{userID: "one", expires: time.Now().Add(time.Minute)}), two.put(ceremony{userID: "other", expires: time.Now().Add(time.Minute)})
	for id, who := range map[string]string{one: "one", other: "other"} {
		if cer, ok := two.take(id); !ok || cer.userID != who {
			t.Errorf("%s: %+v %v", who, cer, ok)
		}
	}
	var c ceremonies
	for range mostCeremonies + 50 {
		c.put(ceremony{expires: time.Now().Add(5 * time.Minute)})
	}
	if len(c.m) > mostCeremonies {
		t.Errorf("%d kept", len(c.m))
	}
	last := c.put(ceremony{userID: "me", expires: time.Now().Add(5 * time.Minute)})
	if cer, ok := c.take(last); !ok || cer.userID != "me" {
		t.Error("the newest is gone")
	}
	passed := c.put(ceremony{expires: time.Now().Add(-time.Second)})
	if _, ok := c.take(passed); ok {
		t.Error("a passed one is still good")
	}
	c.put(ceremony{expires: time.Now().Add(-time.Second)})
	c.swept = time.Now().Add(-sweepEvery)
	was := len(c.m)
	c.put(ceremony{expires: time.Now().Add(time.Minute)})
	if len(c.m) != was {
		t.Errorf("%d, then %d: what passed stays", was, len(c.m))
	}
}
