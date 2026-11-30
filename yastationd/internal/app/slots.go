package app

// The display stacks' slots: a slot names the layers one source of indication puts on the ring,
// the outer ring and the front display, replaced and removed together (docs/status-indication.md).
// Two shows in one slot replace each other; in different slots the higher priority wins.
const (
	slotVoice        = "voice"          // the voice pipeline's stages, and the errors shown in their place
	slotIntercom     = "intercom"       // a call: ringing, calling, in the call
	slotIntercomTime = "intercom-time"  // the call's length on the front
	slotIntercomEnd  = "intercom-end"   // the flash a call ends with
	slotAlarm        = "alarm"          // a timer that went off
	slotTimer        = "timer"          // a running timer's own indication
	slotCountdown    = "countdown"      // a countdown on the front (display/cmd)
	slotAlert        = "alert"          // alerts that are on (held)
	slotAlertFire    = "alert-fire"     // an alert as it arrives, and as it is resolved
	slotNotify       = "notify"         // a notification
	slotMusic        = "music"          // pause/next/previous on the front
	slotMusicTitle   = "music_title"    // the track's title scrolling
	slotVolume       = "volbubble"      // the volume indication
	slotLightCal     = "lightcal"       // the light sensor's calibration: everything dark
	slotSetupHold    = "setuphold"      // the key combination held for Wi-Fi setup
	slotWifiSetup    = "wifisetup"      // Wi-Fi setup mode
	slotMute         = "mute"           // the mic mute
	slotDegraded     = "degraded"       // HA is unreachable
	slotBusy         = "busy"           // a wake word ignored while a reply is pending
	slotLife         = "life"           // the lifecycle's status: booting, the boot that failed, startup
	slotScenario     = "scenario"       // a scenario HA runs (and the moments that are scenarios)
	slotHA           = "ha"             // an expression HA asks for (the select, express/set)
	slotNotifyText   = "notify-text"    // a notification's text on the front
	slotBluetooth    = "bluetooth-pair" // the pairing code on the front
	// the one-shot overlays (display/cmd, show_text, ring_animation): a new one replaces the running one
	slotOverlayFront  = "ov_matrix"
	slotOverlayRing   = "ov_ring"
	slotMomentPreview = "ov_moment" // a moment played from the web app's editor
)
