// Package wake runs the vendor wake-word/command spotter (spotter-host serve, which dlopens
// libyandex_evil.so) as a child process, so the blob never enters the daemon. The daemon feeds it
// raw mic frames on stdin and gets event lines on stdout plus the VQE-processed 16 kHz mono
// stream (vqe_0) on fd 3, and vqe_gain on fd 4 — in the VQE's call mode (CallMode) the
// intercom's uplink.
package wake

import (
	"bufio"
	"github.com/celebeing/yastationd/yastationd/internal/child"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The kinds of spotter events (Event.Kind): a wake word or a command phrase heard for certain,
// or nearly (a near miss: scored just under the threshold; the spotter's "SUBHIT" line).
const (
	KindWake        = "WAKE"
	KindCommand     = "CMD"
	KindNearWake    = "SUBHIT:WAKE"
	KindNearCommand = "SUBHIT:CMD"
)

// Event is one spotter line: WAKE/CMD (confirmed) or SUBHIT (near miss, Kind "SUBHIT:WAKE").
type Event struct {
	Kind   string
	At     time.Duration // position in the host's input stream
	Phrase string
	// VQE is the event's sample position in vqe_0 (the host's AT line), -1 when unknown (an older
	// spotter-host, SUBHIT). It anchors SubscribeVQEAt.
	VQE int64
	gen int // the child that reported it: positions restart with each one
}

const (
	feedQueue = 256             // raw 20 ms blocks (~5 s) buffered towards the child
	ringMax   = 4 * VQERate * 2 // 4 s of vqe_0 kept: pre-roll, and the audio before a WAKE reported late
	VQERate   = 16000           // vqe_0's sample rate (S16LE mono)
)

// Spotter supervises spotter-host serve. Feed and the VQE fan-out are safe for concurrent use.
type Spotter struct {
	Bin     string
	Args    []string // e.g. serve -a <wake model> -k <command model>
	Env     []string // LD_LIBRARY_PATH=/system/vendor/quasar/libs
	Log     *slog.Logger
	OnEvent func(Event)

	feed   atomic.Pointer[chan []byte] // set by Run; Feed (the mic's goroutine) drops frames before that
	stderr *child.Tail                 // the current child's stderr (Run's goroutine only)

	mu       sync.Mutex
	vqeSubs  map[int]func([]byte)
	callSubs map[int]func([]byte)
	next     int
	proc     *os.Process
	canMode  bool         // the child said "READY call-mode": it handles SIGUSR1/2 (else they kill it)
	callMode bool         // wanted; re-applied when the child restarts
	mode     atomic.Int32 // the VQE's communication mode as the child last reported it (lock-free: read from the fan-out)
	ring     []byte       // last ringMax bytes of vqe_0
	ringEnd  int64        // bytes of vqe_0 the current child has sent: the ring ends there
	gen      int          // the current child's number
	at       Event        // the last AT line, waiting for its event (stdout's goroutine only)
	running  bool
	drops    int
}

// Run supervises the child until stop closes, restarting it with backoff.
func (s *Spotter) Run(stop <-chan struct{}) {
	feed := make(chan []byte, feedQueue)
	s.feed.Store(&feed)
	child.Supervisor{Log: s.Log, What: "wake: spotter"}.Run(stop, func() (string, error) {
		err := s.runOnce(stop)
		return s.stderr.String(), err
	})
}

func (s *Spotter) runOnce(stop <-chan struct{}) error {
	cmd := exec.Command(s.Bin, s.Args...)
	cmd.Env = append(os.Environ(), s.Env...)
	s.stderr = child.NewTail(1024) // logged when the child exits: the vendor library's last words
	cmd.Stderr = s.stderr
	var feed chan []byte // nil (never ready) for a child run without Run
	if f := s.feed.Load(); f != nil {
		feed = *f
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	vr, vw, err := os.Pipe()
	if err != nil {
		return err
	}
	gr, gw, err := os.Pipe()
	if err != nil {
		vr.Close()
		vw.Close()
		return err
	}
	cmd.ExtraFiles = []*os.File{vw, gw} // fd 3, fd 4
	if err := cmd.Start(); err != nil {
		vr.Close()
		vw.Close()
		gr.Close()
		gw.Close()
		return err
	}
	vw.Close() // the child holds its ends
	gw.Close()
	s.mu.Lock()
	s.proc, s.canMode = cmd.Process, false
	s.mu.Unlock()
	s.setRunning(true)
	defer s.setRunning(false)

	done := make(chan struct{})
	go s.readVQE(vr)
	go s.readCall(gr)
	go func() { // stdin writer
		defer stdin.Close()
		for {
			select {
			case b := <-feed:
				if _, err := stdin.Write(b); err != nil {
					return
				}
			case <-done:
				return
			case <-stop:
				cmd.Process.Kill()
				return
			}
		}
	}()
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		s.line(sc.Text())
	}
	close(done)
	return cmd.Wait()
}

func (s *Spotter) setRunning(v bool) {
	s.mu.Lock()
	s.running = v
	s.ring = s.ring[:0]
	s.ringEnd = 0
	s.gen++
	s.at = Event{VQE: -1}
	s.mu.Unlock()
}

// Running reports whether the child is up (its vqe_0 stream is then available).
func (s *Spotter) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Spotter) line(l string) {
	f := strings.Fields(l)
	if len(f) == 0 {
		return
	}
	switch f[0] {
	case "READY":
		s.Log.Info("wake: spotter ready", "caps", strings.Join(f[1:], " "))
		s.mu.Lock()
		s.canMode = false
		s.mode.Store(0)
		for _, c := range f[1:] {
			s.canMode = s.canMode || c == "call-mode"
		}
		again := s.canMode && s.callMode && s.proc != nil
		p := s.proc
		s.mu.Unlock()
		if again {
			p.Signal(syscall.SIGUSR1) // restarted during a call
		}
	case "AT": // AT <stream_ms> <sample>: the position of the WAKE/CMD line that follows
		if len(f) == 3 {
			ms, err1 := strconv.ParseInt(f[1], 10, 64)
			n, err2 := strconv.ParseInt(f[2], 10, 64)
			if err1 == nil && err2 == nil {
				s.mu.Lock()
				s.at = Event{At: time.Duration(ms) * time.Millisecond, VQE: n, gen: s.gen}
				s.mu.Unlock()
			}
		}
	case "WAKE", "CMD":
		if ev, ok := parseEvent(f[0], f[1:]); ok && s.OnEvent != nil {
			s.mu.Lock()
			if s.at.At == ev.At && s.at.VQE >= 0 {
				ev.VQE, ev.gen = s.at.VQE, s.at.gen
			}
			s.at = Event{VQE: -1}
			s.mu.Unlock()
			s.OnEvent(ev)
		}
	case "SUBHIT":
		if len(f) >= 2 {
			if ev, ok := parseEvent("SUBHIT:"+f[1], f[2:]); ok && s.OnEvent != nil {
				s.OnEvent(ev)
			}
		}
	case "MODE":
		s.Log.Info("wake: vqe communication mode", "line", l)
		if len(f) >= 3 && f[2] == "ok" {
			if m, err := strconv.Atoi(f[1]); err == nil {
				s.mode.Store(int32(m))
			}
		}
	case "LEVEL":
		s.Log.Debug("wake: level", "line", l)
	default:
		s.Log.Debug("wake: spotter says", "line", l)
	}
}

// parseEvent reads "<stream_ms> <phrase...>".
func parseEvent(kind string, f []string) (Event, bool) {
	if len(f) < 1 {
		return Event{}, false
	}
	ms, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return Event{}, false
	}
	return Event{Kind: kind, At: time.Duration(ms) * time.Millisecond, Phrase: strings.Join(f[1:], " "), VQE: -1}, true
}

// Feed queues raw mic frames for the child; drops them (counted) if it lags, so the mic never
// stalls on it. Call from the mic's capture goroutine.
func (s *Spotter) Feed(raw []byte) {
	feed := s.feed.Load()
	if feed == nil {
		return
	}
	select {
	case *feed <- raw:
	default:
		s.mu.Lock()
		s.drops++
		n := s.drops
		s.mu.Unlock()
		if n%250 == 1 {
			s.Log.Warn("wake: spotter input lagging, dropped blocks", "total", n)
		}
	}
}

func (s *Spotter) readVQE(r io.ReadCloser) {
	defer r.Close()
	buf := make([]byte, 640) // 20 ms: the intercom streams it live
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			b := append([]byte(nil), buf[:n]...)
			s.mu.Lock()
			s.ring = append(s.ring, b...)
			s.ringEnd += int64(len(b))
			if over := len(s.ring) - ringMax; over > 0 {
				s.ring = append(s.ring[:0], s.ring[over:]...)
			}
			for _, fn := range s.vqeSubs {
				fn(b)
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *Spotter) readCall(r io.ReadCloser) {
	defer r.Close()
	buf := make([]byte, 640) // 20 ms
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			b := append([]byte(nil), buf[:n]...)
			s.mu.Lock()
			for _, fn := range s.callSubs {
				fn(b)
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// SubscribeCall delivers vqe_gain (16 kHz mono S16LE): with CallMode on, the VQE's call-processed
// audio (neural NR, AGC). fn must not block or call back into the Spotter.
func (s *Spotter) SubscribeCall(fn func([]byte)) (unsubscribe func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.callSubs == nil {
		s.callSubs = map[int]func([]byte){}
	}
	id := s.next
	s.next++
	s.callSubs[id] = fn
	return func() {
		s.mu.Lock()
		delete(s.callSubs, id)
		s.mu.Unlock()
	}
}

// CallMode asks the child to switch the VQE's communication mode (on: the call mode, off: ASR)
// and returns at once; false when it can't (an older spotter-host, no child). The switch takes
// effect when the child reports it (InCallMode): the first one loads the NR model, ~2 s.
func (s *Spotter) CallMode(on bool) bool {
	sig := syscall.SIGUSR2
	if on {
		sig = syscall.SIGUSR1
	}
	s.mu.Lock()
	s.callMode = on
	p := s.proc
	can := s.running && s.canMode
	s.mu.Unlock()
	return p != nil && can && p.Signal(sig) == nil
}

// InCallMode reports whether the VQE runs in the call mode now (vqe_gain is the call's audio).
// It takes no lock, so a SubscribeVQE/SubscribeCall callback may call it.
func (s *Spotter) InCallMode() bool { return s.mode.Load() == 1 }

// SubscribeVQE delivers vqe_0 (16 kHz mono S16LE) from now on, after first handing fn the last
// preroll of buffered audio. fn must not block or call back into the Spotter.
func (s *Spotter) SubscribeVQE(preroll time.Duration, fn func([]byte)) (unsubscribe func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := int(preroll.Seconds()*VQERate) * 2; n > 0 && len(s.ring) > 0 {
		if n > len(s.ring) {
			n = len(s.ring)
		}
		fn(append([]byte(nil), s.ring[len(s.ring)-n:]...))
	}
	return s.subscribeVQE(fn)
}

// SubscribeVQEAt delivers vqe_0 from before ahead of ev's position on: what the ring still holds
// of it at once, then live (a start not yet read is waited for). from is the sample position
// fn's audio starts at. Without a position for ev (an older spotter-host, a child restarted since)
// it falls back to SubscribeVQE(before) and from is -1. fn must not block or call back.
func (s *Spotter) SubscribeVQEAt(ev Event, before time.Duration, fn func([]byte)) (unsubscribe func(), from int64) {
	s.mu.Lock()
	if ev.VQE < 0 || ev.gen != s.gen {
		s.mu.Unlock()
		return s.SubscribeVQE(before, fn), -1
	}
	defer s.mu.Unlock()
	start := (ev.VQE - int64(before.Seconds()*VQERate)) * 2
	if start < 0 {
		start = 0
	}
	if first := s.ringEnd - int64(len(s.ring)); start < first {
		start = first
	}
	if start <= s.ringEnd {
		if start < s.ringEnd {
			fn(append([]byte(nil), s.ring[int64(len(s.ring))-(s.ringEnd-start):]...))
		}
		return s.subscribeVQE(fn), start / 2
	}
	skip := start - s.ringEnd // the WAKE line came before its audio: wait for the start
	return s.subscribeVQE(func(b []byte) {
		if skip >= int64(len(b)) {
			skip -= int64(len(b))
			return
		}
		b, skip = b[skip:], 0
		fn(b)
	}), start / 2
}

// VQEBefore is a copy of the vqe_0 audio that ends `end` before the event's position and lasts
// `length`, from the ring; nil when the ring no longer (or never did) hold all of it, or the event
// is from an earlier child.
func (s *Spotter) VQEBefore(ev Event, end, length time.Duration) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.VQE < 0 || ev.gen != s.gen || length <= 0 {
		return nil
	}
	to := (ev.VQE - int64(end.Seconds()*VQERate)) * 2
	from := to - int64(length.Seconds()*VQERate)*2
	if from < 0 || from < s.ringEnd-int64(len(s.ring)) || to > s.ringEnd {
		return nil
	}
	i := int64(len(s.ring)) - (s.ringEnd - from)
	return append([]byte(nil), s.ring[i:i+(to-from)]...)
}

func (s *Spotter) subscribeVQE(fn func([]byte)) (unsubscribe func()) {
	if s.vqeSubs == nil {
		s.vqeSubs = map[int]func([]byte){}
	}
	id := s.next
	s.next++
	s.vqeSubs[id] = fn
	return func() {
		s.mu.Lock()
		delete(s.vqeSubs, id)
		s.mu.Unlock()
	}
}
