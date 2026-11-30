# CLAUDE.md — yastationd (the CFW)

Custom firmware layer (CFW) that turns owned smart speakers (`bergamot` = Station Mini 3,
`pickle` = Station Mini 3 Pro, `orion` = Station 3) into offline Home Assistant speakers: the on-device agent
`yastationd` + the voice front-end host `spotter-host`. What it does: [README.md](README.md). Where to start, by task:

- a feature: [docs/adding-a-feature.md](docs/adding-a-feature.md), and where its code goes: [docs/code-structure.md](docs/code-structure.md); a bug: [docs/fixing-a-bug.md](docs/fixing-a-bug.md);
  a new model: [docs/porting-a-speaker.md](docs/porting-a-speaker.md);
- an owner's how-to (connect HA, music, calls, send diagnostics): [docs/guides/README.md](docs/guides/README.md);
- something wrong on a unit: [docs/guides/troubleshooting.md](docs/guides/troubleshooting.md); installing/updating:
  [docs/guides/deploying.md](docs/guides/deploying.md);
- the computer-side app (`companion/`, its own Go module and docs): [companion/docs/index.md](companion/docs/index.md);
- a change to the docs only: [docs/README.md](docs/README.md) (what goes where, links, the check) and the
  public-repo rules at the end of this file; the rest of it is about code and devices.

**Connection details: `ACCESS.local.md` (gitignored).**

**Scope.** The CFW's functionality, researching new speakers and adapting the CFW to them, and
keeping the vendor's code from running or talking to the internet. **Out of scope:** how shell access
to a speaker is obtained — we assume the user already has legitimate SSH access to their own unit.
Don't add material on that here.

> **Visibility:** **Public** (GitHub `celebeing/yastationd`, MIT). Everything committed is world-readable.

## ⚠️ Working with the speaker — safety doctrine (READ BEFORE ANY DEVICE CHANGE)

Our only way into a speaker is the access the user set up (network SSH; on some units also a
physical USB fallback — see `ACCESS.local.md`). Losing it, or a speaker that no longer boots, may
not be recoverable by us. Hence the hard rules:

- **Never sever your own access.** Any change to Wi-Fi (`wpa_supplicant.conf`), the egress firewall
  (`<cfw>/egress.sh`), dropbear, routing, or the LAN path can lock you out. Before such a change make
  sure a physical fallback exists and the user is ready to use it. Prefer reversible flags over
  destructive edits. When in doubt, don't — ask the user.
- **Never risk the boot.** rootfs is UBIFS mounted `ro`; edit only via `mount -o remount,rw /` …
  `sync; mount -o remount,ro /`, keep `.orig` backups, keep init.d hooks reversible, and take a
  backup before any risky rootfs write. Do not touch the bootloader, the kernel, or anything that
  could change the boot chain.
- **We don't trust the vendor: its code must not run, and the speaker must not reach the internet.**
  The vendor assistant stack (`maind` / `quasar_launcher2`) is kept from starting by a reversible gate
  (`<cfw>/maind_off`, checked in `/system/vendor/quasar/run.sh`; original kept as `run.sh.orig`). Do
  not remove the flag and do not run the vendor binaries or `onboot.sh` in ways that start the
  stack. Reusing the vendor voice front-end through our own host that `dlopen`s
  `libyandex_evil.so` is fine (it does not start the stack). You may add a second guard
  (`chmod -x maind`), but **never delete** the vendor blobs (the one exception: `tools/devendor.sh`, on a unit with a golden image, [docs/guides/devendor.md](docs/guides/devendor.md)): the front-end library is needed, deletion
  loses reversibility, and a bad delete can break boot. Internet egress stays blocked at two
  independent layers (on-device `egress.sh lock` + the router), and the CFW talks only to the LAN.
- **Never allow a firmware update.** An update replaces the rootfs, removes the CFW and brings the
  vendor stack back. The update blocks (`device_ota_update.sh` = `exit 0`, the vendor updater never
  starting with the stack gated, no internet) must stay.
- **Confirm before destructive or outward-facing actions.** Approval for one action does not carry to
  the next. Making a speaker emit sound / flash / demand attention: only when the user expects it,
  and only on the unit they name.

## Hardware / environment facts
- Per-model facts live in `docs/boards/<codename>.md`. bergamot: armhf userland (glibc 2.30) on an
  arm64 kernel, CFW root `/bkupgrade/cfw`. pickle: aarch64 userland (glibc 2.36), CFW root
  `/data/cfw` (no `/bkupgrade` — never create one). orion: aarch64 userland, CFW root `/bkupgrade/cfw`
  (the firmware's own `/bkupgrade` is a symlink to the writable ext4 `/ota`). `yastationd` is static armv7 and runs on all three; anything
  linking vendor libs (`spotter-host`) must match the userland.
- No python / compiler / MQTT client on the devices; `aplay/arecord/amixer`, busybox tools are
  there. **Missing:** `scp`/SFTP until OpenSSH is on the unit (`tools/deploy.sh` puts it there first;
  the first-install steps stream files via `ssh … 'cat > f' < f`, which works everywhere), `timeout`, `pkill`/`pgrep`
  (find pids via `ps w`; don't match by substring of a command line — it hits your own ssh session).
- Interfaces driven from the shell: LEDs/display (`/sys/class/leds/*`), ALSA, evdev input, IIO
  light sensor, USB-C PD (`/sys/class/power_supply/ya_pd`). Details in the board docs,
  [docs/research/device-teardown.md](docs/research/device-teardown.md), [docs/research/wakeword-mic-array.md](docs/research/wakeword-mic-array.md), [docs/architecture.md](docs/architecture.md).

## Repo hygiene
- `dumps/` and `ACCESS.local.md` are **sensitive and gitignored** — never commit or share them.
- Remotes: `origin` = GitHub `celebeing/yastationd` (public; every push needs the user's key tap —
  push only while the user is around, never as the last step of a long run), `gitea` = the private
  Gitea mirror (touchless; its pre-publication history lives on branch `history`). Push to both.
- Deployment-specific values (LAN addresses, hostnames, SSID, key paths, private repo names, people's
  names) are **placeholders** in committed files; the real values live in gitignored
  `PRIVATE.local.md` (placeholder → value map) and `yastationd/local.mk` (build target). Keep it so.

## Directives

- All configuration (URLs, API keys, DB credentials, hostnames) **must** come from configuration files, never hardcoded. Prefer stable file-based formats (yaml, toml) for config; use environment variables **only** when there is genuinely no other way (e.g. a secret that must not touch disk, or a platform that injects config solely via env). Use generic placeholders in examples.
- **Read `docs/` before planning** — always consult existing research, findings, and design docs before proposing changes or starting new work. Start from the docs index ([docs/index.md](docs/index.md), the specs) to find the relevant document; user guides and research have their own indexes ([docs/guides/README.md](docs/guides/README.md), [docs/research/README.md](docs/research/README.md)), read when the task touches them. The docs contain hard-won knowledge about API quirks, country-specific parsing rules, and known limitations.
- **Specs, guides and research are apart** ([docs/README.md](docs/README.md)): a doc in `docs/` describes what is
  built (update it with the code); user guides (install, HA setup, diagnostics) go to
  `docs/guides/`; findings, decompiles and designs we chose against go to `docs/research/`;
  a measurement goes where its subject is (one model's hardware → its board doc, a feature's →
  its spec; `docs/README.md`). Each folder has its own index; [docs/index.md](docs/index.md) lists only the specs. A spec
  cites research instead of repeating it; splitting a doc in two, link the halves both ways. The
  map of the whole: [docs/architecture.md](docs/architecture.md).
- **Update `docs/` before committing** — when implementation reveals new findings, edge cases, or changes to architecture/decisions, update the relevant docs first, and keep the docs index ([docs/index.md](docs/index.md)) in sync. Docs must stay in sync with the code. If a doc doesn't exist for a new area, create one and add it to the index.
- **Language** — all committed artifacts (code, comments, identifiers, commit messages, docs, `CLAUDE.md`) are written in **English**. The agent's conversation with the user may be in **any language** — match the user; only the artifacts are English-only. **One exception:** the main [README.md](README.md) is Russian; [README.en.md](README.en.md) is its English twin. Change both together, so they say the same thing.

## Adding a feature: follow the house patterns

Read [docs/adding-a-feature.md](docs/adding-a-feature.md) before building one, and [docs/code-structure.md](docs/code-structure.md) before adding a
type, a file or a package. In short:

- **`App` does not grow.** A subsystem with state is a type of its own, with its own lock, in its
  own file, and `App` holds one field for it; logic that does not need the speaker is a package
  under `internal/` that never imports `internal/app`; a method on `App` is glue between two
  subsystems. A name that must be added to two lists wants a table. There is one way to do each
  common thing (the table in [docs/code-structure.md](docs/code-structure.md)): look for it before writing a helper.
  `TestStructureBudgets` fails when `App`, a file or a function passes its budget; the budgets
  only go down, and raising one needs the owner's say-so.

- **A setting is a key in the registry** (below); an option HA and the web app both change is
  persisted state with an HA entity and a row in the `controls` table (its command, its first
  state, whether it is shareable).
- **Everything the speaker shows or plays in reaction to something goes through "moments".** A
  moment is our own abstraction: a named event of the speaker's life (the wake word heard, an
  error, a call ringing, a guest's voice ignored) that the owner's packs and installed themes map
  to sounds, animations, ring effects and phrases. Code only fires the moment by name (`a.hook` /
  `a.moment`; the catalogue and defaults in `internal/app/defaulttheme.go`) and never draws a
  picture, plays a sound or runs a ring effect itself.
- **One definition per entity:** HA discovery and the web app's controls are the same entity;
  publish through `a.publish`.
- **The web app reuses its widgets:** `SettingRows` / `Control` for settings and options anywhere,
  `paintFront` (`web/src/ledframe.ts`) for the front display.
- **Vendor libraries run in a child process** (`spotter-host` modes), supervised by the daemon.

## Changes that ripple: deploy, build, vendor repo

A feature is not done when the code works. In the **same change**, whenever it:

- **puts something new on the speaker** (a file, a binary, a port, a default that changes behaviour)
  → [docs/guides/deploying.md](docs/guides/deploying.md) ("What ends up on the device", install/update steps), and
  `tools/deploy.sh` if it must be uploaded;
- **writes to flash at runtime** → [docs/storage.md](docs/storage.md)'s table, with how often and how much. Nothing
  periodic reaches flash; log-like data is appended and cut in one go, down to about half, never
  rewritten per event ([docs/adding-a-feature.md](docs/adding-a-feature.md), "Data on the speaker");
- **adds a config key or a board-profile key** → both `yastationd/configs/*.example`, and
  [docs/porting-a-speaker.md](docs/porting-a-speaker.md) for profile keys. A config key is described **only** in the registry
  (`yastationd/internal/config/registry.go`, rules in [docs/settings.md](docs/settings.md)), which feeds the parser,
  the settings pages, the API and the sync (its value is a `Config` field with a default in
  `config.go`), so give it everything there:
  - a `Group` whose section sits on the right page (`config.Groups`: by topic, never a page per
    mechanism; a new big feature may get its own section and page);
  - a `Label` and a `Doc` paragraph a user understands: what it does, the trade-off, units, what
    empty/0 means;
  - the flags, each decided, not defaulted: `Runtime` only when every consumer reads it through
    `a.cfg()` at the point of use (never copied at start; otherwise it is a restart key), `Sync`
    unless it is this speaker's own (identity, addresses, calibration, files, ports), `Advanced`
    when rarely touched, `Needs` when it is for certain hardware, `Hidden` only for keys set elsewhere;
  - a key that belongs next to an HA option goes into `AFTER` in `web/src/settings.tsx`, a new HA
    option into `OPTIONS` there (with its group and doc);
  - tests: `registry_test.go` round-trips every key by itself; add one for a special parser or
    behaviour;
- **needs a new build step or toolchain** (a helper, a front-end, a pinned tool) → its Makefile
  target, a target in `tools/build.sh` (and a `docker/<toolchain>.Dockerfile` when it needs a
  new toolchain), [docs/building.md](docs/building.md). **The host needs only docker, sh, make, git and ssh** (plus the
  base tools: coreutils, sed, awk, grep, find, tar): every
  step a user or a sibling repo runs (building, converting sounds/clips/videos, checking packs)
  runs in a pinned container through `tools/build.sh`. A step that needs Go, node, ffmpeg, zstd,
  jq or Python on the host is a bug, even when it works on this machine (the owner's has them all;
  others don't). Check a new step on a host without those tools;
- **is something a user would notice** → [README.md](README.md) (and [yastationd/README.md](yastationd/README.md) for the daemon),
  with any login, address or default they need;
- **uses or produces a binary we don't rebuild from source each time** (a vendor library, a
  third-party bundle, a build we keep) → record it in `<vendor-repo>` (`tools/record-binary.sh`),
  and after changing what a unit carries, `tools/snapshot-unit.sh <label>` there.

Before every release, walk [docs/releasing.md](docs/releasing.md) → "Before tagging". A deploy that failed (the
script did not print `ok` for a unit) means that unit still runs the old build: check before
testing on it.

## Tests are part of the change

- A feature or a fix comes with its test in the same change ([docs/adding-a-feature.md](docs/adding-a-feature.md), "Tests";
  a bug gets a failing test first, [docs/fixing-a-bug.md](docs/fixing-a-bug.md)). Run `go test ./...` in `yastationd/`
  (and `-race` in a package with goroutines) before every commit; a commit never leaves it red.
- **Golden files** (`yastationd/internal/*/testdata/*.golden`) pin what others depend on: HA's
  discovery, the commands, the API's routes, every frame of the display and the ring. A failing one
  means the change is visible outside. A refactor must not change them. A change that is meant:
  `go test ./internal/<pkg> -run <Test> -update` for that package only, read the diff, name the
  visible change in the commit message. Never edit one by hand, never regenerate to get a green run
  without reading the diff, never drop a case to hide one.
- A new entity, command, API route, clock face, glyph or ring effect extends the matching golden
  test in the same change (the table in [docs/adding-a-feature.md](docs/adding-a-feature.md), "Golden files").
- Tests touch nothing outside their temp directory and no device; no fixed sleeps, no wall clock in
  what is compared.

## Sibling-project initialization

- If you create a **sibling project** (anything at `../<name>` outside this repo), don't leave it as a bare folder. Give it the same baseline setup this project has, before writing substantial code into it:
  - its own `CLAUDE.md` stating the project's purpose, directives, and intended visibility;
  - a `docs/` folder with an index ([docs/index.md](docs/index.md)) for design notes and findings;
  - its own initialized git repository with a sensible `.gitignore`.
- First decide and record the new project's visibility (private vs. public) and apply matching precautions — e.g. keep personal data and internal hostnames/IPs out of anything that may become public.

## Public-repo rules

- **Never commit personal data** in code, comments, examples, commit messages, docs or any file: IP
  addresses, hostnames, domains of personal infra, SSIDs, MACs, device serials/IDs, API
  keys/tokens/passwords, people's names, paths that reveal personal info. Use placeholders
  (`<speaker-ip>`, `<ha-host>`, RFC 5737 `192.0.2.x` in tests). Real values go to the gitignored
  `*.local.md` files or Claude memory.
- **Never commit vendor binaries, firmware, models or audio** (the `.so` libraries, spotter models,
  voice prompts): the CFW uses the copies on the user's own device at runtime.
- **Before every push**, grep the diff for private values (LAN prefixes, the user's hostnames,
  MAC-like strings) — a public push can't be taken back.
