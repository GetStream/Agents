package policy

import (
	"context"
	_ "embed"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/redisscript"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

//go:embed reserve.lua
var reserveSource string

var reserveScript = redisscript.New(reserveSource)

// reserveTimeout bounds a reservation's round trip to the shared Redis. It is half of
// flushTimeout because a call waits on it before its work starts.
const reserveTimeout = flushTimeout / 2

// reasonHoldsUnchecked is the refusal of a reservation the shared Redis did not answer in time.
const reasonHoldsUnchecked = "holds_unchecked"

// sharedCheck is a reservation of an organization with no paid credit while the shared Redis
// checks it: the hold already counted here, with its amount and expiry as they were then, the
// balance less this router's other holds, the hold it replaced, and the flush pass in flight that
// carries the same usage id, if any.
type sharedCheck struct {
	key         string
	id          uuid.UUID
	held        *hold
	micros      int64
	expires     time.Time
	room        int64
	previous    *hold
	previousIn  *account
	previousKey string
	after       <-chan struct{}
}

// checksShared reports whether a reservation of an organization with no paid credit is checked
// against every router's holds in the shared Redis. Its balance is a hard edge, so two routers
// must never both pass on the same money.
func (m *money) checksShared() bool {
	return m.settings.Holds != nil && m.settings.Mode != config.LimitsShadow
}

// startCheck notes, under m.mu, that the hold of c.id waits on the shared Redis, so no flush
// takes it meanwhile.
func (m *money) startCheck(c sharedCheck) *sharedCheck {
	if m.checking == nil {
		m.checking = map[uuid.UUID]int{}
	}
	m.checking[c.id]++
	// A Settle may change the hold while the check runs, so the script is sent what it was now.
	c.micros, c.expires = c.held.micros, c.held.expires
	c.after = m.flushing[c.id]
	return &c
}

// checkShared runs the reservation's check in the shared Redis, once a flush pass that carries
// the same usage id has landed, so that pass cannot write an older amount over it. When Redis
// admits it, the hold stays as counted. When Redis refuses it or does not answer within
// reserveTimeout, the hold is given back as a refused reservation is, and the reason and the
// refusal are returned.
func (m *money) checkShared(c *sharedCheck) (string, error) {
	ctx, cancel := context.WithTimeout(m.ctx, reserveTimeout)
	defer cancel()
	hash := HoldKey(usage.SubjectRef{OrganizationID: limitsOrganization(c.key), Subject: usage.SubjectOrganization})
	var written bool
	var err error
	if c.after != nil {
		select {
		case <-c.after:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	if err == nil {
		written, err = m.reserveShared(ctx, hash, c)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.checking[c.id]--; m.checking[c.id] <= 0 {
		delete(m.checking, c.id)
	}
	// The script may have written the field even when no answer came back, so the next flush
	// deletes it or writes what this router holds.
	if m.shared == nil {
		m.shared = map[uuid.UUID][]string{}
	}
	if !slices.Contains(m.shared[c.id], hash) {
		m.shared[c.id] = append(m.shared[c.id], hash)
	}
	if err == nil && written {
		return "", nil
	}
	if err != nil && m.refusals.Due(c.key+"\x00"+reasonHoldsUnchecked, logEvery) {
		m.enforcer.logger.Warn("could not check a reservation against the other routers' holds, so it was refused",
			append(who(c.key), "error", err)...)
	}
	m.giveBack(c)
	if err != nil {
		return reasonHoldsUnchecked, errUnshared
	}
	return reasonNoCredit, errNoBalance
}

// giveBack takes, under m.mu, a refused reservation's hold back and puts back the one it
// replaced, unless the hold was settled, released or replaced while the check ran.
func (m *money) giveBack(c *sharedCheck) {
	acct := m.accounts[c.key]
	if acct == nil || acct.holds[c.id] != c.held || c.held.settled {
		return
	}
	now := time.Now()
	acct.count(c.held, -1)
	delete(acct.holds, c.id)
	if c.previous == nil {
		delete(m.holdOf, c.id)
		m.touch(c.key, c.id, now)
		return
	}
	c.previousIn.holds[c.id] = c.previous
	c.previousIn.count(c.previous, 1)
	m.holdOf[c.id] = c.previousKey
	m.touch(c.previousKey, c.id, now)
}

// reserveShared runs reserve.lua for the hold, and says whether it was written.
func (m *money) reserveShared(ctx context.Context, hash string, c *sharedCheck) (bool, error) {
	value := shareValue(c.micros, c.expires, time.Now())
	answered, err := reserveScript.Exec(ctx, m.settings.Holds, []string{hash},
		[]string{m.instance, c.id.String(), value, strconv.FormatInt(c.room, 10)}).AsIntSlice()
	if err != nil {
		return false, err
	}
	if len(answered) != 2 {
		return false, errors.New("policy: the reserve script answered " + strconv.Itoa(len(answered)) + " values")
	}
	return answered[0] == 1, nil
}
