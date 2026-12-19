package websrv

import (
	"context"
	"sync"
	"time"
)

// anchorPollInterval is how often a server looks up Config.Anchor, on every operating system.
const anchorPollInterval = 2 * time.Second

// inFlight counts the authenticated requests and sessions in flight: a request from the token
// guard to its flushed response, a session from the token guard to its handler's return. A
// route with IsQuiet is never counted. A nil *inFlight counts nothing.
type inFlight struct {
	mu    sync.Mutex
	count int
	// settled counts the returns of count to zero, so the lifecycle tells a quiet spell that
	// started after its clock was armed from the one the clock already runs for.
	settled uint64
	// changed holds one signal after any change; a change while it is full adds nothing, so the
	// reader reads the state after taking the signal.
	changed chan struct{}
}

// newInFlight returns a counter with nothing in flight.
func newInFlight() *inFlight {
	return &inFlight{changed: make(chan struct{}, 1)}
}

// begin counts one more request or session in flight and returns the func that ends it. That
// func ends it once, however often it is called.
func (f *inFlight) begin() func() {
	if f == nil {
		return func() {}
	}
	f.mu.Lock()
	f.count++
	f.mu.Unlock()
	f.signal()
	return sync.OnceFunc(f.end)
}

// end counts one fewer in flight.
func (f *inFlight) end() {
	f.mu.Lock()
	f.count--
	if f.count == 0 {
		f.settled++
	}
	f.mu.Unlock()
	f.signal()
}

// signal tells the lifecycle the count changed, without waiting for it.
func (f *inFlight) signal() {
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

// state returns how many are in flight and how often the count has returned to zero.
func (f *inFlight) state() (int, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.count, f.settled
}

// lifecycle decides when a server ends of its own accord: Idle once config.Idle passes with
// nothing in flight, AnchorGone once config.Anchor is gone or its PID carries another start
// stamp. It reads the clock and the process table through d.
type lifecycle struct {
	config Config
	work   *inFlight
	d      deps
	// idle delivers when the idle clock runs out; nil while work is in flight.
	idle <-chan time.Time
	// armedAt is work's settled count when idle was armed.
	armedAt uint64
	// poll delivers when the anchor is due to be looked up; nil without an anchor.
	poll <-chan time.Time
}

// newLifecycle arms the idle clock and, when config has an anchor, the first anchor poll. Serve
// calls it right before Announce, so the clock starts there.
func newLifecycle(config Config, work *inFlight, d deps) *lifecycle {
	l := &lifecycle{config: config, work: work, d: d, idle: d.after(config.Idle)}
	if config.Anchor != nil {
		l.poll = d.after(anchorPollInterval)
	}
	return l
}

// run waits for the server to end of its own accord and returns why: Idle or AnchorGone. When
// ctx ends first it returns Stopped.
func (l *lifecycle) run(ctx context.Context) Reason {
	for {
		select {
		case <-ctx.Done():
			return Stopped
		case <-l.work.changed:
			l.follow()
		case <-l.idle:
			if l.isStillIdle() {
				return Idle
			}
			l.idle = nil
			l.follow()
		case <-l.poll:
			if l.isAnchorGone() {
				return AnchorGone
			}
			l.poll = l.d.after(anchorPollInterval)
		}
	}
}

// follow stops the idle clock while work is in flight and arms it afresh, for the whole of
// config.Idle, after work returned to zero since it was last armed.
func (l *lifecycle) follow() {
	count, settled := l.work.state()
	switch {
	case count > 0:
		l.idle = nil
	case settled != l.armedAt:
		l.idle = l.d.after(l.config.Idle)
		l.armedAt = settled
	}
}

// isStillIdle reports whether nothing is in flight and nothing has come and gone since the idle
// clock was armed, so a clock that ran out while a request began does not end the server.
func (l *lifecycle) isStillIdle() bool {
	count, settled := l.work.state()
	return count == 0 && settled == l.armedAt
}

// isAnchorGone reports whether config.Anchor's PID is gone from the process table or carries
// another start stamp. The PID and the stamp are compared, never the name.
func (l *lifecycle) isAnchorGone() bool {
	anchor := l.config.Anchor
	current, isFound := l.d.lookup(anchor.PID)
	return !isFound || current.PID != anchor.PID || current.Started != anchor.Started
}
