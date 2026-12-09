# Display expressions: surfaces, expressions, scenarios, moments

Status (2026-10-25): working on the seg7 front display (bergamot, pickle) and the ring; checked by
eye on bergamot. Orion's 21×12 pixel screen plays the firmware's own screen animations for the
expressions (host-tested against the 3.21 dump, **not yet seen on glass**); its clock, text and
numbers are still the seg7 picture drawn as pixels (see "Front displays").

## Three layers

1. **Surfaces** — ring, front display, rear ambilight, later anything else. Each keeps its own
   layer stack, priorities and catalogue of scenes for its capabilities. Surfaces are independent:
   models differ in which they have (6/16/36-px rings, seg7 or pixel fronts, an ambilight on one
   model only), several owners use them at once (the voice on the ring while HA shows text on the
   front, the user's ambilight as a plain lamp), and a failure or a test stays local.
2. **Expressions** — semantic states: `listening`, `thinking`, `speaking`, `error`, `boot`,
   `ringing`, `pause`, `next`, `previous`, `happy`, … The app calls `express(name)` and never
   addresses surfaces. A per-board map says what each expression shows on each surface and at what
   priority; a surface the board lacks, or a scene not available on it, is skipped. The stock
   firmware is organised the same way: one event name per pattern directory (`clock/`, `ring/`,
   `oknix/`, `panel/`, `screen/`).
3. **Scenarios** — named compositions in time: steps in sequence or in parallel, each a surface +
   scene + duration or a whole expression. Callable from HA by name or as inline JSON. Built-in ones
   live in the repo; the user's in `<cfw>/scenarios/`.

4. **Moments** — what happens in the CFW's life that the speaker reacts to: `startup`,
   `dialog_end`, `alarm`, `volume`, `call_connected`, `bluetooth_connected`, … The app announces a
   moment and never picks the picture: a per-platform table maps the moment to an expression, a
   scenario or a display-native animation (section "Moments").

Synchronisation without coupling: every surface renders from the same render-loop tick, and a
scenario starts its layers with one start time, so animations on the ring and the front stay
frame-aligned. All layers of one expression or scenario share a slot name, so a cancel or TTL
removes them everywhere. Conflicts are resolved per surface: a timer ring that pre-empts a scenario
on the front leaves its ring part running, and the front returns to the scenario afterwards. The
rear ambilight is never part of an expression (it is the user's lamp); only a scenario that names
it explicitly drives it.

## Front displays

The app never draws the front display itself. It asks a `display.Front` (`internal/display/front.go`),
the catalogue of one kind of display, for a **scene** or an **animation**, and pushes what it gets
onto the front stack:

- **Scenes**: the clock (and the clock before the first time sync), static or scrolling text, a
  number, a countdown, the Wi-Fi setup face. Each kind of display draws them its own way.
- **Animations**: `Anim(name)` resolves a semantic name (every expression, plus `booting`,
  `call_incoming`, `call_outgoing`, `setup`) or a plain animation name to an animation native to
  the display. An entry with no candidates means "this display has none": the expression then has
  no front part there (as `error` on seg7, or `sad` on orion).

| Kind | Scenes | Animations |
|---|---|---|
| `Seg7Front` (bergamot, pickle) | 4-digit seg7 pictures | the stock clock clips (`.scled`, below) and ours, via the candidate names in `seg7Anims` |
| `PixelFront` (orion) | the clock natively ("The pixel clock" below); **fallback** for the rest: inherited from `Seg7Front`, drawn by `Seg7ToPixels` (3×5 font doubled vertically) | the firmware's screen patterns (`.led`, below), via `pixelAnims` |

A layer's frame (`FrontFrame`) is either a seg7 picture or native pixels. A pixel screen draws a
seg7 picture through `Seg7ToPixels`; that is the fallback for every scene that has no pixel drawing
yet. To draw a scene properly on a pixel screen (a real pixel clock, a volume arc from the stock
`rcu_volume/` patterns), override that method on `PixelFront`; nothing in the app changes.
Animations are never converted from seg7 to pixels: a semantic animation the screen has no pattern
for is simply not shown. The only seg7 content a pixel screen draws as pixels besides the scenes is
HA's hand-made seg7 `frames`.

## The pixel clock (orion)

`internal/display/pixelclock.go`, chosen in the LED preview (2026-10-26). Our own bitmap fonts,
drawn in perceived intensity and turned into drive values with `matrix.gamma` and the display
brightness at the end, so half-tones look half as bright on the glass.

- `clock`: `H:MM` in square 4×9 digits — 1-px strokes, right angles, no serifs, the 1 a single
  right-hand stroke, the plain look of the Mini's seg7 clock; with two hour digits the line is
  exactly the 21 columns (4+1+4 +1+1+1 +4+1+4); no leading zero, the line is centred. The colon
  is steady.
- `clock_date` (a display mode of its own): `H:MM` over `DD.MM` in 3×5 digits, the date at 45 %.
  Offered only where the two lines fit (pixel screens of 19×11 or more; not the minis' seg7): HA's
  Display select lists it only there, the command is refused elsewhere, and a stored `clock_date`
  reads as `clock`.
  A seg7 display has no room for both and shows the clock. Orion's default face
  (`matrix.default_mode = clock_date` in its profile: the mode of a fresh state, before HA sets
  one).
- `clock_analog` (a display mode of its own, pixel screens): bare hands and hour marks, below.
- A minute change cross-fades the old picture into the new one over 600 ms. It needs no state:
  in the first 600 ms of a minute the frame mixes the previous minute's picture in.
- Before the first time sync: only the colon, blinking (orion shows the time at once: its RTC keeps it, `platform.rtc_backed`).

## The analog clock (orion)

`internal/display/analogclock.go`, the `clock_analog` display mode, offered where the screen is at
least 11×9 (HA's Display select lists it only there, a stored `clock_analog` reads as `clock`
elsewhere). Bare hands, no numbers, twelve hour marks; drawn in perceived intensity like the other
faces and cross-faded on a minute change the same way.

- **The dial is 21×11 with its centre on the pixel (10, 5);** the screen's last row stays dark. With
  12 rows the centre would fall between two rows, and the 3 and 9 marks and every horizontal hand
  would straddle two rows (a doubled stroke or a smear).
- **Hour marks:** where each hour's true direction from the centre meets the dial's edge, rounded
  to a pixel; 12, 3, 6, 9 at 0.4, the others at 0.2, all dimmer than the hands.
- **Minute hand:** in its true direction, from the centre toward the edge, ending in the pixel next to
  the hour marks (1 px short of the edge), so its length changes with the direction: 4 px toward 12
  and 6, 9 px toward 3 and 9. Only its outer 40 % is drawn: a tip apart from the hour hand.
- **Hour hand:** 0.65 of the minute hand's length in its own direction (the two keep their proportion
  all round the non-square dial), 1.6 px thick, from the centre; it moves with the minutes.
- **No antialiasing:** a pixel is lit when the hand covers at least half of it. Half-tones on this
  screen read as blur.

How it was chosen (2026-11-15): more than 800 faces were rendered for all 720 hand positions and scored by
how far away the time can still be read — a model of the eye (each LED a soft dot, blur growing with
distance, in linear light) and an ideal observer picking the nearest of the 720 pictures, its noise
set so the digital clock fails exactly at "1×". The face that scored best (a minute bar on the
screen's border, ~2.5×) was turned down as too alien; this one, chosen by the owner, reads about 1.5×
as far as the digital clock in that model. What the model showed:

- hands from the centre with only their length to tell them apart merge into one bent line; the
  minute hand as a separate tip near the edge fixes that;
- a dim hour hand drowns next to a bright minute hand (1:08 and 2:08 nearly the same);
- a minute hand stopping with an empty pixel before the mark is no longer than the hour hand toward
  12 and 6, and reading falls below the digital clock;
- antialiasing scores a little worse than none;
- hour marks cost the ideal observer 5–10 % (it knows the geometry anyway); people asked for them.

## The clock with the weather (orion)

`internal/display/weather.go`, the `clock_weather` display mode: `H:MM` in the 3×5 digits on rows
0–4, row 5 dark, then the weather line on rows 6–11: an icon of HA's condition in an 8×6 box on
the left, the temperature in the 3×5 digits right-aligned (a 2-px minus, a 2×2 degree; a two-digit
frost such as `-15` has no room for the degree and goes without). Offered only where it fits and a
`weather_entity` is set: HA's Display select lists it only then, the command is refused otherwise,
and a stored `clock_weather` reads as `clock`. Cross-faded on a minute change like the other faces.

- **The data:** Home Assistant pushes it over the ESPHome API, as it does to an ESPHome device's
  `homeassistant` sensors ([esphome-api.md](esphome-api.md#home-assistants-states)): a weather
  entity's state (the condition) and its `temperature` attribute, or a sensor's state alone;
  `weather_temperature_entity` takes the temperature from a sensor of the owner's instead
  (`internal/app/weather.go`; [guides/weather-on-display.md](guides/weather-on-display.md)). HA
  sends the values when it connects and on every change, so nothing polls. Kept in memory only.
  Without a temperature (none yet, HA's `unavailable`), or 3 hours after HA's connection is lost,
  the line shows a dim `--°`. A condition without a picture shows the temperature alone, centred.
  An MQTT topic fed by an HA automation was built first and dropped: it needed an automation the
  owner had to import, and a periodic republish to tell old weather from current.
- **The dark row** between the time and the icons is what makes the face read: with the icon
  starting right under the digits (first try, a 7-row icon) the two ran into one shape.
- **The icons** (6 rows): a sun of a 4×4 disc and eight rays; a crescent moon with a slowly
  twinkling star; for `partlycloudy` the sun dimmed to 0.6 behind a bright cloud with a dark pixel
  cut round it (the sun bright behind a dim cloud read worse); a two-bump cloud for `cloudy`; three
  bands at 0.6 for `fog`, shifting a pixel now and then; three lines with curls for wind, a bright
  gust running along them; a bold `!` for `exceptional`.
- **Precipitation is told by motion:** a 3-row cloud over 3 rows of what falls: rain is 2-px streaks
  falling in 750 ms, pouring four streaks in 500 ms, hail single dots in 500 ms. Lightning is a dim
  cloud and a bright bolt, the cloud flashing twice every 3 s.
- **Snow has no cloud:** two 3×3 plus-shaped flakes drift down through the whole box in 3 s,
  wrapping round; sleet is one flake and two rain streaks falling the full height. Snow as slow dots
  under the cloud (the first try) read as rain in a still glance, the owner did not see it as snow
  at all; a flake under a cloud ran into the cloud with no room for a dark row between.
- All the motion is computed from the wall clock, no state.
- Chosen by eye from rendered sheets under the glass model of `cmd/demoreel`
  (`YASTATIOND_WEATHER_SHEET=<file> go test ./internal/display -run TestWeatherSheet` dumps every
  condition's frames); not yet seen on glass.

## Text on the pixel screen (orion)

`show_text`, the `message` display mode, `display/cmd` text, numbers, timers and the intercom's
call timer are drawn in our own bitmap fonts (`internal/display/pixelfont.go`, `pixeltext.go`),
like the clock: perceived intensity, the screen's gamma at the end.

- **Fonts:** `font7` (7 rows, ~5 px wide) and `font5` (5 rows, ~3 px wide; wide letters 4–6).
  Latin and Cyrillic capitals (lower case is drawn as upper case; Cyrillic letters shaped like
  Latin ones share the glyph), digits, `. , ! ? : ; - — + ± = / \ ( ) [ ] % ° " ' * # _ < > « »
  № … & @ $ € ₽ ^ ~ | ♥`. An unknown character is a hollow box. In `font5`, `Ё` is drawn as `Е`
  (no room for the dots).
- **Digits alone** (a number, a timer's `MM:SS`, `H:MM` from an hour) use the clock's 4×9
  digits when they fit.
- **Layouts** (`text_lines` in `yastationd.conf`): `auto` (default) — one line of `font7` if it
  fits, else two lines of `font5` if they fit, else a scrolling line of `font7`; `1` — always one
  line, scrolling when it does not fit; `2` — two lines, pages of two lines every 2.5 s when there
  are more, and the scrolling line when a word is too long for a line.
- **Wrapping** breaks only at spaces, never inside a word; punctuation standing alone (`—`, `»`,
  `!`) stays with the word before it, an opening quote or bracket with the word after.
- **The scrolling line** enters at the middle (not the right edge: its start was lost behind the
  animation before it; seg7 likewise starts two cells in) and leaves at the left, a pixel at a time, 1.5× the
  seg7 marquee's character rate (`marqueeStep`/9 per pixel; tuned on glass 2026-10-26).
  `marquee_speed` (config, 0.25..4, default 1) scales every running line, seg7 included; Station
  3 reads well at 1.5.
- On glass (2026-10-26) both layouts read well; `auto`'s choice was kept as the default.

## Screen patterns (pixel, orion)

The 3.21 firmware ships its screen animations in `/system/vendor/quasar/ledpatterns/screen/`
(26 top-level files and subdirectories, 90 patterns), the same text format as its ring patterns:
one frame per line, `RRGGBB` per pixel (252 = 21×12, row-major) and the frame's duration in ms
(20 ms almost everywhere, i.e. 50 fps). Directive lines can stand between frames:

- `loop` marks where the **repeating part starts**. On the first line the whole file loops; further
  down the frames above it are an intro played once: `call_incoming` (line 51), `configure`
  (line 368), `update_downloading` (60), `call_outgoing` (2).
- `smooth N` (interpolation) appears only in the factory `qc` pattern; we ignore it.
  `no_size_optimization` (in `volume`) means nothing for playback. `gammacorrection` ("apply the
  gamma", seen in bergamot's ring patterns and the Station Lite's) does not appear in orion's screen
  patterns: there the gamma always comes from quasar.cfg.

The files hold uncorrected levels: the firmware applies the screen's gamma (2.2, quasar.cfg
`leds.screen.colorCorrection`) when it plays them. We do the same (board key `matrix.gamma`). All
patterns are grey (R = G = B). Names are paths relative to the directory without `.led`; `a+b`
chains patterns (the frames of all but the last are the intro). `maind` names only the
subdirectories (`oknix`), not the files, so the stage order comes from the numbered file names.

| Expression / name | Pattern |
|---|---|
| listening | `oknix/01-activation` + `02-activation-to-listening` + `03-listening-loop` (a pulsing disc) |
| thinking | `oknix/04-listening-to-answer` + `05-thinking-loop` (a running dot) |
| speaking | `oknix/06-answer-loop` (a wave) |
| waiting | `oknix/05-thinking-loop` |
| error | `error` (two crosses, loops) |
| mute | `mute` (a crossed-out microphone) |
| boot / booting | `boot` / `boot/FirstBoot_LoadLoop01` (the boot-phase layer) |
| ringing (alarm, timer) | `alarm/alarm_loop` |
| call_incoming / call_outgoing | `call_incoming` / `call_outgoing` (a handset, intro + loop) |
| setup (Wi-Fi setup mode) | `configure` |
| bluetooth_connected / bluetooth_disconnected | `bluetooth_connected` / `bluetooth_disconnected` (the firmware's Bluetooth screens) |
| pause / next / previous | `media/Pause` / `media/Next` / `media/Previous` |
| eyes, blink / wink / happy | `scenario_emotion/Smile_Neutral_Output` / `Smile_Wink_Output` / `emotion/joy` |
| busy, sad, sleep | none |

Unused so far, for later scenes: `media/Like`, `Dislike`, `Resume`; `rcu_volume/` (per-level volume
arcs: `volume_edge`, `volume_pulse/{up,down}/<0..10>`, `volume_rotation/…`), `volume`, `timer` and
`timer/timer_bell`, `calls/call_hold`, `call_connected`/`call_ended`, `bluetooth_*`, `block`,
`unmute`/`sound_mute`, `scenario_emotion/` (activation, listening, confirmation variants),
`emotion/surprise`. HA can play any of them by name (`display/cmd` `clip`, e.g. `media/Like`).

Not yet checked on glass: whether gamma 2.2 is right for our fb writes (the driver might correct
too), how the 50 fps patterns look on our 15 Hz render loop (frames are picked by time, so the
timing is right but in-between frames are skipped), and how they sit with auto-brightness.
`TestPixelAnimsOnFirmware` (`YASTATIOND_SCREEN_PATTERNS=<…>/ledpatterns/screen go test
./internal/display`) checks every mapped pattern against a firmware tree.

## Moments

Why a fourth layer: the platforms differ by orders of magnitude in what they can show. A Mini 3
has a handful of seg7 clips (eyes, wink, happy, the voice stages); orion's firmware ships about a
hundred screen patterns — calls, media, Bluetooth, timers, volume, several activation and
confirmation variants. An expression is a *picture* (`wink`), and the per-display maps already say
how each display draws it; but *which* picture fits a situation is a per-platform choice too:
the end of a dialog is a `wink` on a Mini 3 and a `blink` on orion, a Bluetooth connection is
nothing on a Mini 3 and the stock `bluetooth_connected` pattern on orion. Hard-coding
`express("wink")` at the call site makes every platform play the poorest common denominator.

**The rule:** code that reacts to an event fires a moment (`a.moment(slot, name, ttl)` for the voice stages, which share the voice slot,
`a.hook(name)` for the rest, `a.endHook(name)` to end a held one), never `express(…)`, a ring
effect or a sound of its own: the status indication (booting, HA lost, mute, calls, the timer's
alarm, Wi-Fi setup) and every sound are moments too, so a theme can change any of them
([asset-packs.md](asset-packs.md)). What code still draws is a reading, not a reaction: the volume
level, a timer's countdown, a call's duration, the setup gesture's progress, a track title, a
video, HA's commands. A moment resolves through, first match wins:

0. the packs the speaker wears, top first: installed themes and the owner's own editable packs,
   set from the web app's Moments tab (below; [asset-packs.md](asset-packs.md));

and then level 0, the built-in behaviour:

1. `<cfw>/board.conf` and the board profile: `moment.<name> = <candidate>, <candidate>, …` (the
   board.conf override already covers every profile key, so a user re-maps a moment there);
2. the defaults of the front display's kind in code (`seg7`, `pixels`), next to the per-display
   animation maps, then the default theme (`internal/app/defaulttheme.go`: every moment of the
   catalogue, with its slot, priorities and TTL);
3. an expression of the same name, if there is one (so the voice stages need no entries);
4. nothing — the moment has no picture on this platform (not an error).

A candidate is an expression (`blink`), a scenario (`scenario:startup`), a native animation of
the front display by its name or path (`anim:media/Like`), a sound (`sound:volume_sound`), a sound
said as speech (`phrase:no_power`: it stops other playback), words Home Assistant says
(`say:Спокойной ночи.`), or a ring effect (`ring:degraded`);
it counts only if it exists on this speaker (the expression has a part on one of its surfaces, the
pattern is in the firmware, the sound is decoded), so a list is a fallback chain from the richest
to the plainest. Later: `random(a, b, c)` picks one of the
available ones for variety (never the same twice in a row), and parameters for moments that carry
a value (`volume` → the level, `timer` → the time left) are passed through to scenes that take them.

### The owner's moments

The web app's Moments tab edits them in one of the owner's packs ("Edit in"; since v0.22 they
live in the pack's pack.json under the speaker's display kind, no longer in `<cfw>/moments.json`,
which is folded into the pack `custom` at start) and they apply at once, no restart. A pack maps a
moment to its candidates; a moment the pack lacks comes from the layers below, an empty list shows
nothing. A candidate is a reference (a string, as above: `"blink"`, `"anim:media/Like"`,
`"scenario:startup"`) or a sequence of its own:

```json
{
  "dialog_end": ["happy", "wink"],
  "listening": [{"steps": [
    {"anim": "oknix/01-activation"},
    {"anim": "oknix/03-listening-loop", "hold": true}
  ]}]
}
```

A step is the scenario step, everything in it at once: `express` (an expression, ring and front),
`anim` (an animation of the front display; `else`: `blank`, `setup` or `alarm` when this display
does not have it), `ring` (a ring effect; the shapes `pulse`, `comet`, `blink`, `flash`, `beacon`, `solid`
take `color` [r,g,b] and `period` ms; `strip`: `follow` makes Station 3's rear strip follow this
ring at the back, [asset-packs.md](asset-packs.md#what-a-default-can-use)), `text`, `sound` (a sound name, mixed beside everything
else; `a|b` = a, else b) or `phrase` (said as speech), `volume` (that sound's volume, percent of the speaker's), `say` (words Home Assistant says in the
assistant's voice, [asset-packs.md](asset-packs.md)), and `ms`. `ms` left out takes the
animation's own length, else the sound's (2 s without either); a step with nothing but `ms` is a
pause. The last step may `hold`: it stays, looping (its sound too, 1.5 s apart), until the moment
ends (the slot moves on, the caller's TTL, or the code ends it). Without hold a sequence ends
with its last step.

Sequences, scenarios and `anim:` references play in the moment's own slot (`internal/app/
sequence.go`): anything else shown in the slot (the next voice stage, an error, a clear) stops
them, so a chain never outlives its moment. A moment named after an expression with a ring part
(the voice stages) keeps that ring under the owner's show when the show has no ring of its own:
re-drawing `listening` on the front does not lose the listening ring.

The voice stages (`listening`, `thinking`, `speaking`, `waiting`) are moments since v0.17: their
defaults are the expressions of their names, so nothing changes until the owner sets them. A
stage lasts until the next one, so its sequence should hold its last step (the editor says so).

API (behind the login): `GET /api/moments[?pack=<id>]` → `{moments: [{name, when, default,
custom, from, current, shows}], target, editable, catalog: {display, expressions, scenarios,
anims: [{name, ms, loop}], ring_effects, colour_effects, sounds}}` (`custom`: the edited pack's
own entry, null = none; `from`: the pack in force, "" = built-in; `shows` the index of the
candidate shown here, −1 none; the catalogue holds what this speaker has); `PUT
/api/moments/<name>[?pack=<id>]` with a list of candidates (one of the owner's packs); `DELETE`
the same removes the pack's entry; `POST /api/moment/<name>` plays it, with a body of
candidates plays that draft unsaved (6 s at most).

Moments stay above the layers they use: priorities, slots and TTLs are those of the expression
or scenario a moment resolves to, and the ring and the ambilight follow the same rules as before.
HA keeps its direct access to expressions, scenarios and patterns.

### Moments from HA

`yastation/<id>/moment/set` fires a moment, so an HA routine says what happened and the theme
decides what is seen and heard (`internal/app/moment_cmd.go`):

- a bare name, or `{"name": "goodnight"}`: a moment of the catalogue as the worn packs and the
  built-in theme have it, where the catalogue puts it (its slot, priorities and TTL), exactly as
  the code fires it; a name outside the catalogue is refused (packs only define catalogue names);
- `{"shows": [...]}`: a moment sent as data, candidates written as in a pack (references such as
  `"wink"`, `"say:Привет."`, `"sound:ding|anim:x"`, and `{"steps": [...]}`); the first one this
  speaker can show plays, as it is, in the slot `moment:ha`. With a `name` beside it, the data
  lies on top of that moment's layers like a pack above all others: a picture-only show keeps the
  words or sound of the layers below, and it plays where that moment plays;
- `"silent": true` beside either: the picture and the ring only (no sound, no words);
  `"ttl_ms"`: how long a bare expression or a ring stays (default: the catalogue's, and for data
  without a name `animation_duration`);
- `{"name": …, "stop": true}` ends a held moment; `{"stop": true}` the one sent as data.

`scenario/set goodnight` and `goodmorning` stay as they were (the same moments).

### The moment catalogue

The full list, with when each fires and what the default theme does, is `momentCatalog` and
`defaultTheme` in `internal/app/defaulttheme.go` (the web app's Moments tab shows both), summed
up in [asset-packs.md](asset-packs.md). Per display kind, `kindTheme` (`defaulttheme.go`) picks
the pictures:

| Moment | seg7 (Mini 3, Mini 3 Pro) | pixels (orion) |
|---|---|---|
| `listening`, `thinking`, `speaking`, `waiting` | the expressions | the expressions (`oknix/`) |
| `startup` | `scenario:startup` (eyes, wink) | `scenario:startup-pixel` (eyes, blink) |
| `dialog_end` | `wink` | `blink` |
| `arbitration_lost` | `glance` (` > >` quick, then `< < `; ours) | `scenario_emotion/Deactivation_Output` |
| `media_pause`, `media_resume` | `pause` (no resume clip) | `media/Pause`, `media/Resume` |
| `call_outgoing`, `call_incoming`, `timer_finished`, `wifi_setup`, `booting` | the semantic animations `call_*`, `ringing`, `setup`, `booting` | the same, through the pattern map |

Not moments: the volume level (the front's `Volume` scene carries the level and keeps state), a
timer's countdown, a call's duration. Still to come: `media_next`, `media_previous`, `like`,
`dislike` ([music-sendspin.md](music-sendspin.md#deferred)), `bluetooth_connected` /
`_disconnected`.

## Priorities (high → low), per surface

error → timer ring → volume bubble → voice expressions → HA overlay / scenario → music → base
(clock, message, idle, off). The mechanism is the existing `display.Stack` (priority + TTL).

### Base modes

The base under the front stack is the `display_mode` select: `clock` (the default), `message`
(HA's text, scrolling), `off`, on pixel screens the clock faces `clock_date`, `clock_analog` and
`clock_weather` (above), and `video`. All but `video` are persisted.
`video` ([video-mode.md](video-mode.md)) is a one-off playback over the persisted mode: a frames
file (the `.led` format, gamma-corrected on load like a stock pattern) drawn by elapsed time since
its audio track started in aplay, so picture and sound stay in sync; it ends with its picture, or
when anything takes the speaker (voice, «стоп», a reply or announcement, a timer, a call, music,
another mode), and the select returns to the persisted mode. It is a base, not an overlay, so
expressions and HA overlays still draw over it.

## Stock clock clips (seg7)

Every model with a 7-segment clock ships its animations as data in
`/system/vendor/quasar/ledpatterns/clock/`:

| Firmware | Files | Format |
|---|---|---|
| bergamot 0.369 | `*.binscled.zst` | binary, zstd-compressed |
| bergamot 0.6.x | `*.scled` (+ `eyes`) | text |
| pickle | `*.scled` (+ `battery_*`, `low_battery`; `next_track`/`pause`/`previous_track` without the `player_` prefix) | text |

**Text `.scled`:** an optional first line `loop`, then one frame per line:
`A B C D E F G | A..G | A..G | A..G | x0 x1 x2 x3 | ms` — brightness 0..255 per segment of digits
0..3 (0 = leftmost), four extra LEDs, the frame duration in ms.

**Binary `.binscled`** (after zstd): 35-byte frames: `[flag][32 brightness bytes][duration u16 BE ms]`,
the 32 bytes in the same order as the text form (digit-major, A..G, then the four extras). The flag
is 1 on the first frame of a looping clip — the text form's `loop` line.

The order was found by rendering the clips under each candidate order: with digit-major A..G the
pictures are clearly the stock ones (two eyes on the outer digits in `boot`/`blink`, middle bars
pulsing in `listening`/`speaking`/`thinking`, `||` for pause, `|||` sliding for next/previous,
running verticals in `ringing`). The device-tree channel order of the LED driver (36 channels,
including four unused `H` segments) is a different one; the clip format does not follow it. The
four extras are taken as DH, DL, DM, DEGREE (the frame builder's `middleSymbols` order H, L, M, then
the degree); the stock clips barely use them.

The daemon reads only the text form, from `<cfw>/clips/` first, then the firmware directory.
`make clips` converts 0.369's binary files on the host (the device has no zstd), like
`make sounds` does for audio. Vendor clips are never committed.

## Our own clips

Same text format, committed under `yastationd/internal/display/clips/` (our drawings), embedded:
`eyes`, `happy`, `sad`, `wink`, `sleep`, `angry` (eyes in the outer digits, brows bent down
to the middle: `o┐┌o`), `glance` (` > >` then `< < `, the `arbitration_lost` moment), and
`listening` / `thinking` / `speaking` for boards whose stock voice clips are blank (pickle).
(Drawn on glass 2026-10-26; Station 3 has no stock angry face, so `angry` is seg7-only so far.) A clip in the CFW or firmware directory with the same name
wins over ours.

## How the expressions are used

- Voice: `listening` → `thinking` → `speaking` on the ring and the front display; when a reply has
  played and no follow-up listening comes, the `dialog_end` moment for 1.5 s (`wink` on seg7,
  `blink` on orion), then the clock (not after an announcement). Pickle's stock voice clips are a single dark frame (its firmware blanks the clock
  while it talks), so a blank clip is skipped and our own bars play instead. Our `speaking` looks
  much like `thinking`; worth redrawing.
- Startup: the `startup` moment once per device boot (the `startup` scenario: eyes, then wink;
  `startup-pixel` on orion: eyes, then blink). The stock `boot` clip is
  not used: it is timed to a boot jingle and runs ~10 s with a 3 s dark start.
- Timer and alarm ring: the stock `ringing` clip on the front display (the blinking "00:00" where a
  board has no clips).
- One-shot clips shown for a TTL hold their last frame until it ends.
- Clips are normalised so their brightest element is 255: the stock voice clips peak at about a
  third, which vanished under the display's own (auto) brightness.
- A one-shot expression's ring part ends with its clip (ring effects never end on their own).

## Transitions (seg7)

The front display goes through a per-element smoother: every segment moves towards its new level
at a rate chosen per frame. A layer coming on top takes 80 ms (the volume number must be readable
at once), a lower one coming back 400 ms (the clock after a face), a plain picture changing within
a layer 120 ms (digits morphing, scrolling text); frames inside one clip are passed through, they
carry their own timing. Elements two pictures share stay lit, so back-to-back animations join
without a blank. Layers are replaced in place (a push over the same slot, never remove-then-push),
and scenario steps replace the previous step's layers. Pixel screens keep a plain fade-in on a
change of the top layer (80 ms up, 400 ms back down); their patterns carry their own transitions
(the `oknix/` intros, the `loop` intros).

## HA exposure

- `display_mode` select keeps clock / message / off, plus `video` on pixel screens (see "Base
  modes"; later: idle, music on pixel screens).
- `display/cmd` gains `{"surface":"matrix","op":"clip","args":{"name":…,"loop":…}}` and
  `"op":"frames"` with raw seg7 frames, next to the existing text / number / countdown. `clip`
  takes a semantic name too (`listening`) and, on a pixel screen, a pattern path (`media/Like`);
  `frames` on a pixel screen go through the seg7 fallback.
- `express/set` `{"name":…, "ttl_ms":…}` and `scenario/set` `{"name":…}` or an inline scenario.
- A select of the clips available on this speaker, a switch for the voice expressions on the front
  display, and the surfaces' capabilities as attributes, so HA scripts and an LLM agent know what a
  given speaker can show.

## Phases

1. Recon — done (clip formats and order above).
2. Core — done: per-segment levels in the seg7 frame, the clip loader and player, the expression
   layer; the ring's voice stages run on it.
3. Clips + voice on the front — done (see "How the expressions are used"); `make clips`.
4. HA — done: the topics and entities above, scenarios.
5. Music: pause / resume, a new track's title and the spectrum under the clock — done
   ([music-sendspin.md](music-sendspin.md#on-the-display)); next / previous and like / dislike
   deferred.
6. Pixel screens (orion first): the `Front` catalogue and the firmware's screen patterns for every
   expression and the call / alarm / boot / setup states — done blind (host-tested on the 3.21
   dump). Left: check on glass (gamma, frame rate), then proper pixel scenes in place of the seg7
   fallback (clock, text, volume from `rcu_volume/`).
