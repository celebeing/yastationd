package esphome

import (
	"bufio"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/testutil"
)

// Home Assistant subscribes, the speaker names its entities, HA pushes their values; values for
// entities not asked for are dropped; the link goes down with the connection.
func TestHAStates(t *testing.T) {
	var mu sync.Mutex
	got := map[HAState]string{}
	links := make(chan bool, 4)
	h := &HAStates{
		States: []HAState{{Entity: "weather.home"}, {Entity: "weather.home", Attribute: "temperature"}},
		OnState: func(s HAState, v string) {
			mu.Lock()
			got[s] = v
			mu.Unlock()
		},
		OnLink: func(up bool) { links <- up },
		Log:    testutil.Log(),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	s := &Server{Addr: addr, Components: []Component{h}, Log: h.Log,
		Info: func() DeviceInfo { return DeviceInfo{Name: "station3", MAC: "02:00:00:00:00:01"} }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	var nc net.Conn
	for i := 0; i < 50; i++ {
		if nc, err = net.Dial("tcp", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, nc: nc, r: bufio.NewReader(nc)}
	var hello enc
	hello.String(1, "test")
	hello.Uint(2, 1)
	hello.Uint(3, 16)
	c.send(msgHelloRequest, &hello)
	c.want(msgHelloResponse)

	c.send(msgSubscribeHAStates, &enc{})
	for _, want := range h.States {
		m := c.want(msgSubscribeHAStateResponse)
		if m.String(1) != want.Entity || m.String(2) != want.Attribute {
			t.Fatalf("subscription %q/%q, want %+v", m.String(1), m.String(2), want)
		}
	}
	if up := <-links; !up {
		t.Fatal("link not up")
	}
	push := func(entity, attr, v string) {
		var e enc
		e.String(1, entity)
		e.String(2, v)
		e.String(3, attr)
		c.send(msgHAStateResponse, &e)
	}
	push("weather.home", "", "snowy")
	push("weather.home", "temperature", "-8.5")
	push("sensor.other", "", "1")
	c.send(msgPingRequest, &enc{})
	c.want(msgPingResponse) // the pushes before it are handled
	mu.Lock()
	if len(got) != 2 || got[HAState{Entity: "weather.home"}] != "snowy" ||
		got[HAState{Entity: "weather.home", Attribute: "temperature"}] != "-8.5" {
		t.Fatalf("states: %v", got)
	}
	mu.Unlock()
	nc.Close()
	select {
	case up := <-links:
		if up {
			t.Fatal("link up again")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("link not down after the connection closed")
	}
}
