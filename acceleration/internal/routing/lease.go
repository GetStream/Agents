package routing

import (
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/pricing"
)

// How a stream's lease is kept: LeaseTTL long, renewed every LeaseRenew, so a process that
// dies holds its streams' money at most LeaseTTL longer.
const (
	LeaseTTL   = 90 * time.Second
	LeaseRenew = 30 * time.Second
)

// Lease reserves what a minute of a stream may cost while it runs, so the other routers count the
// stream before its units are recorded. It holds one reservation under the stream's usage id,
// renews it every LeaseRenew and releases it when the stream ends. A stream that calls Used is
// also renewed as soon as it has used a minute, once for each minute it used. The lease's minute
// is not what pays for the units: each row the stream records is held at its own cost, under the
// row's usage id, until the ledgers count it, so what the stream spent already counts on top of
// the minute the lease holds. A refused renewal leaves the old hold in place until it expires and
// stops nothing by itself: Err returns why the last renewal was refused and Refusals counts the
// refusals in a row, so the stream can end on them. A nil Lease holds nothing.
type Lease struct {
	recorder *Recorder
	// holding is held while a minute is reserved or let go of, so a frame that reads why the
	// lease was refused never waits for it. It guards config.
	holding sync.Mutex
	config  ProviderConfig
	owner   Owner
	id      uuid.UUID
	minute  pricing.Quantities
	// attributes are what the stream's rows carry, so the minute is priced as they are.
	attributes map[string]string
	every      time.Duration
	ttl        time.Duration
	// settle records what the stream used since its last row, before each renewal but the
	// first while a minute of the model costs anything, so the renewal counts it. Nil records
	// nothing.
	settle func()

	mu      sync.Mutex
	refused error
	// used is how much of each meter the stream reported that no renewal has counted yet. When one
	// reaches the minute the lease holds, Used puts a wake-up in early, so keep starts the renewal
	// before the next tick.
	used  map[pricing.Meter]float64
	early chan struct{}
	// refusal, refusals and refusedSince are the last refusal of the run of them since a renewal
	// was last granted, how many there are and when the first was. One that could not be checked
	// is neither.
	refusal      error
	refusals     int
	refusedSince time.Time

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// StartLease reserves a minute of the stream named kind and id, as minute says it uses, on the
// provider for its owner, and keeps renewing it until Stop. A recorder that holds nothing, or a
// provider that bills nothing, leases nothing.
func StartLease(recorder *Recorder, config ProviderConfig, owner Owner, kind, id string, minute pricing.Quantities) *Lease {
	return startLease(recorder, config, owner, kind, id, minute, nil, LeaseRenew, LeaseTTL, nil)
}

// StartLeaseOf is StartLease for a stream whose rows carry attributes its price depends on,
// such as a sandbox's class.
func StartLeaseOf(recorder *Recorder, config ProviderConfig, owner Owner, kind, id string, minute pricing.Quantities, attributes map[string]string) *Lease {
	return startLease(recorder, config, owner, kind, id, minute, attributes, LeaseRenew, LeaseTTL, nil)
}

// StartLeaseEvery is StartLease renewing every every, for ttl each time, which calls settle
// (when not nil) before each renewal but the first while a minute of the model costs anything:
// a stream that records nothing until it ends records there what it used so far, so the
// renewal is refused once that spent the money.
func StartLeaseEvery(recorder *Recorder, config ProviderConfig, owner Owner, kind, id string, minute pricing.Quantities,
	every, ttl time.Duration, settle func(),
) *Lease {
	return startLease(recorder, config, owner, kind, id, minute, nil, every, ttl, settle)
}

func startLease(recorder *Recorder, config ProviderConfig, owner Owner, kind, id string, minute pricing.Quantities,
	attributes map[string]string, every, ttl time.Duration, settle func(),
) *Lease {
	if recorder == nil || !recorder.writer.records() || !recorder.billableFor(config, attributes) {
		return nil
	}
	if _, holds := recorder.moneyGate().(Reserver); !holds {
		return nil
	}
	l := &Lease{
		recorder: recorder, config: config, owner: owner, id: UsageID("lease", kind, id), minute: minute,
		attributes: maps.Clone(attributes), every: every, ttl: ttl, settle: settle, stop: make(chan struct{}), done: make(chan struct{}),
		used: map[pricing.Meter]float64{}, early: make(chan struct{}, 1),
	}
	l.renew()
	go l.keep()
	return l
}

func (l *Lease) keep() {
	defer close(l.done)
	ticker := time.NewTicker(l.every)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-l.early:
			ticker.Reset(l.every)
		case <-l.stop:
			return
		}
		l.mu.Lock()
		l.carryOver()
		l.mu.Unlock()
		// Before holding is taken: settle may wait on the stream's own lock, which is held
		// while Move takes holding.
		if l.settle != nil && l.bills() {
			l.settle()
		}
		l.renew()
	}
}

// carryOver takes the minute this renewal holds off what the stream used, and keeps the rest for
// the next renewal. A frame can hold several minutes of audio, so while a minute or more is left
// the next renewal starts at once too. l.mu is held.
func (l *Lease) carryOver() {
	// A wake-up still in early is for audio this renewal counts now. If it stayed, it would start
	// a second renewal right after this one with nothing new to count.
	select {
	case <-l.early:
	default:
	}
	for meter, used := range l.used {
		left := used - float64(l.minute[meter])
		if l.minute[meter] <= 0 || left <= 0 {
			delete(l.used, meter)
			continue
		}
		l.used[meter] = left
		if left >= float64(l.minute[meter]) {
			l.wake()
		}
	}
}

// Used adds what the stream used of a meter. Once what no renewal has counted yet reaches the
// minute the lease holds, the next renewal starts at once instead of at the next tick. A stream
// sent faster than real time is then refused soon after its credit runs out, not after two
// renewals of wall time. Used does not wait for the renewal.
func (l *Lease) Used(meter pricing.Meter, amount float64) {
	if l == nil {
		return
	}
	// The wake-up is sent with l.mu held, so it never lands after a renewal that already counted
	// this audio.
	l.mu.Lock()
	defer l.mu.Unlock()
	l.used[meter] += amount
	if l.minute[meter] > 0 && l.used[meter] >= float64(l.minute[meter]) {
		l.wake()
	}
}

// wake has keep start the next renewal at once. When early already holds a wake-up, that renewal
// is waiting to start and this one adds nothing. l.mu is held.
func (l *Lease) wake() {
	select {
	case l.early <- struct{}{}:
	default:
	}
}

// stat is a minute of the stream, as a row of it is priced.
func (l *Lease) stat() Stat {
	var minute Stat
	minute.Use(l.minute)
	for name, value := range l.attributes {
		minute.Attribute(name, value)
	}
	return minute
}

// bills reports whether a minute of the model the lease is on now costs anything: a stream on a
// free model or the customer's own key has nothing to settle before a renewal.
func (l *Lease) bills() bool {
	l.holding.Lock()
	defer l.holding.Unlock()
	return l.minuteCosts()
}

// minuteCosts reports whether a minute of the model the lease is on costs anything. holding is
// held.
func (l *Lease) minuteCosts() bool {
	return l.recorder.QuoteStat(l.config, l.stat()).CostMicros > 0
}

func (l *Lease) renew() {
	l.holding.Lock()
	defer l.holding.Unlock()
	err := l.recorder.ReserveStat(l.config, l.owner, l.id, l.stat(), l.ttl)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refused = err
	switch {
	case err == nil:
		l.refusal, l.refusals, l.refusedSince = nil, 0, time.Time{}
	case unchecked(err):
	default:
		if l.refusals == 0 {
			l.refusedSince = time.Now()
		}
		l.refusal = err
		l.refusals++
	}
}

// unchecked reports whether a refusal is of money that could not be checked, rather than of
// money that ran out.
func unchecked(err error) bool {
	var refusal interface{ Unchecked() bool }
	return errors.As(err, &refusal) && refusal.Unchecked()
}

// Move has the lease hold a minute of the model that took the stream over, from the next
// renewal, and nothing when it bills nothing. The refusals counted so far
// are kept, and forgotten when it bills nothing.
func (l *Lease) Move(config ProviderConfig) {
	if l == nil {
		return
	}
	l.holding.Lock()
	defer l.holding.Unlock()
	l.config = config
	if !l.minuteCosts() {
		l.recorder.Release(l.id)
		l.mu.Lock()
		l.refused, l.refusal, l.refusals, l.refusedSince = nil, nil, 0, time.Time{}
		l.mu.Unlock()
	}
}

// ID is the usage id the lease is held under.
func (l *Lease) ID() uuid.UUID {
	if l == nil {
		return uuid.Nil
	}
	return l.id
}

// Err is why the last renewal was refused, nil while the lease is held.
func (l *Lease) Err() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refused
}

// Refusals is why the last renewal refused was, and how many have been since one was last
// granted, with when the first was. A renewal whose money could not be checked neither counts
// nor ends the run.
func (l *Lease) Refusals() (last error, count int, since time.Time) {
	if l == nil {
		return nil, 0, time.Time{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refusal, l.refusals, l.refusedSince
}

// Stop ends the lease and lets go of its hold. Calling it twice lets go once.
func (l *Lease) Stop() {
	if l == nil {
		return
	}
	l.stopOnce.Do(func() {
		close(l.stop)
		<-l.done
		l.recorder.Release(l.id)
	})
}
