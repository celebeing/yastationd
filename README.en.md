<p align="center"><img src="docs/brand/logo.svg" width="112" alt="yastationd"></p>

# yastationd

**Stations in Home Assistant: voice, light and music without the cloud**

[![Release](https://img.shields.io/github/v/release/celebeing/yastationd)](https://github.com/celebeing/yastationd/releases)
[![License: MIT](https://img.shields.io/github/license/celebeing/yastationd)](LICENSE)

[Русский](README.md) · English

[Features](#what-the-speaker-does-with-the-cfw) · [Speakers](#supported-speakers) · [Installing](#installing) · [Docs](docs/index.md) · [Changes](CHANGELOG.md)

<p align="center"><img src="docs/media/reel-station3.gif" height="180" alt="Station 3: clock, date, animations, a marquee, Bad Apple">&emsp;&emsp;&emsp;<img src="docs/media/reel-mini3.gif" height="180" alt="Station Mini 3: clock, animations, volume, a marquee, a timer"><br><sub>Station 3 and Station Mini 3 in the simulator: clock, date, animations, a marquee, a timer, Bad Apple.</sub></p>

A custom firmware layer that turns a family of compact smart speakers into **offline Home Assistant
speakers**. The vendor's assistant stack does not run. Its place is taken by a small on-device agent,
`yastationd`, that talks only to Home Assistant on the LAN: MQTT for controls and sensors, Wyoming
for voice. The speaker needs no cloud and no internet, and works the same with the WAN unplugged.

The base Linux of the device (init, Wi-Fi, ALSA, LEDs, input) stays as shipped. The CFW adds files
next to it and drives the hardware directly. The one vendor piece it reuses is the voice front-end
library (echo cancellation, noise reduction and the wake-word engine), which it loads in a separate
helper process, `spotter-host`, so the vendor code never runs inside the agent.

## Highlights

**Made for Home Assistant power users.** Everything on the speaker is an HA entity you can
automate: the ring, the display, volume, the keys as events, the light sensor, power health. Voice
goes into your own Assist pipeline, so you choose the STT, the TTS and the conversation agent, a
local LLM included. The speaker is also a Music Assistant player for whole-home audio. Settings
live in plain config files on the device, with per-unit overrides, and the docs cover the HA side
as well: pipeline setup, entity exposure, prompting.

**The stock wake word, tuned for this hardware.** «Алиса», «стоп», «громче» and the other local
commands run on the speaker's own spotter and voice front-end: the models, echo cancellation,
noise reduction and mic-array processing that the manufacturer tuned for this exact device. It
works phenomenally well and hears the wake word even over the speaker's own music. Open-source
wake word engines don't come close.

**A living front display.** The clock face plays the speaker's own animations, read from its
firmware: eyes, the voice-state bars while it listens, thinks and speaks, a ringing timer, pause
and track changes. A few more faces of ours fill the gaps (happy, sad, angry, wink, sleep). Every change
on the display is smooth: segments cross-fade per element, so animations join without a blank,
digits morph into new ones and the clock fades back in after a face. All of it is scriptable from
HA, from single expressions to timed scenarios across the ring and the display, and themes and
packs replace any animation and add sounds to any event.

## What the speaker does with the CFW

**Voice (Wyoming satellite in HA's Assist pipeline)**
- Wake word «Алиса», using the device's own front-end and spotter models: 3-mic echo-cancelled,
  noise-reduced audio is streamed to HA's STT, and the answer is played back.
- Push-to-talk on the voice key; dialog follow-up after a question with a configurable speech-start deadline.
- Several speakers in earshot agree which one answers: the nearest (the loudest «Алиса»); the
  others glance aside and stay silent ([docs/wake-arbitration.md](docs/wake-arbitration.md)).
- Optionally a request said quietly in a quiet room gets a quieter answer (`soft_reply`), down to
  a quiet volume of its own: the listening sound and the reply do not shout over a low voice
  ([docs/soft-reply.md](docs/soft-reply.md)).
- «Стоп» ends a voice session at once, whether it listens, thinks or speaks.
- Voice ID, household or guest: the speaker tells who is talking with the firmware's own voiceprint
  model, on the speaker. HA gets the name (or "guest") and the speaker's gender before it acts on
  the request. With "ignore guests" on, a request from an unknown voice never reaches HA, and the
  speaker shows the `voice_guest` moment. People appear by themselves in the People tab, like
  faces in a photo album; you name them and mark who is the household. Off by default, turned on in the settings
  ([docs/voice-id.md](docs/voice-id.md)).
- Announcements and TTS from HA (`assist_satellite.announce`, any media URL).
- HA voice timers: countdown on the clock, an alarm on finish, any touch key stops it. A paused timer
  blinks its remainder briefly, then the clock comes back.
- Timers follow the person: when the voice is known and the person has their own speakers set in the
  People album, a timer set in the kitchen also counts down and rings in their room; «стоп» on any
  speaker silences it everywhere ([docs/timers.md](docs/timers.md)).
- Local reflexes while audio plays: «стоп», «громче», «тише» are handled on the device.
- The replies speak with the voice your HA pipeline picks. The docs also cover a character voice:
  Silero through RVC on a server's GPU, as a second pipeline
  ([docs/guides/ha-assistant-setup.md](docs/guides/ha-assistant-setup.md)).

**Expressions on the display and the ring**
- The speaker's own clock animations play on the front display: the voice-state bars while the
  assistant listens, thinks and speaks, then a wink as the dialog ends; a greeting (eyes, wink)
  once per boot; `ringing` for a timer or alarm. Our own faces add happy, sad, angry, wink and sleep.
- Smooth per-segment transitions everywhere: back-to-back animations join without a blank, the
  volume digits morph, the clock fades back in after a face.
- From HA's automations: the `expression`, `express` and `scenario` MQTT topics (built-in or
  your own timed scenarios over the ring and the display) and raw frames; the web app's LED page
  tries them all. The speaker publishes what it can
  show (`display_caps`), so scripts and an LLM agent can adapt to each model.
  Details: [docs/display-expressions.md](docs/display-expressions.md).

**Behaviour: moments, themes and packs** ([docs/asset-packs.md](docs/asset-packs.md))
- **Everything the speaker does when something happens is a "moment"**, and you can change it:
  the wake word, thinking, the reply, an error, a cancel, a timer, a call, booting, HA lost, mute,
  the volume keys, about forty in all. Some moments are silent by default, at the places other
  assistants beep: a sound on the wake word, for one.
- **A moment is a show:** a face or an animation on the display, a ring effect in any colour,
  text and a sound, at once or in steps with pauses. The last step can hold while the event lasts
  (a call's ring tone). A sound or an animation can be a list: each showing plays one at random.
- **Packs** are .zip archives of animations (for the Station 3 screen and the Minis' clock),
  sounds and moments. **Behaviour → Packs** imports one or more archives and stacks them in
  layers: the built-in behaviour always at the bottom, the packs above in order, the top one
  wins. Each pack turns on and off, and every speaker has its own. A pack is checked on the
  speaker with the same checks that play it; the same version of an installed pack is
  skipped, a newer one updates it, and one rejected archive does not cancel the others.
- **Your own packs:** your moment changes, sounds and animations live in packs of yours: create,
  rename, export them as a .zip, install them on another speaker. **Behaviour → Moments** shows
  what each moment does now and which layer that comes from; Customize copies it into your pack
  to change, and an installed pack can be copied into one of yours whole.
- **Behaviour → Sounds** lists every sound of the speaker and the packs, to play; add your own
  from any audio file (converted to WAV in the browser). The **LED** page browses the animations
  in folders, the firmware's and each pack's, and plays them on the screen without applying a pack.
  A pack's **Preview** shows all its animations looping in the browser, sending nothing to the
  speaker.
- Packs are built and checked on a computer (`tools/build.sh packtool`); the format and an
  example: [docs/asset-packs.md](docs/asset-packs.md).

**Controls and sensors (HA MQTT Discovery, one device per speaker)**
- LED ring effects (pulse, comet, blink, rainbow, warning beacons — blue, yellow, red-and-blue —
  voice-state presets) and timed ring animations
  for automations over MQTT (`ring/set`, `ring_animation/set`); as an HA `light` entity only with
  `ha_ring_light = true`. The speaker's own settings (durations, the dialog follow-up) live
  in its web app, not on HA's device card.
- Station 3's rear strip as a `light` with calibrated colours: a hue or a colour temperature from
  HA shows as meant (the speaker mixes in the white LED itself; the white point is the
  `ambilight_white` setting, sRGB by default; [docs/ambilight-color.md](docs/ambilight-color.md)).
  And a DDP receiver for it: point
  [LedFx](https://www.ledfx.app/) (or WLED tools) at the speaker as a 12-pixel DDP device and its
  effects play on the strip; without it, our own music effects (rain, VU, spectrum, energy,
  scroll, pulse) follow the music playing on the speaker, chosen and dimmed from HA
  ([docs/ambilight-stream.md](docs/ambilight-stream.md)).
- Front display: clock, a text message (long text scrolls), timed text overlays, countdowns.
  On a Station 3 the clock also comes with the date, as an analog one (bare hands and hour marks) or
  with the weather from Home Assistant: an icon and the temperature under the time
  ([guide](docs/guides/weather-on-display.md)).
- Clock auto-brightness from the ambient-light sensor (dims to barely visible in a dark room).
  Switch and manual level in HA.
- Volume (number + hardware keys with an on-display level; on Station 3 wiping the speaker or a palm
  on the ring leaves the volume alone, and the speaker looks pleased to be petted), mic-mute switch state, buttons as HA
  events, illuminance in lux (calibrated per speaker), room sound level and activity, uptime,
  health.
- Power self-check: USB-C PD contract voltage and a problem flag. On an unsuitable power supply the
  speaker says so once per boot.

**Music (Music Assistant player)**
- A Sendspin player for Music Assistant (`sendspin-host`): lossless music over the LAN, mixed with
  the assistant on the same speaker. Music ducks while the assistant listens, talks or rings a
  timer; the wake word works over the music; the player volume in MA is the speaker's volume.
  Optionally music gets a volume of its own, as on a phone (`volume_split`): the answers loud, the
  music in the background; the keys move it while music plays, and HA and the web app get a second slider.
- On the display: a new track's title runs once, pause / resume animations, and on Station 3 the
  spectrum under the clock while music plays (each can be switched off: `music_title`,
  `music_clips`, `music_levels`). Details: [docs/music-sendspin.md](docs/music-sendspin.md).
- On Station 3 and Mini 3 Pro: a Bluetooth speaker for a phone. Pairing from the web app, with the
  code checked on the phone and on the speaker; the rest of the time the speaker is hidden and
  takes no one else's pairing. Phone music ducks for the wake word and the answer, its track title and
  pauses show on the display; with the phone and Music Assistant both playing, the one started last
  plays (a setting, [docs/music-sources.md](docs/music-sources.md)). Details: [docs/bluetooth.md](docs/bluetooth.md).

**Operations**
- Logs can go to a syslog server on the LAN, kept on flash while it is unreachable; a network
  watchdog brings back a speaker whose Wi-Fi stopped passing data: it resets the Wi-Fi
  controller the way the stock firmware does, then reboots ([docs/storage.md](docs/storage.md)).
- Prometheus metrics at `/metrics`: memory, load, temperature, sensors.

**Keeps working without HA**
- Clock, volume keys, mute and the display run locally. If the broker or HA goes away, the ring
  pulses a dim red, and everything reconnects and re-publishes by itself.
- Time is kept from the LAN NTP server. The clock blinks its colon until the time is confirmed, and a
  stale clock after power-on is corrected right away.

**A web app on every speaker**
- Open `http://<speaker-ip>/` (login **admin / yastation** until you change it from the app):
  every speaker on the LAN in one list, found by itself; per speaker its sensors, the runtime
  controls HA has (display, expressions, brightness, volume…), a live LED preview with an
  animation browser, the Behaviour section (moments, packs, sounds, videos — above), the saved Wi-Fi networks (add one), its logs, a light-sensor
  calibration against a lux meter or a camera's exposure, every setting by topic with an explanation (most apply at once;
  where a restart is needed it is on trial and rolls itself back if the speaker gets worse), the
  login, and an update check.
- On a Station 3, **Behaviour → Videos**: your own clips for its screen (like Bad Apple). A video file
  is converted right in the browser and uploaded, no ffmpeg needed ([docs/assets.md](docs/assets.md)).
- One switch makes a setting or option shared by every speaker: they take this speaker's
  value and change together from then on; a speaker that was off catches up when it is back.
  Details: [docs/web-ui.md](docs/web-ui.md), [docs/settings.md](docs/settings.md).
- A speaker that is gone (reset, given away, dead) can be forgotten from any other one's app: it
  leaves the list, the intercom's rooms and HA. If it comes back, it shows up again by itself.

**Recovery when the Wi-Fi changes**
- Mute the mic, then hold the voice key for 5 s (the ring fills with yellow): the speaker becomes
  its own access point with
  a setup page that phones open by themselves. On it you list, add, edit and remove the saved Wi-Fi
  networks and set the home settings (broker, health probes, time servers and zone, Music
  Assistant). Nothing about the mode is persistent: leaving it, or a reboot, brings the normal
  Wi-Fi client back. A speaker with no saved network starts this access point by itself, and the
  page can add an SSH key. Details: [docs/wifi-setup.md](docs/wifi-setup.md).

**A button reset that brings the CFW back** (Mini 3 Pro and Station 3)
- `tools/golden.sh` puts the CFW into the image a factory reset restores. After a reset the speaker
  boots into the CFW with no one's keys or settings and starts its access point; a backup then
  makes it what it was. Details: [docs/guides/golden-image.md](docs/guides/golden-image.md).

**Bluetooth proxy for Home Assistant** (Station 3 and Mini 3, off by default)
- The speaker serves as an ESPHome Bluetooth proxy: it forwards what BLE devices in its room
  advertise and lets HA connect to them through it, as an ESP32 proxy does. HA finds it by itself
  and shows it linked to the speaker's MQTT device. Only the proxy, no ESPHome entities; the API is
  not encrypted. Details: [docs/esphome-api.md](docs/esphome-api.md).

**Intercom between rooms** (off by default)
- «Алиса, позвони в спальню»: a live two-way call to the speaker in another room, over the LAN
  only. The speakers use the vendor's own call processing (echo cancellation, neural noise
  reduction, gain control), so double talk works and nothing but the room's voice gets through.
- Answer with «Алиса» (say «Алиса, ответь»), «продолжи» or the voice key, decline with «стоп» or
  mute; in a call «Алиса,
  громче / тише / хватит». All of that is on the speaker's own spotters; HA only starts the call
  (an LLM tool script, or the target select and call button). Calls are signed and encrypted.
  Details: [docs/intercom.md](docs/intercom.md), HA setup: [docs/guides/ha-intercom-setup.md](docs/guides/ha-intercom-setup.md).

**Grafana alerts and notifications** (alerts off by default)
- The speakers take Grafana's alerts through the same MQTT broker (the MQTT contact point): a new
  alert flashes the ring by severity with a chime, a red pulse stays while it is on, a green flash
  when it resolves. All of them are moments a theme can redo.
- Each speaker has its own mode: off, quiet (light only) or loud (with sound, and the alerts you
  pick said aloud through HA). The mode is an HA entity, so a schedule can switch it. Label
  matchers pick which alerts a speaker takes.
- Notifications, apart from alerts: one-off events with a tone (good, info, bad) and nothing that stays
  on. "The washing is done" from HA, "the main line is back" from Grafana. A coloured flash, the text
  scrolling on the display, in the loud mode said aloud. Notifications have their own mode per speaker.
  Details: [docs/alerts.md](docs/alerts.md), setup: [docs/guides/grafana-alerts.md](docs/guides/grafana-alerts.md).

## How it is built

```
             Home Assistant (LAN)
        MQTT ▲            ▲ Wyoming (voice in/out)
             │            │
  ┌──────────┴────────────┴─────────────────────────────┐
  │ yastationd  (static Go binary, one per speaker)     │
  │  board profile ─ LEDs/display (sysfs) ─ keys (evdev)│
  │  ALSA: aplay (dmix) out, one arecord in, fanned out │
  │  timers · health · time sync · power · lux          │
  └───────┬──────────────────────────────▲──────────────┘
   raw mic│frames (stdin)   events (stdout)│ + clean 16 kHz voice (fd 3)
  ┌───────▼──────────────────────────────┴──────────────┐
  │ spotter-host  (C, native arch, dlopens the vendor   │
  │ front-end lib: AEC/NR + wake word + commands)       │
  └─────────────────────────────────────────────────────┘
```

- **One binary, many models.** Everything model-specific (LED names and count, display, keys,
  mixer controls, mic layout, front-end preset and models, sensors, power) lives in a **board
  profile** embedded in the binary and picked from the device tree. A new speaker is a new profile,
  plus a backend only if it has genuinely new hardware (for example a framebuffer display).
- **Persistent state** (ring, display mode, volume, brightness and so on) lives on the device's
  writable partition under `<cfw>`: `/bkupgrade/cfw` on some models, `/data/cfw` on others.
- The agent is a static armv7 binary, which also runs on models with a 64-bit userland.
  `spotter-host` must match the userland's architecture, because it links the vendor library.

## Supported speakers

| Board | Model | Status |
|---|---|---|
| `bergamot` | Station Mini 3 | full support, two units in daily use |
| `pickle` | Station Mini 3 Pro | full support (16-pixel ring, aarch64 userland) |
| `orion` | Station 3 | full support: voice with the stock wake word (NPU verifier), playback, volume, circular controls, ring, rear ambilight (with DDP effects), the 21×12 screen with the firmware's own animations, our pixel clock and fonts, music on the screen |

We don't port other models (Station 2, Station Midi, Mini 2); what is known about them, and where
to start for someone who has one: [docs/boards/](docs/boards/README.md).

## Installing

Installation is manual, over SSH to the speaker. How to get shell access to your own unit is out
of this project's scope: we assume you already have it.

- **Yourself:** building is in [docs/building.md](docs/building.md); installing, updating and
  removing in [docs/guides/deploying.md](docs/guides/deploying.md).
- **With an agent:** give this repository and access to the speaker to your coding agent (Claude
  Code and the like). [docs/guides/deploying.md](docs/guides/deploying.md) is written for it too, and
  [CLAUDE.md](CLAUDE.md) holds the rules for working on a speaker safely. It builds, installs and
  checks everything by itself.

The speaker's SSH server is our OpenSSH build: user certificates signed by your own CA, SFTP and
scp, modern algorithms including post-quantum key exchange. dropbear stays only as the failsafe,
for when OpenSSH does not come up: [docs/ssh.md](docs/ssh.md).
- **If something does not work:** collect a diagnostics archive (`<cfw>/bin/diag.sh` on the
  speaker, `tools/diag-build.sh` for the build and deploy; secrets are stripped by default) and
  attach it to an issue — [docs/guides/diagnostics.md](docs/guides/diagnostics.md). To look for the
  cause first, by symptom: [docs/guides/troubleshooting.md](docs/guides/troubleshooting.md).

## Repository

| Path | What |
|---|---|
| [`yastationd/`](yastationd/README.md) | The on-device agent: entities, config, build. Board profiles: `internal/board/profiles/` |
| [`spotter-host/`](spotter-host/README.md) | Voice front-end host (wake word, echo cancellation), per-arch build |
| [`sendspin-host/`](sendspin-host/README.md) | Music Assistant (Sendspin) player, a native helper on sendspin-cpp, per-arch build (zig) |
| [`web/`](web/) | The web app (Preact), embedded in `yastationd` |
| [`hass/`](hass/) | HA-side scripts the Assist agent can call (ring animation, show text) |
| [`tools/`](tools/) | Builds in docker (`build.sh`), multi-speaker `deploy.sh`, a read-only board survey, firmware-dump helpers |
| [`docs/`](docs/index.md) | Design docs, hardware notes, reverse-engineering findings — start at the index |
| [`docs/guides/ha-assistant-setup.md`](docs/guides/ha-assistant-setup.md) | Setting up the voice assistant in Home Assistant (STT, TTS, agent, pipeline) |
| [`docs/building.md`](docs/building.md) | Building |
| [`docs/guides/deploying.md`](docs/guides/deploying.md) | **For agents:** installing, updating and removing the CFW on a speaker |
| [`docs/porting-a-speaker.md`](docs/porting-a-speaker.md) | **For agents:** how to research a new speaker and add support for it |

## Repo hygiene

`dumps/` (raw firmware and device dumps) and `*.local.md` hold per-device secrets and personal
details. They are gitignored and must never be committed or shared. Committed files use placeholders
(`<speaker-ip>`, `<ha-host>`, …) instead of deployment values.

## Versions

Releases are `vX.Y.Z` tags; see [CHANGELOG.md](CHANGELOG.md). The running version shows in HA
(device card and the Version sensor) and in the web app. How to cut one: [docs/releasing.md](docs/releasing.md).

## License

MIT — see [LICENSE](LICENSE). Vendor software, firmware and models are not part of this repository
and are not covered by it; the CFW uses the copies already on your own device.
