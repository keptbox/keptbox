package drive

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// A warning when many files change or go in a short time (ADR 0070): what malware on a computer that syncs, a
// script gone wrong or a member of a shared folder does to them. KeptBox stops nothing and brings nothing back by
// itself: it says so, with the moment before it, for Rewind. What the person does by hand is not counted, as they
// see it happen, and it has its own way back.

type viaKey struct{}

// Through says that what is done with this context is not done by the person's own hand, in the web or the app, but
// by a program for them: "desktop:laptop", "webdav", "link", or "disk" for what is found changed on the disk.
func Through(ctx context.Context, what string) context.Context {
	return context.WithValue(ctx, viaKey{}, what)
}

// viaOf is through what a change to the owner's files comes: a program, else a member of a shared folder, else
// nothing, the owner's own hand.
func viaOf(ctx context.Context, owner string) string {
	if v, _ := ctx.Value(viaKey{}).(string); v != "" {
		return v
	}
	if a := actorOf(ctx, owner); a != owner {
		return "member:" + a
	}
	return ""
}

const (
	alarmWithin = time.Hour
	alarmMost   = 200 // so many files in that time always say so
	alarmLeast  = 50  // and so few never do
	alarmPart   = 0.3 // between the two, when they are this much of all one has
	alarmBack   = 7 * 24 * time.Hour
)

// Alarm is many files changed or gone in a short time, not by the person's own hand.
type Alarm struct {
	From    int64      `json:"from"` // the first of them, in Unix milliseconds; Rewind goes to just before it
	To      int64      `json:"to"`   // the last
	Changed int        `json:"changed"`
	Deleted int        `json:"deleted"`
	Via     []AlarmVia `json:"via"` // through what, the most first
}

// AlarmVia is one way they came.
type AlarmVia struct {
	Kind  string `json:"kind"`           // desktop, webdav, link, member or disk
	Name  string `json:"name,omitempty"` // of the computer or the member
	Files int    `json:"files"`
}

type alarmChange struct {
	seq, at, files, rev int64
	node, via           string
	gone                bool
	still               bool  // a folder in the trash: what is in it still counts among all one has
	last                int64 // when it last did so in the stretch warned of
}

// Alarm is what the person has not seen yet of the last week; nil when there is nothing to warn of.
func (d *Drive) Alarm(ctx context.Context, userID string) (*Alarm, error) {
	hot, err := d.alarming(ctx, userID)
	if err != nil || len(hot) == 0 {
		return nil, err
	}
	return d.alarmOf(ctx, hot)
}

// UndoAlarm makes the files the warning speaks of as they were just before it: those that went come back, those that
// changed have their old contents, and what they held meanwhile stays as a version. Nothing else is touched: not a
// photo that came since, and not a file the person has changed by hand after it. It is worked out anew, up to the
// last change the person was shown; without apply, it only says what it would do.
func (d *Drive) UndoAlarm(ctx context.Context, userID string, to int64, apply bool) (Rollback, error) {
	none := Rollback{Items: []RollbackItem{}, Unknown: []Node{}}
	hot, err := d.alarming(ctx, userID)
	if err != nil || len(hot) == 0 {
		return none, err
	}
	plan := none
	for _, c := range hot {
		if c.at > to {
			continue
		}
		n, err := d.node(ctx, d.db, userID, c.node)
		if errors.Is(err, ErrNotFound) {
			continue // gone for good
		}
		if err != nil {
			return none, err
		}
		if c.gone {
			if n.TrashedAt != nil {
				plan.Items = append(plan.Items, RollbackItem{Node: n, Action: "restore"})
			}
			continue
		}
		// What it held is kept under the revision it had, and the change made the next one: no clock says which.
		var id, held string
		err = d.db.QueryRowContext(ctx, `SELECT id, content_hash FROM node_versions WHERE node_id = ? AND rev = ?`, n.ID, c.rev-1).Scan(&id, &held)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			plan.Unknown = append(plan.Unknown, n)
		case err != nil:
			return none, err
		case n.ContentHash == nil || *n.ContentHash != held:
			plan.Items = append(plan.Items, RollbackItem{Node: n, Action: "version", Version: id})
		}
	}
	// Folders first: what went on its own before its folder did goes back into it.
	slices.SortStableFunc(plan.Items, func(a, b RollbackItem) int {
		switch {
		case a.Node.IsDir() == b.Node.IsDir():
			return 0
		case a.Node.IsDir():
			return -1
		}
		return 1
	})
	if apply {
		return d.carryOut(ctx, userID, plan), nil
	}
	return plan, nil
}

// alarming are the changes there is to warn of, oldest first.
func (d *Drive) alarming(ctx context.Context, userID string) ([]alarmChange, error) {
	var seen int64
	if err := d.db.QueryRowContext(ctx, `SELECT alarm_seen FROM users WHERE id = ?`, userID).Scan(&seen); err != nil {
		return nil, err
	}
	since := max(seen, d.now().Add(-alarmBack).UnixMilli())
	var files sql.NullInt64
	const which = ` FROM change_log c WHERE c.owner_id = ? AND c.via <> '' AND c.at > ? AND c.op IN ('update', 'trash', 'purge') AND c.quiet = 0`
	if err := d.db.QueryRowContext(ctx, `SELECT sum(c.files)`+which, userID, since).Scan(&files); err != nil || files.Int64 < alarmLeast {
		return nil, err
	}
	changes, err := d.alarmChanges(ctx, userID, since, which)
	if err != nil {
		return nil, err
	}
	need := int64(alarmMost)
	if sumOf(changes) >= alarmLeast {
		var all int64
		if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE owner_id = ? AND kind = 'file' AND trashed_at IS NULL`, userID).Scan(&all); err != nil {
			return nil, err
		}
		for _, c := range changes {
			if c.gone && !c.still {
				all += c.files // there before
			}
		}
		need = min(alarmMost, max(alarmLeast, int64(float64(all)*alarmPart)))
	}
	return alarmParts(changes, need), nil
}

// AlarmSeen puts away the warning, for everything up to a moment.
func (d *Drive) AlarmSeen(ctx context.Context, userID string, to int64) error {
	to = min(to, d.now().UnixMilli())
	_, err := d.db.ExecContext(ctx, `UPDATE users SET alarm_seen = ? WHERE id = ? AND alarm_seen < ?`, to, userID, to)
	return err
}

// alarmChanges are the changes themselves, oldest first. What went to the trash and came back is none, also when it
// went again later (that is a change of its own), and neither is a file the person has put right by hand since.
func (d *Drive) alarmChanges(ctx context.Context, userID string, since int64, which string) ([]alarmChange, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT c.seq, c.at, c.files, c.node_id, c.rev, c.via, c.op, COALESCE(n.kind, '') FROM change_log c LEFT JOIN nodes n ON n.id = c.node_id`+
		strings.TrimPrefix(which, ` FROM change_log c`)+` AND (c.op <> 'trash' OR n.id IS NULL OR n.trashed_at IS NOT NULL) ORDER BY c.at, c.seq`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []alarmChange
	var trashed []bool
	first := int64(math.MaxInt64)
	for rows.Next() {
		var c alarmChange
		var op, kind string
		if err := rows.Scan(&c.seq, &c.at, &c.files, &c.node, &c.rev, &c.via, &op, &kind); err != nil {
			return nil, err
		}
		c.gone, c.still = op != "update", kind == "dir"
		out, trashed, first = append(out, c), append(trashed, op == "trash"), min(first, c.seq)
	}
	if err := rows.Err(); err != nil || len(out) == 0 {
		return nil, err
	}
	rows.Close()
	byHand, back, err := d.putRight(ctx, userID, first)
	if err != nil {
		return nil, err
	}
	left := out[:0]
	for i, c := range out {
		if !c.gone && byHand[c.node] > c.seq || trashed[i] && back[c.node] > c.seq {
			continue
		}
		left = append(left, c)
	}
	return left, nil
}

// putRight is when the person last changed a file by hand, and when one last came back from the trash, in the order of
// the log, after its row first: a log of years is not read through for the last week's.
func (d *Drive) putRight(ctx context.Context, userID string, first int64) (byHand, back map[string]int64, err error) {
	rows, err := d.db.QueryContext(ctx, `SELECT node_id, op, max(seq) FROM change_log WHERE owner_id = ? AND seq > ? AND (op = 'restore' OR op = 'update' AND via = '') GROUP BY node_id, op`, userID, first)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byHand, back = map[string]int64{}, map[string]int64{}
	for rows.Next() {
		var id, op string
		var seq int64
		if err := rows.Scan(&id, &op, &seq); err != nil {
			return nil, nil, err
		}
		if op == "restore" {
			back[id] = seq
		} else {
			byHand[id] = seq
		}
	}
	return byHand, back, rows.Err()
}

func sumOf(changes []alarmChange) (n int64) {
	for _, c := range changes {
		n += c.files
	}
	return n
}

// alarmParts are the changes that belong to a stretch in which, within alarmWithin, at least need files changed or went.
// A file counts once for changing and once for going, however often it did.
func alarmParts(changes []alarmChange, need int64) []alarmChange {
	type once struct {
		node string
		gone bool
	}
	key := func(c alarmChange) once { return once{c.node, c.gone} }
	times := map[once]int{} // in the hour looked at
	in := make([]bool, len(changes))
	first, sum, marked := 0, int64(0), 0
	for i, c := range changes {
		if times[key(c)]++; times[key(c)] == 1 {
			sum += c.files
		}
		for c.at-changes[first].at >= alarmWithin.Milliseconds() {
			if times[key(changes[first])]--; times[key(changes[first])] == 0 {
				sum -= changes[first].files
			}
			first++
		}
		if sum < need {
			continue
		}
		for k := max(first, marked); k <= i; k++ {
			in[k] = true
		}
		marked = i + 1
	}
	var out []alarmChange
	had := map[once]int{}
	for i, c := range changes {
		if !in[i] {
			continue
		}
		k, there := had[key(c)]
		if !there {
			k = len(out)
			had[key(c)] = k
			out = append(out, c)
		}
		out[k].last = c.at
	}
	return out
}

func (d *Drive) alarmOf(ctx context.Context, changes []alarmChange) (*Alarm, error) {
	a := &Alarm{From: changes[0].at}
	via := map[string]int{}
	for _, c := range changes {
		a.To = max(a.To, c.last) // a file changed again and again is one, and put away with its last time
		if c.gone {
			a.Deleted += int(c.files)
		} else {
			a.Changed += int(c.files)
		}
		via[c.via] += int(c.files)
	}
	for v, n := range via {
		kind, name, _ := strings.Cut(v, ":")
		if kind == "member" {
			id := name
			if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, id).Scan(&name); errors.Is(err, sql.ErrNoRows) {
				name = "" // an account that is gone
			} else if err != nil {
				return nil, err
			}
		}
		a.Via = append(a.Via, AlarmVia{Kind: kind, Name: name, Files: n})
	}
	slices.SortFunc(a.Via, func(x, y AlarmVia) int {
		if x.Files != y.Files {
			return y.Files - x.Files
		}
		return strings.Compare(x.Kind+x.Name, y.Kind+y.Name)
	})
	return a, nil
}

// filesIn is how many files a change is: a folder that goes takes all in it along.
func filesIn(ctx context.Context, q querier, n Node, op string) (int64, error) {
	if !n.IsDir() {
		return 1, nil
	}
	if op != "trash" && op != "purge" {
		return 0, nil
	}
	var files int64
	err := q.QueryRowContext(ctx, `WITH RECURSIVE t(id, kind) AS (
		SELECT id, kind FROM nodes WHERE id = ?
		UNION ALL
		SELECT n.id, n.kind FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL
	) SELECT count(*) FROM t WHERE kind = 'file'`, n.ID).Scan(&files)
	return files, err
}
