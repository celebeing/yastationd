package app

import (
	"net"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/testutil"
	"github.com/celebeing/yastationd/yastationd/internal/wyoming"
)

// HA held its satellite connection while the speaker said it had none (2026-12-11, two speakers
// after a bad hour on the network): HA ran the satellite on one connection, then on a second one
// 15 s later, and dropped the second. The speaker followed the newest and forgot the first, which
// was the one HA went on using: «Алиса» answered "something went wrong" until the integration was
// reloaded. A connection that ran the satellite and is still talking to us is the satellite's.
func TestSatelliteKeepsAnOlderLiveConnection(t *testing.T) {
	a := newTestApp(t)
	s := &satellite{a: a}
	a.sat = s
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	server := &wyoming.Server{Handler: s, Log: testutil.Log()}
	go server.Serve(addr)
	defer server.Close()
	dial := func() net.Conn {
		t.Helper()
		var c net.Conn
		testutil.Eventually(t, "the server listens", func() bool {
			var err error
			c, err = net.Dial("tcp", addr)
			return err == nil
		})
		t.Cleanup(func() { c.Close() })
		return c
	}
	send := func(c net.Conn, typ string) {
		t.Helper()
		if err := wyoming.Write(c, wyoming.Event{Type: typ}); err != nil {
			t.Fatal(err)
		}
	}
	link := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.main == nil {
			return ""
		}
		return s.main.RemoteAddr()
	}
	is := func(what string, c net.Conn) {
		t.Helper()
		want := ""
		if c != nil {
			want = c.LocalAddr().String()
		}
		testutil.Eventually(t, what, func() bool { return link() == want })
	}

	first := dial()
	send(first, wyoming.TypeRunSatellite)
	is("the first connection is the satellite's", first)
	second := dial()
	send(second, wyoming.TypeRunSatellite)
	is("the newest connection is the satellite's", second)

	second.Close()
	is("no satellite right after the newest went", nil)
	send(first, wyoming.TypePing) // HA pings the connection it uses every few seconds
	is("the first connection, still talking, is the satellite's again", first)

	// a connection HA paused is not taken back
	send(first, wyoming.TypePauseSatellite)
	is("no satellite after HA paused it", nil)
	send(first, wyoming.TypePing)
	time.Sleep(50 * time.Millisecond) // nothing to wait for: it must stay as it is
	if l := link(); l != "" {
		t.Errorf("a paused connection became the satellite's on a ping: %s", l)
	}

	// and one that has gone is forgotten
	send(first, wyoming.TypeRunSatellite)
	is("run again", first)
	first.Close()
	is("no satellite once HA is gone", nil)
}
