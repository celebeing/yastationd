# Asset packs and themes

Status (2026-10-29): phases 1–3 built and tested on the desk (Go tests), deployed to the dev
units; not yet tried with a real pack on a unit. Still open: a converter for animations
(GIF/PNG → `.led` / `.scled`), ring animations from files, a pack catalogue.

What the owner wants: download extra animations and sounds (an anime pack that swaps every face
for anime emotes; a Half-Life sound pack), apply them in one go as a preset, and save their own.
Packs live in their own repositories and are distributed apart from this one: the CFW repo carries
the format, the loader, the validator and a tool to build packs, never their content (rights
holders).

## The model

- **Moment**: an event in the speaker's life that it reacts to (`internal/app/moments.go`). Every
  reaction the owner may want to change goes through one: code that reacts to an event calls
  `moment()`, never a picture or a sound directly. A moment shows a **show**: a reference (an
  expression, an animation, a scenario) or a sequence of **steps**. A step can light the ring (and
  `outer`, the Mini 3 Pro's outer ring: an effect, `off`, or by default the ring's again), put
  an animation or text on the front display and play a sound, all at once; steps run one after
  another, and a step that shows nothing is a delay. So any combination of sounds and animations,
  together or in sequence with delays, is one show.
- **Pack**: an archive of assets (sounds, animations per display kind) and, optionally, the moments
  that use them. Installed on a speaker under `<cfw>/packs/<id>/`.
- **Theme stack**: the packs a speaker wears, in priority order (`theme`, a setting of each
  speaker; not shared for now). A moment, a sound or an animation is looked up in the stack from
  the top. Below every pack is **level 0, the built-in behaviour** (the default theme, the
  defaults per display kind and the board profile's `moment.<name>`, e.g. Station 3's silence):
  it can't be removed. Turning a pack on puts it on top: it overrides what is below it and only
  that (an anime faces pack and a Half-Life sound pack are worn together).
- **The owner's packs** (since v0.22): packs made on the speaker, marked `"editable": true` in
  their pack.json; any number of them (create, rename, reorder, turn on and off, export, remove).
  The Moments page edits one of them ("Edit in"): **Customize** copies a moment's aggregate (what
  it does now, from whichever layer) into that pack, where it is changed; removing it there lets
  the layers below show again. The first one is `custom`, "Your own". **Installed** packs (a zip
  from elsewhere) are read-only; **Copy to my pack** makes an editable copy (`<id>-mine`, "<name>
  (mine)", all its files) that takes the original's place in the stack.

Everything the speaker does in reaction to an event is a moment, the status indication included
(booting, HA lost, mute, calls, the timer's alarm, Wi-Fi setup): a theme can change all of it.
What code still draws is a reading, not a reaction: the volume level, a timer's countdown, a
call's duration, the setup gesture's progress, a track title, a video, HA's commands.

## Phase 1: sounds in moments, one hook per event

**Steps play sounds.** `scenarioStep` gains:

- `sound`: a sound name, played beside everything else (mixed through dmix: music and the
  assistant's answers go on); a newer sound in the same slot cuts the older one, other slots'
  sounds and a call's ring tone are not touched.
- `phrase`: a sound name played as speech: it stops other playback first (like the error phrase).
- `volume`: the volume of the step's `sound` or `phrase`, in percent of the speaker's volume
  (`"sound": "hm", "volume": 50`); absent or 100 = as it is, and never louder. The gain is the
  square of the share, as the music's volume under the speaker's is, so 50 sounds about half as
  loud (−12 dB) and 25 a quarter. It is applied to the samples on the way to aplay (the mixer
  has one volume), goes with the sound into the layers per surface, and repeats with a held
  step's sound. A reference (`sound:hm`) has no volume: write a step. `say` is not covered (Home
  Assistant's voice comes as a reply).
- `say`: words, not a file: Home Assistant says them in the assistant's voice
  (`"say": "Спокойной ночи."`; [alerts.md](alerts.md), "Saying aloud"). The text is taken as it
  is (no random choice, no fallbacks). It needs HA and the Say aloud automation, comes a second
  or two after the step starts, and the step does not wait for it: give the step its own `ms`.
  `say` is on the sound surface: a layer above with a sound, a phrase or words of its own takes
  its place, and `"say": "none"` empties it.

A sound name resolves through the theme stack (`sounds/<name>.wav` of each pack, top first), then
`<cfw>/sounds/<name>.wav` (the decoded stock sounds, `make sounds`), else it is silent. A step with
a sound and no `ms` lasts as long as the sound, so sounds chain one after another; a step with
nothing but `ms` is a pause. A held last step repeats its sound (1.5 s apart) until the moment
ends: the ring tones. A name may list fallbacks, `calls_ringing_incoming|notification_sound`.

**Random choices.** A sound, a phrase, an animation or an expression may name several, comma-separated:
`"sound": "neco_short_1,neco_short_2,neco_grunt_1"`, `anim:happy_a,happy_b`, a bare `happy,wink`.
Each showing picks one at random among those this speaker has (a held step picks again on every
repeat); the choice counts as available when one of them is. A name in the choice may still list
fallbacks (`a|b,c`). The Moments editor edits a choice as "a or b" ("+ or" adds a name, ✕ takes one out).

**Hooks.** Every event the CFW reacts to is a moment in the catalogue (`momentCatalog`,
`internal/app/defaulttheme.go`), with its slot, its front and ring priorities, its TTL and,
for a call, when its ring yields to the voice stages (ringing: the listening window after
«Алиса»; in a call: that and an Assist session in the call). Code calls `hook(name)` (the voice
stages: `moment()`), and `endHook(name)` for a held one. A voice stage fired again while its show runs (HA sends
several events per stage: detection, transcribe, voice-started) goes on with its TTL renewed, so
its sound plays once; a hook fired again (a second volume key) starts over. The default theme (`defaultTheme`, and
`kindTheme` per display kind) does what the CFW always did, so nothing changes until a theme
says otherwise; events the CFW reacted to with nothing get a moment too, empty by default: the
places other assistants beep.

| Moments | Default |
|---|---|
| `booting`, `boot_failed` (held) | blue / red pulse, the `booting` animation, else a dark front |
| `listening`, `thinking`, `speaking`, `waiting`, `dialog_end`, `arbitration_lost`, `media_pause`, `media_resume`, `startup` | as before ([display-expressions.md](display-expressions.md)); no sound |
| `voice_error`, `voice_muted`, `reply_timeout`, `voice_cancelled`, `wake_busy` | the expressions `error`, `mute`, `sad`, `blink`, `busy` |
| `voice_unavailable` | a bright red pulse and phrase `something_went_wrong` |
| `voice_guest` | voice ID ignored a request from a voice the household doesn't know: the expression `angry` (else `sad`) ([voice-id.md](voice-id.md)) |
| `volume_change` / `volume_edge` | sound `volume_sound` / nothing |
| `ring_petted` | the expression `happy`. Station 3: a palm or a cloth on the volume ring (three pads or more at once); the volume it moved is put back ([input.md](input.md), "Palm rejection") |
| `announce` | sound `notification_sound`; the announcement waits for its sounds |
| `announce_end` | nothing. Fires when an announcement has played to its end, an alert's or a notification's spoken text included (those start with their own moment, not `announce`): a pack's closing chime. Not with `announce_chime` off, not after an announcement that was cut, not after what an automation says in answer to a request ([voice-slow-replies.md](voice-slow-replies.md)), and not while a call rings (HA asked whether to take it and the speaker listens) |
| `mic_muted` (held) / `mic_unmuted` | the amber ring on Station 3, nothing on the Minis (their switch lights the ring's red in hardware) / nothing ([status-indication.md](status-indication.md)) |
| `ha_lost` (held) / `ha_back` | a dim red pulse / nothing |
| `power_problem` | phrase `no_power` |
| `bluetooth_connected` / `bluetooth_disconnected` | a blue flash and, on Station 3, the firmware's `bluetooth_connected` screen pattern / that screen's `bluetooth_disconnected`, nothing on the other boards ([bluetooth.md](bluetooth.md)) |
| `call_outgoing`, `call_incoming`, `call_connected` (held) | green comet, green blink, blue breath; the call animations; ring tones `calls_ringing_*` (incoming else `notification_sound`), `calls_connected` (else the announce chime, as before) |
| `call_ended`, `call_cancelled`, `call_missed`, `call_busy`, `call_failed` | a white flash and `calls_ended`; the flash; nothing; `error` and `calls_busy`; `error` |
| `timer_started` / `timer_finished` (held) | nothing / the amber blink, `ringing` (else a blinking 00:00) and the built-in beep, unless the show has a sound of its own |
| `wifi_setup` (held), `wifi_setup_failed` | the yellow comet and the setup scene; `error` |
| `alert_firing`, `alert_firing_warning`, `alert_firing_critical` | a Grafana alert fired ([alerts.md](alerts.md)): a white flash, an amber blink, a fast red blink, each with `notification_sound`; in the quiet mode without the sound |
| `alert_active` (held) / `alert_resolved` | a red pulse while an alert is on (never a sound) / the green flash |
| `notify_good`, `notify_info`, `notify_bad` | a one-off notification by its tone: a green, white, amber flash, each with `notification_sound`; in the quiet mode without the sound |
| `goodnight`, `goodmorning` | HA's bedtime and morning routines (`scenario/set goodnight` / `goodmorning`, which fire the moments): the built-in scenarios of those names, a blink then the sleep face / the sleep face, the eyes, happy; no sound (a pack adds one, or words: `"say"`). They play in the scenario slot: `scenario/set {"stop": true}` ends them |

Station 3's profile keeps its old silence: `moment.volume_change`, `moment.announce` empty and
`moment.voice_unavailable = ring:unavailable` (orion.conf).

### What a default can use

**Ring effects** (`internal/app/effects.go`, the table `ringEffectList`: a row per effect). Named: `listening` (cyan pulse), `thinking` (white
comet), `speaking` (green pulse), `error` (red blink), `success` (green flash), `boot` (cyan
comet), `waiting` (dim slow white comet), `busy` (white flash), `rainbow`, the warning lights
`beacon_blue`, `beacon_yellow` (a beam turning round the ring over a dim glow, 700 ms a turn) and
`beacon_red_blue` (an emergency strobe: one half flashes red three times, then the other blue),
and the status rings. The warning lights shine at full whatever `led_*_brightness` and the light
sensor say (a warning has to hold its own beside Station 3's bright ambilight), and take the rear
strip along (below).
The status rings (`status` in the table): `mute` (solid amber), `booting` (blue pulse), `boot_failed` (red pulse),
`degraded` (dim red pulse), `unavailable` (fast red pulse), `calling` (green comet),
`call_ringing` (green blink), `in_call` (slow blue pulse), `call_end` (white flash), `alarm`
(amber blink), `setup` (yellow comet), plus `waiting`, `busy` and `success` from the first list. Shapes in any colour and period (rows with a `shape`):
`pulse`, `comet`, `blink`, `flash`, `beacon`, `solid`.

**The rear strip follows the ring** (Station 3, `internal/app/stripfollow.go`): a ring layer can
take the ambilight along, which then shows the light of the ring's pixels at the back
(`ring.rear` and its neighbours, `display.StripFromRing`), less the ring's dimmest pixel and
stretched back to full: dark while nothing passes the back, full as a beam sweeps past, the
rear half's colour of a strobe. It renders the same effect at its own faster tick, in phase with
the ring, and only while that layer is the ring's top; then the strip shows what it would have
(the HA light, a DDP stream, the music effect), its state untouched. The warning lights always
do this; any other step's ring does with `"strip": "follow"`. A new status gets a named ring (a row of
the table marked `status`, so the moments editor offers it) rather than a shape with a colour in the
default theme. Keep the colours' meaning in the effects above: amber = muted or
attention, red = something wrong, yellow = the Wi-Fi setup mode, blue = booting or in a call, green = a call or success, cyan
and white = the voice stages.

**Stock sounds** (`SOUNDS` in `yastationd/Makefile`: `make sounds` copies them from the speaker's
own firmware and decodes them into `<cfw>/sounds/`; a name the firmware lacks is skipped). Found
in our firmware dumps:

| Sound | Mini 3 (0.369) | Mini 3 Pro | Station 3 |
|---|---|---|---|
| `volume_sound`, `notification_sound`, `something_went_wrong`, `no_power` | yes | yes | yes |
| `calls_connected`, `calls_ended`, `calls_busy`, `calls_ringing_incoming`, `calls_ringing_outgoing` | yes | yes | yes |
| `backend_unavailable` | yes | — | — |
| `battery_hot` (not in `SOUNDS`) | — | yes | — |

So a default that names a sound only one board has needs a fallback (`battery_hot|notification_sound`),
and a new stock sound is a line in `SOUNDS` plus a row here. The firmware's other phrases (the
whole TTS bank) are listed in [research/tts-decompile.md](research/tts-decompile.md); they are the
vendor's audio, so they are taken from the speaker at install time and never committed.

**Sound in a new moment.** A moment that fires without the owner doing something (a monitor, a
timer, a peer) makes the speaker speak up on its own, at any hour, on every unit. So its default
is seen, not heard (a ring, an expression), unless the event needs to be heard (a call, a timer,
a supply that can't power the amp); the owner can add a sound in the Moments editor. Test a
moment with sound only on the unit the owner names ([CLAUDE.md](../CLAUDE.md)).

**Regression.** `internal/app/regress_test.go` pins every reaction moved into moments to what the
code before did (slot, priorities, TTL, the effect's colour and period, the clip or its
fallback, the sound and how it plays, the conditions), with no packs and no owner's moments; a
change to the default theme must keep it green or change it on purpose.

**The web app:** a sound or a ring effect as a candidate; in a sequence, a sound (or speech)
beside any step with its volume in percent, sound and pause steps, a colour and period for the
ring shapes, and a fallback front for an animation the display lacks. The catalogue lists the sounds this speaker has.

## Phase 2: the theme stack and packs on the speaker

`internal/app/packs.go` (the packs on the speaker), `packs_install.go` (an archive checked and installed),
`packs_theme.go` (the stack worn), `packs_api.go` (the web API).

- `theme` (a list, runtime): pack ids, top first. Empty = the default theme alone. **Not shared
  between speakers (since v0.21.2):** a shared stack named packs the other speakers did not have,
  applied to all with one click, with no undo and no error. Sharing comes back with a way to send
  the packs along.
- `theme_here` (a list, runtime): v0.21.1's "Apply here", worn in place of `theme` while it is
  set; the Packs page edits whichever of the two is in force. A pack removed from the speaker
  leaves both lists; a `theme_here` that loses its last pack stays as `custom` alone.
- `<cfw>/packs/<id>/pack.json` + files. The lookups (moments, sounds, animations) read the stack
  at the point of use; an animation in a pack overrides by its exact name, before the stock
  candidates of a semantic name (`listening` in a pack beats the firmware's `alice_listening`).
- The owner's packs are directories under `<cfw>/packs/` like any other, their pack.json marked
  `"editable": true` (an installed archive's mark is dropped: installed means read-only, and an
  install over one of the owner's packs is refused). Their moments for this speaker are kept
  under its display kind (`pixels-21x12`, `seg7`; `any` without a display). Code:
  `internal/app/ownpacks.go`.
- `custom` ("Your own") is worn **on top** when the theme list does not place it, so the owner's
  edits win by default; the Packs page writes the stack it shows, and a stack without custom is
  stored with `-custom` (custom off).
- An old `<cfw>/moments.json` (where the owner's moments lived up to v0.21) is folded into
  `custom` at start and renamed `moments.json.old`; a broken one is only renamed.
- A pack's animation directories feed the front display's pack layer (`display.Seg7Front.Packs`,
  `PixelFront.PackPatterns`), re-pointed when the theme key changes or a pack is installed.
- A pack the stack names but the speaker lacks is skipped (the web app says which and offers the
  upload).
- The installed packs are read at start, after an install or a removal through the API, and on
  every `GET /api/packs` when the directory changed (a pack's directory or its `pack.json` time):
  a pack copied into `<cfw>/packs/` by hand or a script shows up when the Packs page is opened.
- `@<pack>/<name>` names one installed pack's animation for this display whether the pack is
  worn or not: the LED page plays a pack's animations with it before it is applied, and a
  moment or a `display/cmd` `clip` may use it too.

### Layers per surface (2026-11-11)

A moment's show has three surfaces: the **front** display, the **ring**, the **sound**. The top
layer (the first pack in the stack that defines the moment, else the built-in theme) decides the
moment, but only for the surfaces it names; a surface it leaves out comes from the next layer
down that names it, down to the built-in theme (`internal/app/layers.go`). So a picture-only pack
keeps a call's ring tone and its green blink, and a sound pack keeps the pictures.

- **"Nothing" on purpose:** `"sound": "none"`, `"ring": "none"`, `"anim": "none"` in a step, or the
  references `sound:none`, `ring:none`, `anim:none`, name a surface as empty; it stays empty.
- The ring from below is kept under the whole show (its first ring effect); the sound from below
  runs beside it in a slot of its own (`<slot>#sound`) with the steps' timing, a held last step's
  sound repeating as a ring tone; both end with the moment.
- The top layer still decides alone whether the moment shows: if none of its shows plays on this
  speaker, or it is an empty list (the moment turned off), nothing shows.
- Found on a Station 3 whose drawn-faces pack set `call_incoming` to its `ringing` animation alone:
  until then a moment's entry replaced the whole show, and the call rang silently.

## Phase 3: packs in the web app

Behaviour → Packs (`web/src/packs.tsx`): the theme stack this speaker wears (up/down, turn off),
the built-in behaviour under it; **Your packs** (Preview, Play on the speaker, an on/off switch, Rename,
Export, Remove; a new one by name); **Installed** (Preview, Play on the speaker, an on/off switch, Copy
to my pack, Remove); import one or more `.zip` archives. The browser sends each archive by itself
and reports its result: installed, updated (another version of an installed pack: from → to), or
skipped (the same version is installed); a rejected pack never stops the rest. **Preview** opens
an overlay with every animation of the pack for this speaker's display, looping in the browser
(nothing goes to the speaker): the frames come from the speaker in the LED preview stream's terms
(drive values, the display as the stream's `/info` describes it) and are painted by the LED page's
own painter (`web/src/ledframe.ts`), plain, without its glass; a tile repaints only when its frame
changes and only while it is on screen.
Behaviour → Sounds:
every sound by name and the pack it comes from, Play (on the speaker), add one to one of the owner's
packs (any audio the browser decodes, converted to WAV there) or remove one from it. Behaviour →
Moments: "Edit in" one of the owner's packs; per moment the layer it comes from (a pack, or
built-in), Play, Customize / Edit; a note when the moment comes from a pack above the one edited.

The LED page's animation browser (`AnimBrowser` in `web/src/led.tsx`, a column view) walks the
animations as folders: "In force" (the firmware's and the worn theme's, by the names moments use;
the stock ones are paths like `oknix/…`, so subfolders) and one folder per installed pack; a click
plays it on the speaker, and a search box finds across all of them. Its open folder is kept in the
address (`#led/@<pack>`), which is how the Packs page's "Play on the speaker" links a pack.

API (behind the login): `GET /api/packs` → `{packs: [{id, name, version, author, source,
license, displays, editable, moments, sounds, anims, fits, bytes, position}], stack, here,
target, display, missing, free, max_bytes}` (`stack`: what this speaker wears, top first;
`here`: it comes from `theme_here`; `target`: the owner's pack edits go to by default); `PUT
/api/packs[?same=skip]` (the zip, ≤ 32 MB, ≤ 64 MB unpacked; installs it, or replaces the
installed pack of its id; `same=skip` leaves the same version as it is; the answer's `imported`:
`{id, version, updated, was, skipped}`); `GET /api/packs/<id>/anims/<name>` (an animation for the
preview: `{screen: [w, h], seg7?: {…}, frames: [{screen | seg7: hex, ms}]}`, checked again on
the way); `POST /api/packs/new {"name"}`; `PUT
/api/packs/stack {"stack": [ids], "here": bool}` (the stack worn; custom left out = off); `POST
/api/packs/<id>/apply[?here=1]`, `/copy`, `/rename {"name"}`; `DELETE /api/packs/<id>`; `GET
/api/packs/<id>/export?id=&name=` (custom needs another id); `PUT|DELETE
/api/packs/<id>/sounds|anims/<name>` (the owner's packs only). Moments: `GET
/api/moments[?pack=<id>]` → `{moments, catalog, target, editable: [{id, name, on}]}` (each
moment's `custom` is that pack's own entry, `from` the layer in force, "" = built-in); `PUT|DELETE
/api/moments/<name>[?pack=<id>]` (the owner's packs only; 422 for an installed one).

## The pack format

A zip with `pack.json` at its root:

```json
{
  "id": "anime-faces",            // a-z0-9 and -, up to 40
  "name": "Anime faces",
  "version": "1.0.0",
  "author": "…", "source": "…", "license": "…",
  "displays": ["pixels-21x12", "seg7"],
  "moments": {                    // optional; by display kind, "any" for every one
    "any":    { "listening": [ { "steps": [ { "express": "listening", "sound": "wake" } ] } ] },
    "pixels-21x12": { "dialog_end": [ "happy" ] }
  }
}
```

Files: `sounds/<name>.wav` (PCM WAV: aplay plays it through dmix), `anims/pixels-21x12/<name>.led`
(screen patterns, `display.ParseLed`'s format), `anims/seg7/<name>.scled`. Everything is
parsed by the daemon's own loaders on upload; a file that fails, a name outside `[a-z0-9_-]`, a
path outside the pack or an archive over the size limit refuses the pack. The pack's own names
should be prefixed (`hl_`, `anime_`) where they are new, so two packs don't collide; a name that
matches a stock one replaces it on purpose.

`cmd/packtool` builds and checks a pack on the host with the speaker's own checks: `make pack
PACK=<dir>` zips a pack directory (dot files left out) and checks it; `make pack PACK=x.zip`
checks an archive. To come: GIF/PNG frames → `.led` / `.scled`, mp3/ogg → WAV.

## Open

- Ring animations from files (keyframes per pixel): the ring is procedural today; a pack can only
  pick effects and colours.
- A catalogue of packs fetched by the browser (a JSON index on a host with CORS; GitHub Releases
  assets have none): later, manual upload first.
