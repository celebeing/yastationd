# Wishlist — ideas under consideration

Things we may want, with what is known about them. Nothing here is planned or committed. When an
item is built, it leaves this list: what is worth keeping goes into the doc of its area (built so
far from here: the intercom, wake-word arbitration, slow replies, the music player and its effects,
auto-brightness, the screen's own font, the logs off the speaker and the metrics, settings shared
between speakers). Several ideas came from reviewing [pulsar](https://github.com/Morvex885/pulsar)
(fork with the Mini 2 port: [ste4ik/pulsar](https://github.com/ste4ik/pulsar)), a C++ daemon for the
Station Midi / Lite 2 / Mini 2 that speaks the ESPHome Native API to HA. It's a useful reference,
but it lets the vendor stack start at every boot and expects internet access (GitHub updates), so
its solutions need checking against our doctrine before reuse. Both projects are MIT.

## The spectrum for Bluetooth music

**Status:** idea, nothing built (2026-11-04). The spectrum under the clock and the ambilight's music
effects come from `sendspin-host`'s `LEVELS`, which it computes from the music it plays. A phone's
audio goes from BlueALSA to `bluealsa-aplay` to ALSA and never passes through the daemon, so there is
nothing to compute them from ([music-sources.md](music-sources.md)). Two ways:

- **Our own Bluetooth player** instead of the firmware's `bluealsa-aplay`: it takes the phone's PCM
  from BlueALSA (its D-Bus API hands out the stream's fd), plays it to the `bluetooth` PCM, and
  computes the bands on the way, as `sendspin-host` does. The proper one; it also gives the daemon
  the stream itself (its start and end, its level). Needs `bluealsa-aplay` kept from starting (a
  rootfs hook) or stopped by the daemon, and a fallback when ours is not running.
- **The loopback's copy of the speaker output** (`Loopback tdmin lb source` = TDMOUTB,
  [boards/orion.md](boards/orion.md)): every source at once, Station 3 only, and only with the mux
  held on TDMOUTB all the time, which we decided against (2026-11-01).

## Adopting and retiring a speaker

**Status:** idea (2026-10-30); "Forget a speaker" is built (2026-11-14, [web-ui.md](web-ui.md)),
the rest is not. The trigger: giving a speaker to a friend should take
the household's data off it and keep it from coming back. A factory reset is no answer: it loses
the CFW and means a reinstall.

**What a speaker holds.** Only the `voice_store` speaker has voiceprints and transcripts on flash
(`<cfw>/voices/`); the others keep the household's centroids in memory, from a retained topic. All
of them hold: the Wi-Fi networks, the broker's address and credentials, `yastationd.conf` with the
log server, `web.secret`, the state file, `<cfw>/log-spool`, the owner's packs, Sendspin's pairing,
and with the test keys on `<cfw>/wakes/` and the intercom's `.raw` files.

**What the others hold about it.** Its retained topics on the broker (availability, the intercom
card, the web card, HA's discovery), so it stays in the speaker list, the intercom's names and HA;
its name in the store's entries and groups. Removing a speaker means clearing these too.

Sketch:

- **Retire**, from the web app of the speaker itself and from the setup page in AP mode: wipe the
  above and leave it unconfigured, in setup mode. Strictly the CFW's own data: the vendor gate, the
  egress lock and the update blocks stay, and so does what the speaker needs to boot.
- **Forget a speaker** — built ([web-ui.md](web-ui.md), "Forget a speaker"): from any other
  speaker's web app, for a unit that is gone or dead. A wipe would do the same for itself first.
- **So it doesn't return:** clearing is not enough, a speaker that still has the broker's address
  republishes everything on connect and gets the household's centroids again. The wipe has to take
  the broker's address with it; for a unit that never got wiped, a retained tombstone
  (`<prefix>/retired/<device_id>`) would make the store ignore its events and the others hide it.
  Without broker accounts the tombstone is a courtesy, not a lock: the unit can still read the
  retained centroids.
- **Adopt:** the reverse, joining a household: Wi-Fi and the broker from the setup page, then the
  shared settings and the centroids arrive by themselves. It clears a tombstone. It should check
  that the `device_id` is free and that a second store isn't being brought in.

Open:

- **Retiring the store.** Its log and groups must move first, or the household is lost: an export
  and import between speakers, or moving `voice_store` with its files.
- **A guard on the AP page.** It must stay reachable, but a wipe from an open access point is
  available to anyone nearby. A physical confirmation (holding a key) would do, on boards with one.
- **Whether a forgotten speaker's entries stay** in the store (they are the people's voices, not
  the speaker's), and whether its name in them should change.
- **SSH keys:** the owner's key should go with a retire, but that may leave no way in if the setup
  page fails. The safety doctrine in [CLAUDE.md](../CLAUDE.md) applies.

## Voice pipeline robustness

**Status:** note; unclear we need it. (Slow replies are done: [voice-slow-replies.md](voice-slow-replies.md).)

Ideas from pulsar:
- A watchdog per phase: a dialog with no pipeline event for 30 s while listening or 120 s while
  processing is closed with an error indication.
- Pipeline events carry no run id, so events that arrive before the new run's start belong to the
  run it replaced and are dropped.
- With several API clients, the voice pipeline goes back to the previous subscriber when the latest
  one leaves, so a test client never strands HA.

## "Someone is asleep here" detection

**Status:** collecting data since 2026-10-26 (step 1 below: the raw inputs are HA sensors);
the detector waits for about a week of history.

A heuristic per speaker: is the room it stands in asleep right now? Exposed to HA (a
`binary_sensor` "Sleeping here", with the inputs as attributes) and used by the speaker itself.

**Inputs, all already on the speaker:**
- **Light:** the IIO light sensor the clock's auto brightness reads (smoothed, already published
  as the Illuminance sensor). Dark for a while is the strongest hint.
- **Noise:** the mic level — the spotter's `LEVEL` lines / the VQE stream — as a slow average:
  a quiet room (no talk, no TV) for some minutes. A level only, never audio leaving the speaker.
- **Time of day:** a user-configured night window; outside it the detector needs stronger
  evidence or stays off.
- Maybe later: no key presses or voice sessions for a while, music not playing.

**Configurable per user** (`yastationd.conf`, some also as HA entities): the night window,
the dark and quiet thresholds and how long each must hold, the hysteresis to wake up (light on
or sustained noise), and an HA override switch (force asleep / awake).

**What could follow it, built-in:** a dimmer or dark clock and ring, quieter replies and
chimes, no announcement chime, intercom calls refused or held as "do not disturb"
([intercom.md](intercom.md)), the volume-key beep off.
**In HA:** automations on the sensor (night scenes, a silent notification instead of an
announcement in that room, the intercom's allow switch).

**Approach (2026-10-25): data first, then the heuristic.**
1. **Collect.** Publish the raw inputs to HA as sensors (recorded by its history), before any
   detector exists: the noise floor (a slow low percentile of the mic level), a short-term
   level / activity, the smoothed light reading (already there), maybe key/voice activity. Cheap,
   and useful on its own.
   **Built (2026-10-26):** `Sound floor`, `Sound level` and `Sound activity` (see
   `internal/app/roomsound.go` and yastationd/README.md); `Illuminance` now reports on a change
   of 10 % or every 15 min instead of every 30 s. Key and voice activity are the `Button` event
   entity, already in HA's history.
2. **After about a week, compare** them against what HA already knows about sleep in those rooms
   (other sensors: lights, presence/motion, phones charging, bed/TV states…) **plus Apple
   Health sleep data** (asleep/in-bed intervals) as the ground truth.
3. **Fit the heuristic** to that: which inputs matter, thresholds and hold times per room —
   then build the detector (on the speaker, with the parameters in config).

Open: thresholds differ per room and per sensor behind the grille (calibrate from the
Illuminance history, like `auto_brightness_curve`); a TV or a fan at night breaks "quiet" —
the light and the time window must carry the decision then.

## The supervisor draws a dead daemon

**Status:** idea, to do separately (higher durability bar than the daemon itself).

When the daemon is down for good (the supervisor's crash loop with no other binary to try, or no
binary at all), nothing on the speaker says so. The supervisor is a busybox shell script and must
stay one, so it would draw a fixed "x_X" face on the clock and a dim red ring straight through
sysfs, board-agnostic: trigger `none` and a low brightness on every `/sys/class/leds/*:red:*`,
the face's segments on `*clock*` (the clip LED order, docs/display-expressions.md). It must never
fight a running daemon over the LEDs, and must keep working when the daemon binary is broken.

## An activity blinker

**Status:** idea, thought through 2026-10-28 (no code); on the shelf.

Something on the speaker that blinks when things happen, for people whom blinking lights calm,
like an old modem's.

**What there is to show** (measured on the fleet, 2026-10-28): plain MQTT is thin. Idle, a speaker
publishes ~6 messages a minute, almost all timer-driven telemetry (uptime every 30 s, the sound
sensors and lux every minute): a metronome, not activity. Messages *to* it are zero when idle and
only come when something happens (an HA command or automation, a shared setting, a neighbour's
arbitration claim). So the sources worth mixing:

| Source | Rate | What it says |
|---|---|---|
| commands from HA (MQTT in) | rare, in bursts | "HA is touching me" |
| our telemetry (MQTT out) | ~6/min, timers | a pulse: alive |
| the mic hears speech (the room sound's frames) | continuous while people talk | "I hear the room": an honest live-mic light |
| SUBHIT: the spotter almost heard «Алиса» | a few an hour | fun, and shows near false accepts |
| other speakers' arbitration claims | every «Алиса» in the home | "someone called Alice in another room" |
| log lines | a few a minute, bursts on events | "the daemon did something" (nearly every event logs) |
| Wi-Fi bytes | always some (mDNS, ARP) | modem-like twinkle, noisy, says little |
| Wyoming / music audio | 50/s while flowing | the screen is busy with faces or music then anyway |

**On the Station 3** (the screen's outer columns, 12 px each, light well):
- left column: what comes in (HA's commands, speech, neighbours, SUBHITs); right column: what goes
  out (telemetry, logs);
- colour by source, 3–4 at most (HA in the accent, speech warm white, a near «Алиса» amber, the
  pulse dim grey);
- an event lights a random free pixel of its column, which fades in ~0.8 s; streaming sources
  (speech, network) are shown as a level every 250 ms (pixels lit ∝ log of the rate) so they
  shimmer instead of flooding; at most ~8 lights a second per column;
- off while something uses the full width (marquee, animations, video, the music display);
- follows the display brightness, and goes dark in quiet hours or when someone sleeps in the room
  (see "Someone is asleep here");
- off by default; a setting picks the sources (down to "MQTT only").

**On the Minis** no free pixels: the colon is taken (blinking = clock not synced), the minus
segment or one dim ring LED would do for a pulse at most, and the ring is the voice indicator.
Probably the pulse only, or nothing.

Judgement: MQTT alone becomes wallpaper quickly; "HA touches me" + "I hear speech" + "almost
heard Alice" is what makes the blinking tell you what the speaker perceives.

## Asset kinds and packs

Moved to a design: [asset-packs.md](asset-packs.md) (packs, themes, sounds in moments). Still an
idea here: **fonts** for the pixel screen as an asset kind.

## Orion's ultrasound rig

**Status:** idea (2026-10-25); nothing is planned or decided. Hardware exists on orion;
pickle's asound also names an `ultrasound` PCM (boards/pickle.md), so it may share the
rig — unverified. Everything below is orion.

The vendor firmware ships a complete but **disabled** sonar stack around orion's
dedicated ultrasound transducer (`us` amp, `hw:0,0`, TDM-A 96 kHz):

- **Generator** (quasar.cfg `ultrasound.generator`): 38.4 kHz sine, amplitude 0.05
  full-scale, 4 TDM slots with [0,1] zeroed — so transmit presumably rides slots 2-3.
  maind strings also name an **impulse generator**, not just sine.
- **Detector** (quasar.cfg `ultrasound.detector`): 4 channels, 2048-sample frames at
  96 kHz, 600 Hz analysis band, threshold −70 dB. libyandex_evil.so **exports a C API**:
  `YandexVqeC_UltrasoundDetector_{Create,AddChannelData,Process,Free}` (+ an outdoors
  detector), with C++ classes `vqe::BaseDopplerDetector` / `SimpleDopplerDetector`. So
  the vendor detector is reusable from a process that dlopens the blob — the exact
  spotter-host pattern; no need to invent our own DSP from scratch.
- **Capture plumbing**: `hw:0,0` exposes capture too (survey: "playback 1 : capture 1"),
  and mcapt reopens the same `pcm.ultrasound` definition as a capture slave, folding two
  ultrasound RX channels into the 13ch/96k stream (idx 11-12), which we already
  capture. The detector's 4 channels map onto those + the loopback; the exact slot
  wiring needs one on-device look with a live carrier. Measured (verify2 raws,
  2026-10-24): idx 11-12 are dead LSB **while TDM-A is idle** — the S94alsa prime is
  only 1 s of silence and no carrier was playing during those captures; with a live
  carrier on `hw:0,0` they should carry the reflections.
- 38.4 kHz is inside the mics' Nyquist range (96 kHz clocking), so the PDM mics may
  also see the carrier as a bonus RX — bonus, since the primary RX is the transducer
  slots. Music stays far below the carrier band, so sonar can run even mid-song.

**What we could get, roughly in buildability order (none decided):**

1. **Doppler motion alert** — emit the carrier, watch the ±300 Hz band around it,
   publish a binary motion/occupancy sensor. The vendor detector's parameters (600 Hz
   band, −70 dB threshold) map directly onto this. Cheapest useful outcome, and the
   vendor API exists for exactly this recognition.
2. **Echo-signature presence** — rather than Doppler, track how the static echo profile
   (room geometry) drifts over minutes. Fires on sustained change: night trips in a
   household that sleeps, or nobody-home when an automation wants a warm body. Doubles
   as the presence input to the wake state machine (don't run the goodnight scene if
   nobody is home; gate "no one heard you" retries).
3. **Push/pull gesture** — approaching/receding Doppler has a sign, so a hand moving
   toward the speaker could act as a volume/intent gesture. Single-axis only; lateral
   motion mostly invisible; direct path dominates at arm's length, so near-field may
   be the weak spot. A toy unless it proves clean.
4. **Tiny sonar radar** — mic-array phase differences across the 6 mics to localize a
   dominant reflection, ARPA-style. Array response at 38 kHz unknown; a dream, not a
   plan.

**Feasibility experiment to run first** (one session, on the device, stack stopped; only
on the unit the user names — doctrine: the speaker emits energy): generate a 38.4 kHz
sine raw S16 at a few amplitudes (vendor starts at 0.05), **unmute the `us` amp** first
(its `AMP mute status` reads 1 in stock state; same cset family as the speaker amps),
play it to `hw:0,0` through `aplay -D ultrasound`, capture the 13ch/96k `mroute` stream
simultaneously, then FFT host-side: carrier at idx 11-12 with tone vs without, hand
moving vs still, near vs far. Host-side FFT is the same workflow that resolved the
earlier idx-5 anomaly: two 30 s pure captures on **each of two units** showed healthy
channels, so microphone hardware does not block array work (orion.md "Mic capture").
Open questions it settles: slot direction ([0,1] RX vs TX), mic response at 38.4 kHz
(bonus RX), direct-path dominance, and the real noise floor for the −70 dB threshold.

If the experiment shows clean signal, the natural host is **spotter-host itself**: it
already dlopens libyandex_evil.so and already consumes the 13ch/96k stream (idx 11-12
included) — a `-U/--ultrasound` mode emit-via-`hw:0,0` + detector-via-blob add-on would
reuse the capture, VQE, and LED paths. No new daemon, no `mcapt` surgery. One structural
choice: carrier always-on while spotter-host serves wake (duty-cycled in idle windows),
or carrier in bursts; either way it emits energy, so an always-radiating mode is a user
decision, not a default. The Yandex detector via dlopen keeps our DSP cost near zero
(the blob handles the FFT/decision), and the vendor shipped the feature disabled —
evidence they never made it a default either.

Two footnotes. AEC: today mroute idx 11-12 are consumed as two of the seven `raw_spk_*`
AEC refs, so a carrier changes what those channels mean — if yastationd ever emits a
carrier, either the VQE ref set must exclude the carrier-bearing channels (`wake.refs`
remap) or the detector must tolerate the carrier inside the refs. Hardware honesty:
the earlier idx-5 spike was transient; two-pass tests on both units cleared it, so it
does not block array-phase work. The first experiment will still tell us whether
`raw_mic` channels see the carrier at all.

## The mics' frequency response: a speaker as a measurement mic

**Status:** measured on orion (2026-10-30); offline analyzer built; on-device measurement
shipped (2026-10-31, [acoustic-calibration.md](acoustic-calibration.md)) — report only;
correction not built. The correction will measure with a phone at the listening position
instead: [research/phone-room-calibration-plan.md](research/phone-room-calibration-plan.md).

An orion can record its own six-channel `TDMOUTB` digital playback reference together with the
raw PDM microphones. A low-level logarithmic sweep and cross-spectrum analysis now measure a
speaker/room's *relative* response and reject moved-capture outliers: three stationary captures
from one room varied by at most 1.9 dB per band; two from another room varied by at most 0.8 dB;
a capture made while a person walked nearby was rejected at 2.78 dB. This is not a calibrated
microphone response: the speaker, its room and its placement are part of the result.

Any owner-facing acoustic analysis or correction is **per-speaker opt-in**. It is off by default:
opening its UI, restarting the daemon, or upgrading the CFW must neither play a sweep, retain a
calibration, nor alter audio. The owner must explicitly start an audible measurement and
explicitly enable any derived correction; the UI must show the accepted/rejected captures and
provide a bypass and delete-calibration action. The current host-side analyzer only produces a
report and has no path that changes speaker playback or DSP.

With an absolute mic response known, a speaker could also serve as a reference microphone:
measure another speaker's frequency response in the room (a sweep from one, recorded by the
other), find room modes, check what an EQ or the amp's settings do, compare units (the Mini 3
firmwares tune the amp differently, [docs/guides/deploying.md](guides/deploying.md) §7). What we
have and lack:

- **No published response.** The vendor does not publish the mics' parts or curves. The PDM
  mics are probably common MEMS parts with a flat response from ~100 Hz to ~10 kHz and a rise
  near their resonance, but the grille, the gasket and the port in front of them shape it, so a
  datasheet curve would not be enough anyway.
- **The vendor may have one.** Factory tests or the VQE presets may carry per-model mic
  calibration: look in the firmware for calibration tables, an equaliser in the `vqe` presets,
  or the factory-test tools' sweep files.
- **Measure it ourselves.** Put a measurement mic with a calibration file (e.g. a UMIK-1) next
  to the speaker, play a log sweep from a third source and compare the two recordings: the
  speaker's mic response, per channel. Once per model, ideally on two units to see the spread.
  The raw channels are the ones to use (the VQE and its AGC change the level and the spectrum).
- **Limits:** 16-bit PDM capture and its noise floor bound the dynamic range; orion captures
  at 96 kHz, bergamot and pickle at 48 kHz — enough for the audio band. The capture's own
  high-pass in `hw.Mic` (150 Hz) applies only to our 16 kHz path, not to `arecord` itself.

## Persistent logs on the speaker

**Status:** idea. Built already: syslog to a LAN server with a flash spool while it is
unreachable (`log_remote`), the network watchdog ([storage.md](storage.md)), and Prometheus
metrics at `/metrics` ([web-ui.md](web-ui.md)).

Logs on the speaker itself are on tmpfs, so a hang that ends in a power cycle loses them when the
log server could not be reached either. orion could keep the full daemon log and syslog on its
unused `/data` (2.6 GB eMMC) with size-capped rotation; the Minis only WARN/ERROR and the
supervisor's lines, appended to a capped file on `<cfw>` every few minutes (negligible NAND wear,
storage.md).

## Orion: swipe gestures over the top

**Status:** idea (2026-10-26); measured, not built.

The touch top's capacitance sensor (`aw93312`, 12 raw channels in sysfs: ten ring pads, the
centre, the inner area; [boards/orion.md](boards/orion.md), "Sensors survey") also sees a hand
moving above it. Measured: a left/right swipe **1-2 cm over the top** registers every time with
its direction (the signal's centroid over the ten pads moves the swipe's way); at ~5 cm it is
weak and the direction unreliable; at ~10 cm nothing. A front/back swipe is untested (the run
touched the top). A hand held still fades into the chip's baseline in ~2 s, so only movement is
seen, not presence.

Uses considered: switching "home screens" on the front display (clock, clock with date,
weather, the player…) with a swipe; `swipe_left` / `swipe_right` as HA events. The range is
the limit: a swipe has to brush the top, almost a touch, so it is less a gesture in the air than
a contactless flick. How it would work: the daemon polls `diff` (~50 Hz), tells a touch
(hundreds of thousands, plus the input events) from a swipe (5-70k, no touch), and reads the
direction from the centroid's path. Open: false triggers from things put on the speaker or
passing by, whether polling at 50 Hz disturbs the chip's own touch handling, and whether the
chip's sensitivity (its register settings) could be raised for more range without breaking the
ring.

## Station 3: the ring's colours

The ring is RGB LEDs behind the fabric, driven as raw RGB like the ambilight was before its
calibration ([ambilight-color.md](ambilight-color.md)); it likely has the same linear driver and a
similar channel imbalance. The same camera measurement and `internal/ledcolor` (without W) would
correct it; the fabric (the case colour) is in the light path, so it is per case colour.

## Station 3: the power budget with the white channel on

The firmware keeps the rear strip's framebuffer without white (`ledfb-rgb48`); we switch it to
RGBW at runtime ([ambilight-stream.md](ambilight-stream.md)), and since v0.18.0 the music effects
use the white LEDs by default. If the firmware left white off for power, it shows under load: play
music at full volume with the SoC busy and the strip RGBW at 255, and watch the USB-C PD supply
(`ya_pd`: voltage, the supply sensor in HA), thermal throttling, and whether the sound sags or the
speaker resets. Until that is measured the effects stay dim (brightness 64).

## Station 3: where a voice or a noise came from

**Status:** idea (2026-11-14), not explored further for now.

The six mics (the raw 96 kHz stream, [boards/orion.md](boards/orion.md) "Mic capture") hear a sound
at slightly different times. From those delays a direction can be computed (GCC-PHAT / SRP-PHAT).
Two uses:

- **The eyes follow the speaker:** the faces on the screen look toward whoever said «Алиса». This
  needs a deep rework of moments and animations: today a face is a fixed picture, while here the
  gaze would be a parameter of the drawing.
- **A quiet glance at a sudden noise:** the eyes turn toward a bang and come back, with no sound
  and no other reaction.

What is known and what is assumed:

- The daemon already gets every raw channel (`Mic.SubscribeRaw`, the spotter's input), and the
  wake word gives the moment to look at. The October sweep reached the mics at different times
  (3.25–5.10 ms, mic 0 first).
- The mic layout is in neither the firmware nor our docs. Measure it from the delays: clicks
  played from a few known points around the speaker.
- Assumed: the mics lie in one plane on the top. If so, the direction around the speaker (360°)
  works, roughly ±10–20° for a voice in a room; how high the source is comes out only roughly and
  cannot tell above the plane from below it; distance not at all (the array is a few cm across).
  Reflections from a nearby wall can give a false direction.
- The vendor VQE has `doaConfig` and zone tracking ([research/wakeword-mic-array.md](research/wakeword-mic-array.md)
  §3.3). Whether the orion preset turns them on, and whether the C API returns a direction, is
  untested; it may save writing our own.

A cheap first step: record the six channels on one Station 3 while someone says «Алиса» from 4–6
places around it, and check offline how well the directions separate.

## Wake arbitration vs the context-dependent spotters

Arbitration ([wake-arbitration.md](wake-arbitration.md)) is about the wake word: a wake during an
intercom call is already left out. But the speakers also run context-dependent spotters — the
local commands («стоп», «громче»), the intercom's answer/decline words («продолжи», «хватит») while
ringing or in a call, the commands kept on after music — and two speakers in earshot of each
other may hear the same word in different contexts (one ringing, the other playing music; both in
the call's two rooms). Check where a claim from one could suppress or delay the other's
context-dependent action, and whether such words need their own rule (never arbitrated, or
arbitrated only among speakers in the same context).

## A bank of pre-rendered phrases

**Status:** idea, from the original design ([research/hass-integration.md](research/hass-integration.md)
§2.5). Today the speaker can say only the firmware's own recorded phrases (`phrase:` in a moment);
anything else comes from HA's TTS, which is slow (~1-2.5 s) and impossible exactly when HA is
down.

- Short fixed or templated replies («таймер на 5 минут», «не дождалась ответа», «нет связи с
  сервером»), rendered offline with the same TTS voice as the pipeline, as whole phrases for the
  frequent values (Russian number agreement makes glued fragments sound wrong), kept on the speaker
  as WAV at the playback rate and played in tens of ms; live TTS for the rest.
- Versioned by voice and TTS engine (a voice change re-renders the bank); the "no connection"
  phrases must always be on the speaker, since they play when nothing upstream answers.
- Could ship as a sound pack ([asset-packs.md](asset-packs.md)), the moments naming the phrases.

## Automated tests: CI and the gaps

State on 2026-10-28: the Go tests (17 packages) pass with `-race`, but nothing runs them on a
push: only `build.sh` and manual runs do (GitHub has the release action only). Coverage is uneven:
`web` 96 %, `ddp` 94 %, `config` 92 % (the settings registry), `intercom` 86 %, `board` 85 %,
`display` 81 %; thin in `app` 48 % (the MQTT command handlers, the voice pipeline; the settings
and their sync are covered), `mqtt` 28 %, `wyoming` 43 %, `wifisetup` 47 %. The web app, the C
helpers (`spotter-host`, `sendspin-host`) and the shell tools have none.
In order of value:

1. **CI on every push:** `go vet`, `go test -race`, a gofmt check, the web app's `tsc` build,
   `shellcheck tools/*.sh`.
2. **The voice pipeline:** tests of `satellite` / `voice` against a fake Wyoming server (the most
   logic with the fewest tests), and the MQTT command parsing.
3. **A smoke test on the simulator:** `ledsim -http`, moments set and played through the API with
   the frame tap recorded (the check done by hand for v0.17.0), as a Go test.
4. **Small web tests** (vitest) of the pure helpers: the exposure-to-lux conversion, the moment
   descriptions.
