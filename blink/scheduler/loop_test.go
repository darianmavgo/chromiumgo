package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestVirtualTimersSkipAhead(t *testing.T) {
	l := New(true)
	var log []string
	l.SetTimer(100*time.Millisecond, false, func() { log = append(log, "b@"+l.Now().String()) })
	l.SetTimer(10*time.Millisecond, false, func() { log = append(log, "a@"+l.Now().String()) })
	cancel := l.SetTimer(50*time.Millisecond, false, func() { log = append(log, "cancelled") })
	l.ClearTimer(cancel)
	l.SetTimer(10*time.Millisecond, false, func() { log = append(log, "a2") }) // same due: FIFO
	start := time.Now()
	if err := l.Settle(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("virtual settle slept")
	}
	if got := strings.Join(log, " "); got != "a@10ms a2 b@100ms" {
		t.Fatalf("order %q", got)
	}
	if l.Now() != 100*time.Millisecond {
		t.Fatalf("clock stops when idle: %v", l.Now())
	}
}

func TestSettleBudgetAndIntervals(t *testing.T) {
	l := New(true)
	n := 0
	var id int
	id = l.SetTimer(100*time.Millisecond, true, func() {
		n++
		if n == 100 {
			l.ClearTimer(id)
		}
	})
	if err := l.Settle(context.Background(), 450*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if n != 4 || l.Now() != 450*time.Millisecond {
		t.Fatalf("interval ran %d times, clock %v", n, l.Now())
	}
	l.ClearTimer(id)
	if err := l.Settle(context.Background(), time.Hour); err != nil || n != 4 {
		t.Fatalf("cleared interval ran: %d", n)
	}
}

func TestZeroDelayChainsAreClamped(t *testing.T) {
	l := New(true)
	n := 0
	var tick func()
	tick = func() {
		n++
		l.SetTimer(0, false, tick)
	}
	l.SetTimer(0, false, tick)
	if err := l.Settle(context.Background(), 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	// Five unclamped, then one every 4ms for ~100ms.
	if n < 20 || n > 40 {
		t.Fatalf("chain ran %d times", n)
	}
}

func TestFramesAndOnFrame(t *testing.T) {
	l := New(true)
	var times []time.Duration
	frames := 0
	l.OnFrame = func(time.Duration) { frames++ }
	var step func(now time.Duration)
	step = func(now time.Duration) {
		times = append(times, now)
		if len(times) < 3 {
			l.RequestFrame(step)
		}
	}
	l.RequestFrame(step)
	id := l.RequestFrame(func(time.Duration) { t.Error("cancelled frame ran") })
	l.CancelFrame(id)
	if err := l.Settle(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if len(times) != 3 || frames != 3 || times[1]-times[0] != FrameInterval {
		t.Fatalf("frames %v onframe %d", times, frames)
	}
}

func TestGoCompletesBeforeClockMoves(t *testing.T) {
	l := New(true)
	var log []string
	l.Go(func() func() {
		time.Sleep(20 * time.Millisecond)
		return func() { log = append(log, "loaded@"+l.Now().String()) }
	})
	l.SetTimer(time.Millisecond, false, func() { log = append(log, "timer") })
	if l.InFlight() != 1 {
		t.Fatal("in flight")
	}
	if err := l.Settle(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log, " "); got != "loaded@0s timer" {
		t.Fatalf("%q", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	l.Go(func() func() { time.Sleep(time.Second); return nil })
	if err := l.Settle(ctx, time.Second); err == nil {
		t.Fatal("ctx should bound the real wait")
	}
}

func TestPostFromGoroutineAndQueue(t *testing.T) {
	l := New(false)
	done := make(chan struct{})
	ran := 0
	go func() {
		l.Post(func() { ran++; l.Queue(func() { ran++ }) })
		close(done)
	}()
	<-done
	select {
	case <-l.Wake():
	case <-time.After(time.Second):
		t.Fatal("no wake")
	}
	if !l.RunReady() || ran != 2 {
		t.Fatalf("ran %d", ran)
	}
	if l.RunReady() {
		t.Fatal("nothing left")
	}
}

func TestRealClockSettleSleeps(t *testing.T) {
	l := New(false)
	fired := false
	l.SetTimer(20*time.Millisecond, false, func() { fired = true })
	start := time.Now()
	if err := l.Settle(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if !fired || time.Since(start) < 15*time.Millisecond {
		t.Fatalf("fired=%v after %v", fired, time.Since(start))
	}
	if _, ok := l.NextDue(); ok {
		t.Fatal("nothing due")
	}
}
