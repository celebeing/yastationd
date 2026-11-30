# Adding a feature (agent guide)

How the CFW is built and the conventions a new feature follows, so it fits next to the rest
instead of beside it. For a new speaker model, read [porting-a-speaker.md](porting-a-speaker.md)
instead; for what a change must touch outside the code (docs, deploy, config examples, the vendor
repo), the "Changes that ripple" list in [CLAUDE.md](../CLAUDE.md).

**The short version.** A setting is a key in the registry. Every sound, animation, ring effect or
other show the speaker puts on in reaction to something goes through **moments**, our own
abstraction: code names the event, the theme stack decides what plays. An HA entity and its web app control
are one definition. The web app reuses the settings page's widgets and the LED page's painter. A
vendor library runs in a child process. Read the doc of the area first ([docs/index.md](index.md)), and say
in the doc what you built.

How the code of a feature is laid out (a package, a type of its own, what may be a method on
`App`), and the helpers that already exist: [code-structure.md](code-structure.md).

## Where things are

| Path | What |
|---|---|
| `yastationd/internal/app/` | the daemon: one `App`, a file per area (`voice.go`, `satellite.go`, `moments.go`, `packs.go`, `intercom.go`, `voiceid.go`…) |
| `yastationd/internal/config/` | the config: `registry.go` (every key), `config.go` (the `Config` struct and defaults) |
| `yastationd/internal/board/profiles/` | per-model hardware profiles ([porting-a-speaker.md](porting-a-speaker.md)) |
| `yastationd/internal/mqtt/` | the broker client, topics (`topics.go`), HA discovery (`discovery.go`) |
| `yastationd/internal/display/`, `hw/` | the display stacks and front renderers; the hardware (LEDs, ALSA, input, sensors) |
| `yastationd/internal/<feature>/` | self-contained logic with its own tests (`intercom`, `voiceid`, `wake`, `wyoming`, `sendspin`, `ambifx`…) |
| `yastationd/internal/{fsutil,pcm,child,testutil}/` | what several packages share: replacing a file atomically (`fsutil.WriteAtomic`: a file that is read back is never written in place), the WAV container (`pcm`), a child process kept running and its last words (`child.Supervisor`, `child.Tail`), the tests' helpers |
| `spotter-host/` | the C host of the vendor's voice libraries (wake word, VQE, voiceprints), one binary, several modes |
| `web/src/` | the web app (Preact), below |

The web app's files: `app.tsx` (the speakers list, a speaker's page, `GROUPS` and the tabs, the
card), `api.ts` (every API call and its types), `controls.tsx` (`Switch`, `Control` for an
entity, the controls tab), `settings.tsx` (the Configuration pages, `SettingRows`, `ShareSwitch`),
`moments.tsx` (the moments editor), `packs.tsx` (packs, sounds, the import, the previews),
`assets.tsx` (videos, the browser-side audio and video conversion), `voices.tsx` (the People tab),
`led.tsx` (the LED page, its playground and animation browser), `ledglass.ts` (the preview's
canvas: ring, strip, the glass), `log.tsx` (the log, the diagnostics archive), `wifi.tsx`,
`calibration.tsx` (the light sensor, the acoustic measurement), `ledframe.ts` (the front display
painter), `seg7.ts` (the 7-segment shapes), `ui.tsx` (small shared components: `Confirm`),
`util.ts` (`errText`, `plural`, `saveBlob`),
`style.css` (every style; tokens on top). The only check is the type check in the build (`tools/build.sh web`); there are no web
tests, so look at the page in a browser.

## Settings: a key in the registry

Every config key is described **once**, in `internal/config/registry.go`; that one entry gives the
parser, the settings page row (label, control, paragraph), the API and the sync between speakers.
The value itself is a field of `Config` with its default (`internal/config/config.go`), which the
registry entry points at; nothing else needs touching.
The rules (group, label, doc, the `Runtime` / `Sync` / `Advanced` / `Needs` / `Hidden` flags,
tests, both example configs, a key no section fits) are in [CLAUDE.md](../CLAUDE.md) and [settings.md](settings.md). Code reads a value
through `a.cfg()` at the point of use; a runtime key copied into a variable at start is a bug.

**A board default the owner may override** (a threshold, a calibration, a device path). The
board's value is a profile key ([porting-a-speaker.md](porting-a-speaker.md)); the owner's is a registry key
next to it, in one of two forms:

- a hardware value read once at start: the key wrapped in `overrideV(...)` in `registry.go`
  (it shows empty unless the file sets it), with an `apply` in its row of `boardKeys`
  (`internal/app/board.go`), which puts it over the profile at start when the file sets the key;
  a restart key, `Advanced`. Examples: `mic_channels`, `wake_model`;
- a value read at the point of use (through `a.cfg()`, so it may be `Runtime`): a key whose zero
  means "the board's", resolved by a small helper (`splOffset` in `roomsound.go` for
  `mic_spl_offset`; also `auto_brightness_min`, `preroll_ms`), its row marked `zeroIsBoard`.
  Its `Doc` says "0 uses the board's".

Both forms are a row of `boardKeys` with the board's own `value`, so the settings row shows what
the board would use.

Neither is `Sync` when the value is this unit's (a calibration); a preference over a board
default (a temperature to warn at) may be.

**An HA option** (a value HA and the web app both change often, e.g. `follow_up`, `auto_brightness`,
`voice_ignore_guests`) is not a config key but persisted state:

1. a field in `persistState` (`internal/app/state.go`), with its default;
2. the entity in `mqtt/discovery.go` (`entity_category: config`; behind a builder flag when the
   board or a setting decides whether it exists);
3. one row in `controls` (`internal/app/controls.go`): its object name, what a command does
   (`switchControl` / `numberControl` for an ON/OFF or a number kept in the state; else a
   handler), the state it publishes when the speaker connects, `.on(…)` when not every speaker
   has it, `.share()` if every speaker may share it. The command map, the first states and the
   list of shareable options are made from the rows (`TestControlsCoverTheEntities` fails for an
   entity with no row);
4. an entry in `OPTIONS` (`web/src/settings.tsx`: its group and paragraph), and a config key that
   belongs right under it goes in `AFTER`.

## Sounds, animations and the rest: moments

A **moment** is this project's own term: a named event in the speaker's life (`listening`,
`voice_error`, `call_incoming`, `voice_guest`, …) to which the speaker reacts with something seen
or heard. Every such reaction (a picture or an animation on the front display, a sound, a phrase,
a ring effect, or a sequence of these) goes through moments. Code never draws a picture or plays a
sound in reaction to an event: it fires the moment by name, and what the moment shows comes from
the theme stack (the owner's packs, installed packs, the board,
the built-in default). So the owner can change it, a pack can restyle it, and boards with different
displays each get something that fits. Design: [display-expressions.md](display-expressions.md)
("Moments"), [asset-packs.md](asset-packs.md).

- A new moment is an entry in `momentCatalog` (`internal/app/defaulttheme.go`: name, when it fires,
  its slot, priorities, TTL: `hook` shows it where its `placement()` says; a new slot is a constant
  in `slots.go`) and its default in `defaultTheme` there; per display kind (seg7, pixels) in
  `kindTheme` there when the kinds need different pictures.
  `defaulttheme_test.go` checks the two lists agree.
- Fire it with `a.hook("name")` (its catalogue slot and priorities) or `a.moment(slot, "name",
  ttl)`; a held one (its default is `held(…)`, shown until the code ends it) is ended with
  `a.endHook("name")` (its layers, its steps and its sound), one fired with `a.moment` with
  `a.shows.unexpress(slot)`. Not with
  `express()`, a sound player call or a ring effect of your own.
- What it shows: an expression, `anim:`, `sound:`, `phrase:`, `ring:`, `scenario:`, or steps of
  these (`{"steps": [...]}`); `a,b` picks one at random each time (a sound `a|b`: the first this speaker has). Prefer an existing expression
  or stock animation; a new picture ships as a default only if every display kind has one.
- **Rings and sounds a default can use**, which boards have which stock sound, and when a new
  moment may make a sound by default: [asset-packs.md](asset-packs.md), "What a default can use".
  In short: seen, not heard, unless the event must be heard; a sound one board lacks gets a
  fallback (`a|b`).
- Add it to the moments table of [asset-packs.md](asset-packs.md) (and
  [display-expressions.md](display-expressions.md) when it has per-kind pictures).
- What code still draws itself is a **reading**, not a reaction: a volume level, a countdown, a
  call's duration, a track title.

## HA entities and the web app: one definition

An entity is declared once in `mqtt/discovery.go`; HA gets it by discovery, and the web app shows
the same entity from the API's mirror of the speaker's state (`statemirror.go`): publish an
entity's state with `a.publishState(object, value)` (`publishStateEvent` for an event), any other
topic through `a.publish` / `a.publishEvent`, never straight to the client, so the web app and a speaker without
a broker see it too. Topics come from `Topics` (`mqtt/topics.go`); a topic shared by every speaker
(arbitration, voice events, shared settings) is a method there too. An entity that is the speaker's
own setting and clutters HA's device card goes in `WebOnly`.

## The web app

- **The speaker card's chips** (health, voice pipeline, mic off, power problem) are listed by
  hand in `app.tsx` (`chips`): a new problem `binary_sensor` reaches HA, the controls tab and
  `/metrics` by itself, but not the card; add a chip next to `power_problem`'s.
- A new page is a `Tab` in `GROUPS` / `TAB_NAMES` (`app.tsx`), shown when the speaker reports the
  feature (`features()` in `internal/app/webextra.go`).
- **Which widget for what** (a switch, not a checkbox; counts as badges; reordering; lists) is
  in [design.md](design.md#components-the-web-app), with the palette and copy rules.
- **Reuse the widgets.** A setting or option shown outside its settings page goes through
  `SettingRows` (`settings.tsx`): the same switch, number, select, share switch and paragraph as on
  the page (the People tab's Guests card is the example). Entities use `Control` (`controls.tsx`).
  Don't build a second checkbox for something the page shows as a switch.
- **The front display** is painted by `paintFront` (`web/src/ledframe.ts`) everywhere: the LED page
  under its glass, a pack's previews plain. Frames come in the LED preview stream's terms (drive
  values, hex; `internal/frametap`).
- No `alert` / `confirm` / `prompt`: confirmations are built into the page ("Really …? Yes / No").
- Writes from a control that moves (a slider) save once it rests, not on every step: a shared
  value goes over MQTT on every save.
- Build with `tools/build.sh web` (no node needed on the host; `web/README.md`'s `pnpm dev`
  against a real speaker is a convenience for those who have it); check it in a browser against a speaker
  or the simulator ([led-preview.md](led-preview.md): `ledsim -http`).

## The API

`/api/<area>[/…]` in `apiX` handlers registered in `webserver.go`, behind `a.authed`. Answer with
`writeJSON` / `writeErr` (`{error}` with a 4xx); return empty lists as `[]`, not `null`. Document
the calls in the area's doc.

## Vendor code and child processes

Anything that links the vendor's libraries runs in a **child process** (`spotter-host` and its modes:
`serve` for the wake word, `voice` for voiceprints), supervised by the daemon (restart with
backoff: `child.Supervisor`; its last words kept for the log: `child.Tail`; a stdin/stdout line
protocol): a crash there never takes the daemon or another feature
down. The daemon itself stays static Go. Read the vendor library's code before calling it (the
TFLite C API, for one, works only through the vendor's own op resolver: [voice-id.md](voice-id.md)).
Never run the vendor's stack to see what it does.

## Data on the speaker

Files under `<cfw>` (`a.cfwFile(name)`), written atomically (`fsutil.WriteAtomic`, `WriteJSONAtomic`: beside the file, then renamed),
small and bounded
(a cap, the oldest dropped). List every new file in [deploying.md](guides/deploying.md) ("What ends up on
the device"); personal or biometric data gets 0600 and a note on where it lives.

**Flash is a budget.** Minis have raw NAND with ~200 MB of writable space and speakers run for
years, so any write that repeats on its own needs thought. Say in the change how often it happens,
how many bytes, and in the worst case:

- **Nothing periodic reaches flash.** Counters, sensor readings, heartbeats, positions go to `/tmp`
  or stay in memory. A background write is justified only by data that must outlive a power cycle.
- **Log-like data is appended, never rewritten per event.** A file that grows gets a cap and is cut
  in one go, down to about half: the flash then sees each byte about twice, **whatever the cap**
  (1/(1−k), k being the share a trim keeps; [voice-id.md](voice-id.md), "How much is kept"). Keep
  the cap as large as the free space and the RAM allow; a smaller one saves no wear.
- **One trim trigger per file:** a rewrite costs the whole file, so a small category with a limit
  of its own must not start one. Keep per-kind limits, apply them at the common trigger.
- **Reads count too once a file is big:** don't load it whole on a timer, send it in chunks.
- **The failure paths are where this goes wrong.** Ask what the code does when the server is gone
  for a week or the file is full: both write amplifications found so far lived there.
- **Debounce what a person or HA drives** (`a.store.update` does), and record the file in
  [storage.md](storage.md)'s table.

## A clock face (a display mode)

A new way to show the time on a pixel screen is one row in `pixelFaces`
(`internal/display/faces.go`: its name, whether it fits a screen, its drawing) and the drawing
itself, a `faceFunc` on a `canvas` (`canvas.go`: bitmaps, fonts; cross-faded on the minute by
`faceFrame`). The Display select, the command, the persisted mode and the fallback to the plain
clock follow from the table (`internal/app/displaymode.go`). What the face shows besides the time
goes into `display.FaceData`; a face that needs something a speaker may lack (the weather: an
entity) says so in `App.faceOffered`. Its pictures go into `TestGoldenPixelFaces`. A face a
board may start in is also named in the board profile's `matrix.default_mode` check
(`internal/board/board.go`).

## A ring effect

One row in `ringEffectList` (`internal/app/effects.go`): a `preset` (colours and timing its own)
or a `shape` (any colour and period, for a step's `"ring"`), and its flags: `ha` puts it in HA's
effect list, `status` in the moments editor's list of status rings, `warning` makes it shine at
full and take the rear strip along. The drawing itself is a `display.RenderFunc` (`ring.go`).
Then regenerate `contract_ring_effects.golden` (read the diff) and add its frames to
`TestGoldenRingEffects`; name it in [asset-packs.md](asset-packs.md), "What a default can use".

## Tests

- Logic in its own package gets plain unit tests. In `internal/app` every test's `App` comes from
  `newTestApp(t, options…)` (`testutil_test.go`: `withRing`, `withPixels`, `withCFW`, `withSounds`,
  `withTopics`, `withConfig`…); never write an `&App{…}` literal in a test, add an option. The
  named fixtures are built on it: `newExpressApp` (display stacks), `themeTestApp`, `packTestApp` /
  `pixelPackApp`, `newWebApp` (the API over HTTP with a login), `newRegressApp` (sounds, a fake
  aplay), `fakeBroker` in `sync_test.go` (retained topics, several speakers).
- `internal/testutil` has what every package's tests share: `Log()` (a silent logger),
  `FakeBins` / `FakeBin` (stand-ins for aplay, arecord, the vendor hosts, on `PATH`),
  `Eventually(t, what, cond)`, `FreeUDPPort`.
- A child process is tested against a shell stand-in (`voiceid/host_test.go`,
  `app/voiceid_test.go`, `wake/callmode_test.go`).
- A behaviour moved behind a moment gets a pin in `regress_test.go`.
- No fixed sleeps for things that finish: `testutil.Eventually`; listen on `127.0.0.1:0`.
- `go test ./...` in `yastationd/` (the Go container: `tools/build.sh yastationd` runs it).
  Anything with goroutines, locks or timers also passes `go test -race` in its package.

### Golden files: what others see must not change by accident

Some tests compare the speaker's output with a file in `testdata/`, written by the test itself.
They pin what other people's setups depend on, and what was tuned by eye:

| Test (package) | Golden files | What it pins |
|---|---|---|
| `TestDiscoveryGolden` (`internal/mqtt`) | `discovery_min.golden`, `discovery_full.golden` | every HA discovery topic and config: entity ids, names, topics, options |
| `TestContractCommandSet`, `TestContractCommandEffects` (`internal/app`) | `contract_commands.golden`, `contract_command_effects.golden` | the command objects per feature; what each command publishes, persists and shows |
| `TestContractRingEffects`, `TestContractMoments`, `TestContractInitialState` (`internal/app`) | `contract_ring_effects.golden`, `contract_moments.golden`, `contract_initial_state.golden` | each ring effect by name with its colours and priority; the moment catalogue with where each shows and what it plays by default per display; the states a fresh speaker publishes |
| `TestGoldenSatelliteEvents` (`internal/wyoming`) | `satellite_events.golden` | the events a satellite sends to HA, byte for byte |
| `TestGoldenRegistry` (`internal/config`) | `registry.golden` | every setting in order: section, kind, range, options, flags, default (not the explaining texts) |
| `TestGoldenProfiles` (`internal/board`) | `<board>.golden` | every built-in board profile as parsed |
| `TestContractHTTPRoutes` (`internal/app`) | `contract_http_routes.golden` | the API's routes: login needed, methods refused, the error texts |
| `TestGolden*` (`internal/display`) | `pixel_faces`, `pixel_weather`, `pixel_text`, `seg7_scenes`, `seg7_to_pixels`, `ring_effects` | every frame the clock faces, the weather icons, text, numbers, countdowns and the ring effects draw, with levels |

The rules:

- **A golden test that fails is a finding, not noise.** Read the line it prints: either the change
  broke something others rely on (fix the code), or the change is meant.
- **A change that is meant:** regenerate in that package only (`go test ./internal/<pkg> -run
  '<Test>' -update`), read the `git diff` of `testdata/` line by line, and say in the commit
  message what changed for a user ("the Display select gains `clock_weather`"). A diff you cannot
  explain is a bug. Never regenerate to make a refactor pass: a refactor leaves these files alone.
- **Never edit a golden file by hand**, and never delete a case from the test to get rid of a diff.
- **Extend them with the feature:** a new HA entity or builder flag → set the flag in
  `TestDiscoveryGolden`'s full speaker; a new command or a new payload form → a line in
  `TestContractCommandEffects`'s cases; a new API route → its path in `TestContractHTTPRoutes`; a
  new config key shows in `registry.golden` (regenerate, check its flags are the ones decided); a
  new moment, ring effect name or board is picked up by its test on its own (regenerate, read); a
  new clock face, weather condition, glyph or ring effect → a picture in the matching `TestGolden*`.
- **Keep them deterministic:** fixed times (`goldenAt`), no wall clock in what is compared, nothing
  read from the host (paths, locale, time zone). A scene that starts its clock when it is made is
  sampled away from its edges and compared with a tolerance (`golden(…, tol)`), as the ring
  effects are.
- **The contract tests call nothing that writes outside the test's temp directory**: when adding a
  route to the list, add only what a GET or a refused method answers.
- A golden file is not a substitute for a behaviour test: logic (what happens after what) still
  gets its own test with named expectations.

## Examples to copy

| Pattern | Where |
|---|---|
| A watched condition → a diagnostic `binary_sensor` and a one-shot moment, once per boot | `internal/app/power.go` (`powerLoop`, `firstThisBoot`) |
| A held state moment, started on a change and ended on the way back, with a grace period | `internal/app/lifecycle.go` (`ha_lost` / `ha_back`, `a.endHook`) |
| An HA option end to end (state, entity, command, sync, web) | `voice_ignore_guests` (`state.go`, `discovery.go`, `voiceid.go`, `sync.go`, `settings.tsx`) |
| A child process with a line protocol, supervised | `internal/wake/wake.go` (`child.Supervisor`); started on demand: `internal/voiceid/host.go` (and its shell stand-in test) |
| A config key with a page section of its own | the `voice_id` group in `registry.go` |
| A web tab that reuses the settings rows | `web/src/voices.tsx` (the Guests card) |
| A board default the owner may override | `mic_spl_offset` (`splOffset`); `mic_channels` (`overrideV`, `boardKeys`) |
| Self-monitoring: what is watched and the patterns | [health.md](health.md) |

## Before you call it done

The "Changes that ripple" list in [CLAUDE.md](../CLAUDE.md) (docs, deploy, config examples, build steps, the
README, the vendor repo), then build and deploy to a dev unit and check it there; sound only on the
unit the owner allows. The commit message says what a user gets: the changelog is written from
it at release. A release walks [releasing.md](releasing.md).
