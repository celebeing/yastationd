# Code structure (agent guide)

How the daemon's code is kept in shape, and where a new piece goes. Read it before adding a type,
a file or a package to `yastationd/`; [adding-a-feature.md](adding-a-feature.md) says which house pattern a
feature follows, this says how the code of it is laid out. The rules are short because each one
was paid for.

## Why this exists

By v0.35 `internal/app` was one type: `App` had 118 fields and 469 methods in a package of 15 000
lines. Every feature had added "a few fields and a few methods" to it, each reasonable alone. The
result: a ring effect was named in eight lists kept in step by hand, a file was replaced atomically
in ten different ways, the layers of the display were pushed from a dozen files with three
different ideas of the brightness cap, and no subsystem could be read, tested or changed without
the rest. The clean-up that followed (v0.36) undid part of it. These rules are there so it does not
grow back; a test holds the line (below).

## Where a new piece goes

Ask in this order; take the first that fits.

1. **Does it need the speaker at all?** Logic that takes values and returns values (a parser, a
   format, a layout, a protocol, an effect, arithmetic on audio) is a package under
   `yastationd/internal/`, with its own tests, that does not know `App` exists. That is where
   most new code should land: `display` (what is drawn), `ambifx`, `wyoming`, `intercom`,
   `voiceid`, `config`, `board`, `pcm`, `fsutil`, `child`. A package never imports
   `internal/app`.
2. **Is it a subsystem with state?** Something that remembers (a queue, a session, a cache, a
   connection, a set of timers) is **a type of its own**, in its own file, with its own lock,
   its constructor and its methods. `App` gets **one field** for it. What it needs from the rest
   it is given: a function or a small interface (`stage.level` is `App.ledLevel`, handed in at
   start), not a pointer to `App`. Examples to copy: `stage` (`stage.go`), `sequences`
   (`sequence.go`), `timedSelect` (`commands.go`), `stateStore` (`state.go`), `roomSound`,
   `dimmer` and `lightSensor` (`brightness.go`), `packStore` (`packs.go`), `libCache` in `display`.
3. **Is it glue?** What is left for a method on `App` is wiring: an event arrives, two
   subsystems are told. An `App` method that reads and writes one subsystem's fields only is that
   subsystem's method, misplaced.

A type that takes `a *App` as a parameter "only for the log" or "only for the config" wants a
`log *slog.Logger` field or a `func() *config.Config`.

**How a subsystem reaches the rest of the speaker.** Three forms, the smallest that does:

- a value or a function in a field, for one or two needs (`dimmer.want`, `packStore.root`,
  `lightSensor.onLux`);
- a **host interface** declared next to the type, when it reacts through several of the speaker's
  services: `alertHost` (`alerts.go`; `syncHost` in `sync.go` is another) lists the seven methods the alerts and notifications call
  (fire a moment, end one, publish a state, show a text). `App` satisfies it; the type holds
  `host alertHost`. The interface is the subsystem's whole view of the speaker: reading it tells
  what the subsystem can do, and a test can pass a fake;
- never a field of type `*App`, and never an interface that only renames `App` (dozens of
  methods): that is `App` by another name, and it buys nothing.

All of it is handed over in **`App.wire()`** (`startup.go`), the one place, which a real start and
the tests' `newTestApp` both call. A field that can be replaced after the start (tests swap
`a.store`) is handed over as a function, not as its value at that moment.

## The rules

**One definition, many readers.** When a name (an effect, a face, a mode, a key, a moment, a
slot) has to be added in two places for a feature to work, there is a table missing. Make the
table and derive the lists from it: `ringEffectList` (`effects.go`), `pixelFaces`
(`display/faces.go`), `controls` (`controls.go`), `boardKeys` (`board.go`), `onKeyChange` (`settings.go`), `momentCatalog`,
the config registry. A row that the consumer then special-cases by name (`if name == "rainbow"`)
belongs in the row as a field.

**One way to do a thing.** Before writing a helper, look for the one that exists; when the
existing one does not fit, change it rather than write a second beside it. The ways there are:

| To | Use | Not |
|---|---|---|
| put a layer on the ring / take a slot's layers off | `stage.pushRing` (a show: `App.putRing`), `stage.clear`, `stage.clearRing` | `stage.ring.Push` / `Remove` outside `stage.go` |
| put a layer on the front | `stage.front.Push` (the front has no cap and does not yield) | a wrapper that renames it |
| name a slot | a `slotXxx` constant in `slots.go` | a string literal |
| say where and how long a show goes | a `placement` (`sequence.go`) | slot, priorities and TTL as separate arguments |
| publish an entity's state | `a.publishState(obj, v)` | `a.mqtt.Publish`, or `a.publish(a.topics.State(…))` |
| parse and store an HA switch or number | `parseOnOff`, `parseNumber`, `setSwitch`, `setNumber` (`options.go`) | `EqualFold(…, "ON")`, `ParseFloat` at the handler |
| replace a file that is read back | `fsutil.WriteAtomic` / `WriteJSONAtomic` | `os.WriteFile` on the file itself, a hand-made `.tmp` + rename |
| keep a child process running | `child.Supervisor`, its stderr in a `child.Tail` | a restart loop of one's own |
| write or read a WAV header | `internal/pcm` | byte offsets at the call site |
| draw on a pixel screen | `canvas` and `font` (`display/canvas.go`) | a loop over a bitmap's rows |
| pick the frame of an animation at a time | `timeline` (`display/timeline.go`) | summing durations again |
| build a Wyoming event | the builders in `wyoming/build.go` | a `map[string]any` at the call site |
| make an `App` in a test | `newTestApp(t, options…)` | an `&App{…}` literal |
| wait in a test, log nothing, stand in for a program | `internal/testutil` | a poll loop, a discard logger, a script written again |
| turn an error into a line (web app) | `errText` (`web/src/util.ts`) | `e.message \|\| String(e)` |

**A struct instead of a train of arguments.** More than four parameters, or two of the same type
next to each other that a caller can swap (`prio, ringPrio int`), is a struct with named fields
(`placement`, `ringLayer`, `wyoming.AudioFormat`).

**A file is a subject.** One subject per file, named after it; a subject's HTTP handlers in
`<subject>_api.go`. A file that passes about 500 lines has two subjects in it: split it by what
the halves are about, not by size (`packs.go` became the store, the install, the theme stack, the
API). A function that passes about 80 lines does several things: name them.

**State has one owner and one lock.** A lock guards the fields of the type it is in; nobody
outside takes it. Reaching into another subsystem (`a.sat.mu.Lock()` from `wakeword.go`) is a
method that subsystem lacks. Document what a lock guards next to it, and the order when two are
ever held together.

**Names are for the reader a year on.** A name says what the thing is in the speaker's terms
(`stage.front`, not a leftover of an earlier implementation); two names for one thing are a bug
in waiting. When a thing is renamed, its comments and the docs are renamed in the same change:
`grep` the old name before the commit.

**Nothing visible changes by accident.** A refactor leaves the golden files alone
([adding-a-feature.md](adding-a-feature.md), "Golden files"); a behaviour change is its own commit with its
own test and a line in the changelog.

## The line a test holds

`TestStructureBudgets` (`internal/app/structure_test.go`) counts the fields of `App`, the methods
on it, the longest file and the longest function of the package, and fails when one passes its
budget. The budgets are what the code is now, with a little room.

- **When it fails, the change is in the wrong place.** Put the state in a type of its own and the
  logic on it, or in a package (the list above), and the count stays where it was.
- **The budgets only go down.** A clean-up that removes fields or methods lowers the budget to the
  new count in the same commit. Raising one needs the owner's say-so, named in the commit message
  with the reason; "the feature needed a field" is not one.
- It measures the package's worst, not its average: the point is that the worst gets better.

## What is not yet in this shape

Do not copy these; they are next ([backlog.md](backlog.md)):

- `App` is still 63 fields and about 315 methods. Whole (state, methods, and what they need of
  the speaker handed in by `wire()`): `showEngine` (`App.shows`: the `library` of what there is to
  show and play, the `theme` that says what a moment shows, and the running of shows, behind
  `showHost`), `lightSensor` and `dimmer`, `packStore`, `alertState`, `shared` (the sync),
  `settingsFile`, `stripLight`, `musicState`'s events, `acousticCal`; built on demand: `videoLib`,
  `volumeScale`. `btState`, `baseLayers` and `volumeView` hold only state so far. Still `App`
  methods, each a subsystem waiting for its turn: the overlays HA sends (`cmdDisplay`,
  `matrixOverlay`, `ringOverlay`), the intercom's `ic*`, the timers and the shared timers, voice
  ID's glue, input, and most HTTP handlers. What stays on `App` by design: `hook`, `fire`,
  `fireAs`, `moment`, `endHook` (the catalogue's entry points) and `playSound`.
- An HA option is still described in three places and a fourth in the web app: its field in
  `persistState`, its entity in `mqtt/discovery.go`, its row in `controls` (`controls.go`: the
  command, the first state, the sharing), and `OPTIONS` in `web/src/settings.tsx`. One definition
  for the entity and the row is the step left.
- `satellite` (voice sessions, the reply player, the awaited reply under one lock), the intercom's
  audio (`icStartAudio`), and `hw.Player`'s two start paths are as they grew: they are
  timing-sensitive and change only with a unit to listen to.
- The moments fired with `a.moment(slot, name, ttl)` show where their caller says, not where the
  catalogue's row says.
- The web app has no shared hooks for loading, busy state and polling; each page has its own.

## Before a commit

- `gofmt`, `go vet ./...`, `go test ./...`, and `go test -race` in a package with goroutines,
  with their exit status looked at (a pipe into `tail` hides a failure).
- Did the change add a second way to do something in the table above? A second list of names
  that already has a table? A field or a method to `App` that belongs to a subsystem?
- Are the names in the comments and the docs the ones in the code?
