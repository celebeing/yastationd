package app

import (
	"bufio"
	"net"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/testutil"
	"github.com/celebeing/yastationd/yastationd/internal/wyoming"
)

// announce plays HA's announcement on a's satellite: audio with no dialog going on, to its end.
func announce(t *testing.T, a *App) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	server := &wyoming.Server{Handler: a.sat, Log: testutil.Log()}
	go server.Serve(addr)
	t.Cleanup(server.Close)
	var ha net.Conn
	testutil.Eventually(t, "the satellite listens", func() bool {
		var err error
		ha, err = net.Dial("tcp", addr)
		return err == nil
	})
	t.Cleanup(func() { ha.Close() })
	f := wyoming.AudioFormat{Rate: 16000, Width: 2, Channels: 1}
	for _, ev := range []wyoming.Event{wyoming.AudioStart(f), wyoming.AudioChunk(f, 0, make([]byte, 3200)), {Type: wyoming.TypeAudioStop}} {
		if err := wyoming.Write(ha, ev); err != nil {
			t.Fatal(err)
		}
	}
	// HA hears "played" once the audio is out and the closing moment has been decided
	ha.SetReadDeadline(time.Now().Add(10 * time.Second))
	in := bufio.NewReader(ha)
	for {
		ev, err := wyoming.Read(in)
		if err != nil {
			t.Fatalf("waiting for played: %v", err)
		}
		if ev.Type == wyoming.TypePlayed {
			return
		}
	}
}

// An announcement that played to its end fires announce_end (a closing chime, for a pack that
// has one); with the chimes off (announce_chime) it does not.
func TestAnnounceEnd(t *testing.T) {
	r := newRegressApp(t)
	r.prof.Moments = map[string][]string{"announce": {}, "announce_end": {"sound:calls_ended"}}
	announce(t, r.App)
	if !r.played(t, "calls_ended") {
		t.Error("announce_end did not play after the announcement")
	}

	off := newRegressApp(t)
	off.prof.Moments = map[string][]string{"announce": {}, "announce_end": {"sound:calls_ended"}}
	cfg := *off.cfg()
	cfg.AnnounceChime = false
	off.conf.Store(&cfg)
	announce(t, off.App)
	if off.played(t, "calls_ended") { // (it looks for a second)
		t.Error("announce_end played with announce_chime off")
	}
}

// What an automation says right after a run that ended with no reply (reply/set "none") is that
// request's answer: no chime before it and none after.
func TestAnswerAfterAnEmptyRunIsNoAnnouncement(t *testing.T) {
	r := newRegressApp(t)
	r.prof.Moments = map[string][]string{"announce": {"sound:calls_ended"}, "announce_end": {"sound:calls_ended"}}
	r.sat.setAwaiting(true) // the transcript is in
	r.sat.onReply([]byte("none"))
	announce(t, r.App)
	if r.played(t, "calls_ended") {
		t.Error("the answer after an empty run was chimed as an announcement")
	}

	// a later announcement is one again
	announce(t, r.App)
	if !r.played(t, "calls_ended") {
		t.Error("the next announcement had no chime")
	}
}
