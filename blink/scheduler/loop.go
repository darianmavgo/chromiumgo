// Package scheduler is the page's event loop (Blink's main-thread
// scheduler, in miniature). It runs tasks, timers, animation frames, and
// the completions of work done on other goroutines, on the one goroutine
// that owns the page. It does not depend on JavaScript: image loads and
// other page work use it with scripting off.
//
// The clock is either real (an interactive window) or virtual. A virtual
// clock only moves when the loop has nothing ready to run, and then it
// jumps straight to the next timer or frame, so a headless render can
// "wait" for a page's timers without sleeping.
package scheduler

import (
	"container/heap"
	"context"
	"sync"
	"time"
)

// FrameInterval is the time between animation frames (60 Hz).
const FrameInterval = time.Second / 60

// Timers nested deeper than this are clamped to MinNestedDelay, as in the
// HTML timer initialization steps. It keeps setTimeout(f, 0) chains from
// spinning forever at one virtual instant.
const (
	maxNesting     = 5
	MinNestedDelay = 4 * time.Millisecond
)

// Loop is an event loop. Only Post and Go may be called from goroutines
// other than the owner's.
type Loop struct {
	mu     sync.Mutex
	posted []func()
	wake   chan struct{}
	// inflight counts Go work that has not been delivered yet.
	inflight int

	queue   []func()
	timers  timerHeap
	byID    map[int]*timer
	nextID  int
	seq     uint64
	nesting int

	frames    []frame
	frameIDs  int
	lastFrame time.Duration

	virtual bool
	vnow    time.Duration
	start   time.Time

	// OnFrame runs after the animation frame callbacks of each frame. A
	// page uses it for its rendering steps.
	OnFrame func(now time.Duration)
}

type timer struct {
	id       int
	due      time.Duration
	interval time.Duration
	repeat   bool
	nesting  int
	fn       func()
	seq      uint64
	index    int
	dead     bool
}

type frame struct {
	id int
	fn func(now time.Duration)
}

// New returns a loop. A virtual loop starts its clock at zero.
func New(virtual bool) *Loop {
	return &Loop{
		wake:    make(chan struct{}, 1),
		byID:    map[int]*timer{},
		virtual: virtual,
		start:   time.Now(),
	}
}

// Virtual reports whether the loop runs on virtual time.
func (l *Loop) Virtual() bool { return l.virtual }

// Now is the time since the loop started.
func (l *Loop) Now() time.Duration {
	if l.virtual {
		return l.vnow
	}
	return time.Since(l.start)
}

// Origin is the wall-clock time at which Now was zero.
func (l *Loop) Origin() time.Time { return l.start }

// Post queues fn from any goroutine and wakes the loop.
func (l *Loop) Post(fn func()) {
	l.mu.Lock()
	l.posted = append(l.posted, fn)
	l.mu.Unlock()
	l.signal()
}

func (l *Loop) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Wake is signaled when work is posted. A UI waits on it alongside its own
// events.
func (l *Loop) Wake() <-chan struct{} { return l.wake }

// Go runs work on a new goroutine and then runs the function it returns
// (if not nil) on the loop. The loop counts it as in flight until then, so
// Settle waits for it.
func (l *Loop) Go(work func() func()) {
	l.mu.Lock()
	l.inflight++
	l.mu.Unlock()
	go func() {
		var done func()
		defer func() {
			l.mu.Lock()
			l.inflight--
			l.posted = append(l.posted, func() {
				if done != nil {
					done()
				}
			})
			l.mu.Unlock()
			l.signal()
		}()
		done = work()
	}()
}

// InFlight is the number of Go calls whose completion has not run yet.
func (l *Loop) InFlight() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.inflight
	if len(l.posted) > 0 {
		n += len(l.posted)
	}
	return n
}

// Queue appends a task. Call it on the loop's goroutine.
func (l *Loop) Queue(fn func()) { l.queue = append(l.queue, fn) }

// SetTimer schedules fn after d, repeating every d when repeat is set. It
// returns an id for ClearTimer. Negative delays are zero.
func (l *Loop) SetTimer(d time.Duration, repeat bool, fn func()) int {
	if d < 0 {
		d = 0
	}
	nest := l.nesting + 1
	if nest > maxNesting && d < MinNestedDelay {
		d = MinNestedDelay
	}
	l.nextID++
	l.seq++
	t := &timer{id: l.nextID, due: l.Now() + d, interval: d, repeat: repeat, nesting: nest, fn: fn, seq: l.seq}
	l.byID[t.id] = t
	heap.Push(&l.timers, t)
	return t.id
}

// ClearTimer cancels a timer. Unknown ids are ignored.
func (l *Loop) ClearTimer(id int) {
	if t, ok := l.byID[id]; ok {
		t.dead = true
		delete(l.byID, id)
		if t.index >= 0 {
			heap.Remove(&l.timers, t.index)
		}
	}
}

// RequestFrame runs fn at the next animation frame with the frame time.
func (l *Loop) RequestFrame(fn func(now time.Duration)) int {
	l.frameIDs++
	l.frames = append(l.frames, frame{l.frameIDs, fn})
	return l.frameIDs
}

// CancelFrame cancels a frame callback.
func (l *Loop) CancelFrame(id int) {
	for i, f := range l.frames {
		if f.id == id {
			l.frames = append(l.frames[:i:i], l.frames[i+1:]...)
			return
		}
	}
}

// WantsFrame reports whether animation frame callbacks are waiting.
func (l *Loop) WantsFrame() bool { return len(l.frames) > 0 }

// RunReady runs posted work, queued tasks, and due timers without
// blocking. It reports whether anything ran.
func (l *Loop) RunReady() bool {
	ran := false
	for {
		l.mu.Lock()
		posted := l.posted
		l.posted = nil
		l.mu.Unlock()
		for _, fn := range posted {
			fn()
			ran = true
		}
		if len(l.queue) > 0 {
			q := l.queue
			l.queue = nil
			for _, fn := range q {
				fn()
			}
			ran = true
			continue
		}
		if t := l.dueTimer(); t != nil {
			l.fire(t)
			ran = true
			continue
		}
		if len(posted) == 0 {
			return ran
		}
	}
}

func (l *Loop) dueTimer() *timer {
	if len(l.timers) == 0 || l.timers[0].due > l.Now() {
		return nil
	}
	return heap.Pop(&l.timers).(*timer)
}

func (l *Loop) fire(t *timer) {
	if t.repeat {
		t.nesting++
		d := t.interval
		if t.nesting > maxNesting && d < MinNestedDelay {
			d = MinNestedDelay
		}
		l.seq++
		t.due, t.seq = l.Now()+d, l.seq
		heap.Push(&l.timers, t)
	} else {
		delete(l.byID, t.id)
	}
	prev := l.nesting
	l.nesting = t.nesting
	t.fn()
	l.nesting = prev
}

// Frame runs one animation frame: the requested callbacks, then OnFrame.
func (l *Loop) Frame() {
	now := l.Now()
	l.lastFrame = now
	cbs := l.frames
	l.frames = nil
	for _, f := range cbs {
		f.fn(now)
	}
	if l.OnFrame != nil {
		l.OnFrame(now)
	}
}

// NextDue is when the next timer or frame is due, if any. A real-time UI
// sleeps until then.
func (l *Loop) NextDue() (time.Duration, bool) {
	var next time.Duration
	ok := false
	if len(l.timers) > 0 {
		next, ok = l.timers[0].due, true
	}
	if len(l.frames) > 0 {
		f := l.lastFrame + FrameInterval
		if f < l.Now() {
			f = l.Now()
		}
		if !ok || f < next {
			next, ok = f, true
		}
	}
	return next, ok
}

// Pump is one turn of a real-time loop: it runs ready work, and a frame
// when one is requested and due.
func (l *Loop) Pump() {
	l.RunReady()
	if len(l.frames) > 0 && l.Now() >= l.lastFrame+FrameInterval {
		l.Frame()
		l.RunReady()
	}
}

// Settle runs the loop until it is idle or its clock passes budget from
// now. On a virtual clock, time skips ahead to the next timer or frame
// whenever nothing is ready. Work on other goroutines (Go) is waited for
// in real time, bounded by ctx, before the clock moves. Settle on a real
// clock sleeps instead of skipping.
func (l *Loop) Settle(ctx context.Context, budget time.Duration) error {
	end := l.Now() + budget
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if l.RunReady() {
			continue
		}
		l.mu.Lock()
		inflight := l.inflight
		l.mu.Unlock()
		// Work on other goroutines finishes before the clock moves: in
		// virtual time, the network is instantaneous.
		if inflight > 0 {
			if err := l.wait(ctx, 0, false); err != nil {
				return err
			}
			continue
		}
		next, ok := l.NextDue()
		if !ok {
			return nil // idle
		}
		if next > end {
			if l.virtual && l.vnow < end {
				l.vnow = end
			}
			return nil
		}
		if l.virtual {
			if next > l.vnow {
				l.vnow = next
			}
		} else if d := next - l.Now(); d > 0 {
			if err := l.wait(ctx, next, true); err != nil {
				return err
			}
		}
		if len(l.frames) > 0 && l.Now() >= l.lastFrame+FrameInterval {
			l.Frame()
		}
	}
}

func (l *Loop) wait(ctx context.Context, next time.Duration, timed bool) error {
	var tc <-chan time.Time
	if timed && !l.virtual {
		t := time.NewTimer(next - l.Now())
		defer t.Stop()
		tc = t.C
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.wake:
	case <-tc:
	}
	return nil
}

type timerHeap []*timer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if h[i].due != h[j].due {
		return h[i].due < h[j].due
	}
	return h[i].seq < h[j].seq
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *timerHeap) Push(x any) {
	t := x.(*timer)
	t.index = len(*h)
	*h = append(*h, t)
}
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	t.index = -1
	*h = old[:len(old)-1]
	return t
}
