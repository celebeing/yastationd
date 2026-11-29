# yastationd — build, test, and the one-off install steps (guide: docs/deploying.md). Updating a
# speaker is tools/deploy.sh; `make deploy` is a shortcut to it for the one speaker set here.
# A CGO-free static armv7 binary runs on every supported userland (armhf, and aarch64 kernels with
# 32-bit EL0 support).
BIN      := yastationd
OUT      := build/$(BIN)
PKG      := ./cmd/yastationd
RINGDEMOBIN := build/ringdemo
FBLEDDEMOBIN := build/fbleddemo
# Device address, SSH key and platform come from local.mk (gitignored; see local.mk.example).
-include local.mk
DEVICE   ?= root@yastation.local
PLATFORM ?= bergamot

# Deployment defaults come from the selected board profile; command-line/local.mk overrides
# remain authoritative. Only the two platform keys are read: a profile is the daemon's config
# format, not a makefile (a `$`, a leading tab or a Make keyword in it must not break the build).
PLATFORM_PROFILE := internal/board/profiles/$(PLATFORM).conf
ifeq ($(wildcard $(PLATFORM_PROFILE)),)
$(error unknown PLATFORM "$(PLATFORM)" (no $(PLATFORM_PROFILE)))
endif
profile_key = $(shell sed -n 's/^[[:space:]]*$(1)[[:space:]]*=[[:space:]]*//p' $(PLATFORM_PROFILE) | sed 's/[[:space:]]*$$//' | head -1)
DESTDIR     ?= $(call profile_key,platform\.cfw_root)
HELPER_ARCH ?= $(call profile_key,platform\.userland_arch)

# The version comes from the latest v* tag (docs/releasing.md); see internal/version.
VERSION  := $(shell git describe --tags --match 'v*' --dirty --always 2>/dev/null || echo dev)
GOFLAGS  := -trimpath -ldflags="-s -w -X github.com/celebeing/yastationd/yastationd/internal/version.Version=$(VERSION)"
GOENV    := CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7

.PHONY: web webui-dist all platform-info build build-ringdemo build-fbleddemo test vet clean stage stage-tmp stage-ringdemo stage-fbleddemo redeploy-tmp install-initd sounds sounds-convert vqe-models voice-models deploy clips clips-convert deploy-egress ota-block video video-convert video-convert-in pack host-build

# The host needs only docker, sh, git and ssh (docs/building.md, "What the host needs"): the targets a
# user runs do their Go/ffmpeg/zstd work through ../tools/build.sh, in the pinned images. Inside an
# image build.sh sets IN_BUILDER=1 and the same targets do the work themselves (never docker there).
IN_BUILDER ?=
BUILDSH := ../tools/build.sh


all: test build

platform-info:
	@printf 'platform=%s cfw_root=%s userland_arch=%s\n' '$(PLATFORM)' '$(DESTDIR)' '$(HELPER_ARCH)'

# The web app (../web), built into internal/webui/dist for go:embed in the pinned builder container
# (../tools/build-web.sh; docs/web-ui.md). Not committed: `make build` rebuilds it whenever its
# source changed. Plain `go build`/`go test` work without it (the daemon then serves a "not built"
# page instead of the app).
WEB_SRC := $(shell find ../web/src -type f) $(wildcard ../web/index.html ../web/package.json ../web/pnpm-lock.yaml ../web/vite.config.ts ../web/tsconfig.json)
webui-dist: internal/webui/dist/app/index.html
internal/webui/dist/app/index.html: $(WEB_SRC)
	../tools/build-web.sh
web:
	../tools/build-web.sh

build: webui-dist
	$(GOENV) go build $(GOFLAGS) -o $(OUT) $(PKG)
	@file $(OUT)
	@echo "version $(VERSION)"

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -rf build

# First-install steps may meet only the install kit's dropbear (no scp, no SFTP), so these targets
# stream files over ssh via `cat >`; tools/deploy.sh copies with scp after its OpenSSH step.
# SSHKEY: optional; empty, ssh picks the key from the agent and ~/.ssh/config.
SSHKEY   ?=
SSH      := ssh $(if $(SSHKEY),-i $(SSHKEY) -o IdentitiesOnly=yes) $(DEVICE)

# The daemon, tested and built in the Go image (tools/build.sh yastationd), for the targets that ship it.
host-build:
	$(BUILDSH) yastationd

# Copy the binary + the init hook to $(DESTDIR) (persistent, no rootfs write, no autostart).
stage: host-build
	$(SSH) 'mkdir -p $(DESTDIR)/bin $(DESTDIR)/init.d'
	$(SSH) 'cat > $(DESTDIR)/bin/$(BIN).new' < $(OUT)
	$(SSH) 'mv $(DESTDIR)/bin/$(BIN).new $(DESTDIR)/bin/$(BIN) && chmod +x $(DESTDIR)/bin/$(BIN)'
	$(SSH) 'cat > $(DESTDIR)/init.d/S52zyastationd && chmod +x $(DESTDIR)/init.d/S52zyastationd' < init.d/S52zyastationd
	$(SSH) 'cat > $(DESTDIR)/init.d/supervise.sh.new && mv $(DESTDIR)/init.d/supervise.sh.new $(DESTDIR)/init.d/supervise.sh' < init.d/supervise.sh
	$(SSH) 'cat > $(DESTDIR)/bin/diag.sh.new && chmod 755 $(DESTDIR)/bin/diag.sh.new && mv $(DESTDIR)/bin/diag.sh.new $(DESTDIR)/bin/diag.sh' < scripts/diag.sh
	@echo "staged to $(DEVICE):$(DESTDIR) — not yet autostarted (see install-initd)"

# LED dev tools are not part of deploy/stage. Build and ship them to /tmp on demand for
# on-device verification; stop yastationd first so two processes do not write the same LEDs.
build-ringdemo:
	$(GOENV) go build $(GOFLAGS) -o $(RINGDEMOBIN) ./cmd/ringdemo
	@file $(RINGDEMOBIN)

stage-ringdemo:
	$(BUILDSH) make:build-ringdemo
	$(SSH) 'cat > /tmp/ringdemo.new && chmod +x /tmp/ringdemo.new && mv /tmp/ringdemo.new /tmp/ringdemo' < $(RINGDEMOBIN)
	@echo "ring effects: ssh $(DEVICE) '/tmp/ringdemo -board auto'"

build-fbleddemo:
	$(GOENV) go build $(GOFLAGS) -o $(FBLEDDEMOBIN) ./cmd/fbleddemo
	@file $(FBLEDDEMOBIN)

stage-fbleddemo:
	$(BUILDSH) make:build-fbleddemo
	$(SSH) 'cat > /tmp/fbleddemo.new && chmod +x /tmp/fbleddemo.new && mv /tmp/fbleddemo.new /tmp/fbleddemo' < $(FBLEDDEMOBIN)
	@echo "screen smoke: ssh $(DEVICE) '/tmp/fbleddemo -clock'  (or -uwu)"

# Throwaway copy in tmpfs for manual on-device testing (gone on reboot). Written aside and
# renamed in, so it works while the old binary runs (a supervisor respawn then picks it up).
stage-tmp: host-build
	$(SSH) 'cat > /tmp/$(BIN).new && chmod +x /tmp/$(BIN).new && mv /tmp/$(BIN).new /tmp/$(BIN)' < $(OUT)

# stage-tmp, then kill the running /tmp binary so its supervisor respawns the new one.
redeploy-tmp: stage-tmp
	$(SSH) 'kill $$(ps w | awk "\$$3==\"/tmp/$(BIN)\" {print \$$1}")'


# Install the init hook (rootfs edit: remount rw/ro around it).
install-initd: stage
	printf '%s\n' 'set -e' 'mount -o remount,rw /' 'trap "sync; mount -o remount,ro /" EXIT' \
	  'cp $(DESTDIR)/init.d/S52zyastationd /etc/init.d/' \
	  'chmod +x /etc/init.d/S52zyastationd' | $(SSH) 'sh -s'

# Install the egress lock (init.d/egress.sh -> $(DESTDIR)/egress.sh, IPv4 + IPv6) and apply it. The
# running copy is kept as egress.sh.prev; the new one is first run read-only (status). The boot hook
# /etc/init.d/S99zzegress that runs `lock` comes with the install kit (docs/deploying.md §0).
deploy-egress:
	$(SSH) 'cat > $(DESTDIR)/egress.sh.new' < init.d/egress.sh
	printf '%s\n' 'set -e' 'D=$(DESTDIR)' 'sh $$D/egress.sh.new status >/dev/null' \
	  '[ -f $$D/egress.sh ] && cp -p $$D/egress.sh $$D/egress.sh.prev' \
	  'chmod +x $$D/egress.sh.new && mv $$D/egress.sh.new $$D/egress.sh' \
	  'sh $$D/egress.sh lock' 'sh $$D/egress.sh status' | $(SSH) 'sh -s'

# Third update guard: replace the OTA signing key with init.d/ota-block.pub, a public key whose
# private half was never kept, so no update package can pass the signature check. The vendor key is
# kept as ota_script.pub.orig (restore: copy it back). rootfs write, remount rw/ro around it.
ota-block:
	$(SSH) 'cat > /tmp/ota-block.pub' < init.d/ota-block.pub
	printf '%s\n' 'set -e' 'Q=/system/vendor/quasar' 'mount -o remount,rw /' \
	  'trap "sync; mount -o remount,ro /" EXIT' \
	  '[ -f $$Q/ota_script.pub.orig ] || cp -p $$Q/ota_script.pub $$Q/ota_script.pub.orig' \
	  'cp /tmp/ota-block.pub $$Q/ota_script.pub' 'rm -f /tmp/ota-block.pub' \
	  'cmp -s $$Q/ota_script.pub $$Q/ota_script.pub.orig && { echo "ota-block: key unchanged"; exit 1; }' \
	  'echo "ota-block: vendor key replaced (.orig kept)"' | $(SSH) 'sh -s'

# Vendor sounds the daemon plays with aplay, which only does wav. The device copies are opus or
# mp3 (bergamot 0.369: ru-RU/no_power.opus; pickle and bergamot 0.6.x: an Ogg/Opus file *named*
# .wav; the volume tick: common/volume_sound.mp3, or sounds/volume_sound.mp3 on 0.6.x), and
# there's no decoder on board: pull, decode on the host, put a real wav under $(DESTDIR)/sounds/.
# Vendor audio, so it's never stored in the repo. A failed decode leaves the old file alone.
SOUNDS ?= no_power volume_sound notification_sound something_went_wrong backend_unavailable \
	calls_connected calls_ended calls_busy calls_ringing_incoming calls_ringing_outgoing
# Per-sound ffmpeg filters: the announce chime is the stock notification sound, made quieter; the
# error phrase is cut after «К сожалению, что-то пошло не так.» (its second sentence asks to redo
# the setup; the file is the same on every firmware we have, the pause is at 2.41-3.15 s).
AF_notification_sound := -af volume=-8dB
# The firmware's call sounds are uneven: its hang-up tone is ~15 dB below the others and its
# incoming ring ~11 dB below the outgoing one (peaks -20 and -13.5 dBFS); lifted to match.
AF_calls_ended := -af volume=12dB
AF_calls_ringing_incoming := -af volume=9dB
AF_something_went_wrong := -af atrim=0:2.6,afade=t=out:st=2.45:d=0.15
# Fetched over ssh on the host into build/sounds/, decoded in the tools image (sounds-convert),
# uploaded from the host.
sounds:
	@rm -rf build/sounds; mkdir -p build/sounds
	set -e; for s in $(SOUNDS); do \
	  if ! $(SSH) "d=/system/vendor/quasar/sounds; for f in ru-RU/$$s.opus ru-RU/$$s.wav ru-RU/$$s.mp3 common/$$s.mp3 $$s.mp3; do [ -f \$$d/\$$f ] && exec cat \$$d/\$$f; done; exit 1" > build/sounds/$$s.src; then \
	    echo "  $$s: not on this firmware, skipped"; rm -f build/sounds/$$s.src; \
	  fi; \
	done
	$(BUILDSH) make:sounds-convert
	$(SSH) 'mkdir -p $(DESTDIR)/sounds'
	set -e; for w in build/sounds/*.wav; do \
	  [ -f "$$w" ] || continue; s=$$(basename $$w .wav); \
	  $(SSH) "cat > $(DESTDIR)/sounds/$$s.wav.new && mv $(DESTDIR)/sounds/$$s.wav.new $(DESTDIR)/sounds/$$s.wav" < $$w; \
	  echo "  $$s"; \
	done
	rm -rf build/sounds

# build/sounds/<name>.src (as on the firmware: opus, mp3, Ogg) -> <name>.wav, 48 kHz stereo (ffmpeg).
sounds-convert:
	set -e; for f in build/sounds/*.src; do \
	  [ -f "$$f" ] || continue; s=$$(basename $$f .src); \
	  case $$s in notification_sound) af="$(AF_notification_sound)";; something_went_wrong) af="$(AF_something_went_wrong)";; \
	    calls_ended) af="$(AF_calls_ended)";; calls_ringing_incoming) af="$(AF_calls_ringing_incoming)";; *) af=;; esac; \
	  ffmpeg -v error -y -i $$f $$af -ar 48000 -ac 2 build/sounds/$$s.wav; \
	done

# The VQE's call-mode noise reducer (docs/intercom.md, "The VQE call mode"). spotter-host loads it
# as <models>/noise_reducer/model.nnet; firmware 0.369 ships it as model_call.nnet (copied here);
# orion's 3.21 ships it as model.nnet, the name its own library loads (nothing to do). Copied
# from the unit's own firmware when it has one, else from VQE_MODEL (a local file, e.g. from your
# own firmware dump). Vendor data, never stored in the repo.
VQE_MODEL ?=
vqe-models:
	set -e; d=/system/vendor/quasar/vqe_models/noise_reducer; t=$(DESTDIR)/vendor/vqe_models/noise_reducer; \
	if $(SSH) "[ -f $$d/model.nnet ] && [ ! -f $$d/model_call.nnet ]"; then \
	  echo "  the firmware ships noise_reducer/model.nnet, the name its VQE loads (orion): nothing to do"; exit 0; \
	fi; \
	$(SSH) "mkdir -p $$t"; \
	if $(SSH) "[ -f $$d/model_call.nnet ]"; then \
	  $(SSH) "cp $$d/model_call.nnet $$t/model.nnet.new && mv $$t/model.nnet.new $$t/model.nnet && \
	    { [ -f $$d/model_call_meta.json ] && cp $$d/model_call_meta.json $$t/model_meta.json || true; }"; \
	  echo "  from the unit's firmware"; \
	elif [ -n "$(VQE_MODEL)" ]; then \
	  $(SSH) "cat > $$t/model.nnet.new && mv $$t/model.nnet.new $$t/model.nnet" < "$(VQE_MODEL)"; \
	  m=$$(dirname "$(VQE_MODEL)")/model_call_meta.json; \
	  [ -f "$$m" ] && $(SSH) "cat > $$t/model_meta.json" < "$$m" || true; \
	  echo "  from $(VQE_MODEL)"; \
	else \
	  echo "  no call-mode model on this firmware: pass VQE_MODEL=<model_call.nnet>"; exit 1; \
	fi; \
	$(SSH) "ls -la $$t"

# Voice ID's models (docs/voice-id.md) for a unit whose firmware has only the old voiceprint model
# (Mini 3 0.6.x): the bio_lingware directory of a newer firmware (Mini 3 0.369, Mini 3 Pro, Station
# 3) you have, VOICE_MODELS=<dir>, goes to $(DESTDIR)/vendor/bio_lingware. A unit whose own firmware
# has the newer model needs nothing. Vendor files: never stored in the repo.
VOICE_MODELS ?=
voice-models:
	set -e; d=/system/vendor/quasar/bio_lingware; t=$(DESTDIR)/vendor/bio_lingware; \
	if $(SSH) "grep -q '\"embedding-dim\": *512' $$d/tflite-online-ecapa-tdnn-frontend/config.json 2>/dev/null"; then \
	  echo "  the firmware has the newer voiceprint model: nothing to do"; exit 0; \
	fi; \
	test -n "$(VOICE_MODELS)" || { echo "  the firmware's voice models are old: pass VOICE_MODELS=<a newer firmware's bio_lingware dir>"; exit 1; }; \
	grep -q '"embedding-dim": *512' "$(VOICE_MODELS)/tflite-online-ecapa-tdnn-frontend/config.json" || \
	  { echo "  $(VOICE_MODELS) is not the newer model (embedding-dim 512)"; exit 1; }; \
	$(SSH) "rm -rf $$t.new && mkdir -p $$t.new"; \
	tar -C "$(VOICE_MODELS)" -cf - . | $(SSH) "tar -C $$t.new -xf - && rm -rf $$t && mv $$t.new $$t && ls -R $$t"

# The video display mode's files (docs/video-mode.md) from a local video you supply: VIDEO=<file>.
# video-convert only converts (cmd/videoconv, ffmpeg) into build/media/; video also uploads them to
# $(DESTDIR)/media/ (the daemon's default video_frames / video_audio). VIDEO_FLAGS go to videoconv
# (-fit crop, -fps 25). Third-party media: never stored in the repo.
VIDEO ?=
VIDEO_FLAGS ?=
# Build and check an asset pack (docs/asset-packs.md): make pack PACK=<pack dir or .zip> [PACK_OUT=x.zip]
PACK ?=
PACK_OUT ?=
pack:
	@test -n "$(PACK)" || { echo "usage: make pack PACK=<pack dir or .zip> [PACK_OUT=out.zip]"; exit 2; }
	$(BUILDSH) packtool
	build/packtool $(if $(PACK_OUT),-o $(PACK_OUT)) "$(PACK)"

# The video is copied into build/media/ (the image sees only the repo), converted in the tools image.
video-convert:
	@test -n "$(VIDEO)" || { echo "usage: make video VIDEO=<local video file>"; exit 2; }
	@mkdir -p build/media
	cp "$(VIDEO)" build/media/input
	MAKE_VARS='VIDEO_FLAGS="$(VIDEO_FLAGS)"' $(BUILDSH) make:video-convert-in
	rm -f build/media/input
video-convert-in:
	go build -o build/videoconv ./cmd/videoconv
	build/videoconv $(VIDEO_FLAGS) -frames build/media/video.led.gz -audio build/media/video.wav build/media/input
video: video-convert
	$(SSH) 'mkdir -p $(DESTDIR)/media'
	set -e; for f in video.led.gz video.wav; do \
	  $(SSH) "cat > $(DESTDIR)/media/$$f.new && mv $(DESTDIR)/media/$$f.new $(DESTDIR)/media/$$f" < build/media/$$f; \
	done

# Stock clock animation clips (docs/display-expressions.md). Firmware 0.369 ships them as
# zstd-compressed binary .binscled, and the device has no zstd: pull, decompress and convert to the
# text .scled on the host (cmd/clipconv), put them under $(DESTDIR)/clips/. Firmware that already
# ships text .scled needs nothing (the daemon reads the firmware's directory too). Vendor data, so
# never stored in the repo.
CLIPS_SRC ?= /system/vendor/quasar/ledpatterns/clock
clips:
	@rm -rf build/clips; mkdir -p build/clips
	set -e; names=$$($(SSH) 'cd $(CLIPS_SRC) 2>/dev/null && ls *.binscled.zst 2>/dev/null' | sed 's/\.binscled\.zst$$//'); \
	if [ -z "$$names" ]; then echo "no binary clips on $(DEVICE): nothing to convert"; exit 0; fi; \
	for n in $$names; do $(SSH) "cat $(CLIPS_SRC)/$$n.binscled.zst" > build/clips/$$n.binscled.zst; done
	@[ -n "$$(ls build/clips)" ] || exit 0; $(BUILDSH) make:clips-convert
	set -e; [ -n "$$(ls build/clips/*.scled 2>/dev/null)" ] || exit 0; $(SSH) 'mkdir -p $(DESTDIR)/clips'; \
	for c in build/clips/*.scled; do n=$$(basename $$c .scled); \
	  $(SSH) "cat > $(DESTDIR)/clips/$$n.scled.new && mv $(DESTDIR)/clips/$$n.scled.new $(DESTDIR)/clips/$$n.scled" < $$c; \
	  echo "  $$n"; \
	done; rm -rf build/clips

# build/clips/<name>.binscled.zst -> <name>.scled (zstd, cmd/clipconv).
clips-convert:
	go build -o build/clipconv ./cmd/clipconv
	set -e; for z in build/clips/*.binscled.zst; do \
	  [ -f "$$z" ] || continue; n=$$(basename $$z .binscled.zst); \
	  zstd -q -d -c $$z > build/clips/$$n.binscled; \
	  build/clipconv build/clips/$$n.binscled > build/clips/$$n.scled; \
	done

# A shortcut for tools/deploy.sh with the one speaker set here (DEVICE, PLATFORM, DESTDIR,
# HELPER_ARCH): the same docker build, helpers, swap and checks. Several speakers, or anything
# beyond a plain update: tools/deploy.sh itself (docs/deploying.md §4).
deploy:
	@mkdir -p build
	@printf '%s %s %s %s\n' '$(DEVICE)' '$(PLATFORM)' '$(DESTDIR)' '$(HELPER_ARCH)' > build/deploy.hosts
	SSHKEY='$(SSHKEY)' ../tools/deploy.sh $(CURDIR)/build/deploy.hosts
