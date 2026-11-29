package app

import (
	"os"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// Input: one reader per board input device (found by kernel name); the board profile maps key
// and switch codes to actions, so the handlers below are model-independent.

const (
	circularGestureGap   = 750 * time.Millisecond
	panelGestureDebounce = 2 * time.Second
)

type inputDeviceState struct {
	circular         map[uint16]*hw.CircularAxis
	absFailed        map[uint16]bool
	lastPanelGesture time.Time
	// Volume ring: one HA event per gesture, a new one after a pause or a change of direction; the
	// time of the last pad crossing also sets the size of the next step (ringStepPercent).
	lastRingStep time.Time
	lastRingDir  int
}

func newInputDeviceState() *inputDeviceState {
	return &inputDeviceState{
		circular:  make(map[uint16]*hw.CircularAxis),
		absFailed: make(map[uint16]bool),
	}
}

// inputLoop reads one evdev device, re-resolving and reopening it with backoff if it fails.
func (a *App) inputLoop(stop <-chan struct{}, name string) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		path, hasSwitch, err := hw.FindInputInfo(a.cfg().SysRoot, name)
		var f *os.File
		if err == nil {
			f, err = hw.OpenInput(path)
		}
		if err != nil {
			a.log.Warn("open input", "device", name, "err", err)
			if !sleepOrStop(stop, 3*time.Second) {
				return
			}
			continue
		}
		if hasSwitch {
			a.readSwitches(f) // publish the initial latch state
		}
		state := newInputDeviceState()
		err = hw.ReadEvents(f, func(ev hw.InputEvent) { a.onInputEvent(f, hasSwitch, state, ev) })
		f.Close()
		a.log.Warn("input reader ended", "device", name, "err", err)
		if !sleepOrStop(stop, 1*time.Second) {
			return
		}
	}
}

func (a *App) onInputEvent(f *os.File, hasSwitch bool, state *inputDeviceState, ev hw.InputEvent) {
	switch ev.Type {
	case hw.EvSw:
		if a.prof.Input.Switches[int(ev.Code)] == "mic_mute" {
			a.setMute(ev.Value != 0)
		}
	case hw.EvAbs:
		a.onAbsoluteInput(f, state, ev)
	case hw.EvKey:
		action := a.prof.Input.Keys[int(ev.Code)]
		if ev.Value == 0 || ev.Value == 1 { // down/up, not autorepeat
			if a.setupKey(action, ev.Value == 1) {
				return
			}
		}
		if ev.Value != 1 { // key down only
			return
		}
		if action == "mute_key" {
			if hasSwitch {
				a.readSwitches(f)
			}
			return
		}
		if action != "" && a.stopAlarm() { // any key silences a ringing timer, and does nothing else
			return
		}
		switch action {
		case "volume_up":
			a.nudgeVolume(+a.cfg().VolumeStep)
			a.volumeBeep()
			a.publishButton("volume_up")
		case "volume_down":
			a.nudgeVolume(-a.cfg().VolumeStep)
			a.volumeBeep()
			a.publishButton("volume_down")
		case "voice":
			a.publishButton("voice_command")
			if a.icVoiceKey() {
				return
			}
			if a.cfg().WyomingPort > 0 {
				a.sat.startListening(srcKey)
			}
		case "panel_gesture":
			now := time.Now()
			if now.Sub(state.lastPanelGesture) >= panelGestureDebounce {
				state.lastPanelGesture = now
				a.publishButton("panel_gesture")
			}
		}
	}
}

func (a *App) onAbsoluteInput(f *os.File, state *inputDeviceState, ev hw.InputEvent) {
	if a.prof.Input.Absolute[int(ev.Code)] != "volume_ring" || state.absFailed[ev.Code] {
		return
	}
	axis := state.circular[ev.Code]
	if axis == nil {
		info := hw.AbsInfo{}
		source := "kernel"
		if configured, ok := a.prof.Input.AbsoluteRange[int(ev.Code)]; ok {
			info.Minimum, info.Maximum = configured.Minimum, configured.Maximum
			source = "profile"
		} else {
			var err error
			info, err = hw.AbsoluteInfo(f, ev.Code)
			if err != nil {
				state.absFailed[ev.Code] = true
				a.log.Warn("read absolute input range", "code", ev.Code, "err", err)
				return
			}
		}
		axis = hw.NewCircularAxis(info, ringStepsPerTurn, circularGestureGap)
		a.log.Info("absolute input ready", "code", ev.Code, "min", info.Minimum,
			"max", info.Maximum, "source", source)
		state.circular[ev.Code] = axis
	}
	steps := axis.Move(ev.Value, time.Now())
	a.log.Debug("circular input", "code", ev.Code, "value", ev.Value, "steps", steps)
	if steps == 0 || a.stopAlarm() {
		return
	}
	dir, now := 1, time.Now()
	a.nudgePercent(steps * ringStepPercent(now.Sub(state.lastRingStep)))
	a.volumeBeep()
	if steps < 0 {
		dir = -1
	}
	if dir != state.lastRingDir || now.Sub(state.lastRingStep) > circularGestureGap {
		if dir > 0 {
			a.publishButton("volume_up")
		} else {
			a.publishButton("volume_down")
		}
	}
	state.lastRingStep, state.lastRingDir = now, dir
}

// readSwitches reads the latched state of the profile's switches (EVIOCGSW) on f.
func (a *App) readSwitches(f *os.File) {
	for code, action := range a.prof.Input.Switches {
		if action != "mic_mute" {
			continue
		}
		on, err := hw.SwitchState(f, code)
		if err != nil {
			a.log.Debug("read switch", "code", code, "err", err)
			continue
		}
		a.setMute(on)
	}
}

func (a *App) micMuted() bool { return a.muted.Load() }

func (a *App) setMute(muted bool) {
	if a.muted.Swap(muted) != muted {
		a.log.Info("mic mute", "on", muted)
		if muted {
			a.hook("mic_muted") // held: the amber ring while muted
		} else {
			a.endHook("mic_muted")
			a.hook("mic_unmuted")
		}
	}
	if muted && a.icActive() {
		a.ic.m.Hangup("mic muted") // declines a ringing call, ends any other
	}
	a.publishMicMuteValue(muted)
}

func (a *App) publishMicMute() { a.publishMicMuteValue(a.muted.Load()) }

func (a *App) publishMicMuteValue(muted bool) {
	a.publishState("mic_mute", onOff(muted))
}

func (a *App) publishButton(kind string) {
	a.publishStateEvent("button", `{"event_type":"`+kind+`"}`)
}

func sleepOrStop(stop <-chan struct{}, d time.Duration) bool {
	select {
	case <-stop:
		return false
	case <-time.After(d):
		return true
	}
}
