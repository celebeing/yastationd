# Room calibration with a phone as the measurement mic: master plan

Status: plan (2026-12-04), nothing built. It replaces the measurement half of
[acoustic-correction-design.md](acoustic-correction-design.md), which measured with the speaker's
own mics. The correction half of that design stays: cuts-only biquads in a custom ALSA PCM
plugin, ≤ 0 dB ceiling, per-speaker opt-in. The shipped self-measurement
([acoustic-calibration.md](../acoustic-calibration.md)) stays as a diagnostic.

## Why not the speaker's own mics

The mics sit centimetres from the drivers, so they mostly hear the direct sound. What a person
hears at the sofa is the room's contribution, and the mics barely capture it. Turning their
reading into "what the listener hears" would need a target (house) curve and guesses about the
room. A mic at the listening position measures that directly.

## Prior art

- **No open protocol** exists for "a phone as a measurement mic". Every vendor has its own
  closed flow.
- **Sonos Trueplay** is the same idea: the speaker plays sweeps while the owner walks the room
  with a phone recording. For years it was iPhone-only: Sonos keeps a per-model mic response
  table, and Android mics vary too much. Android got "Quick Tune" instead, which uses the
  speaker's own mics.
- **Room EQ Wizard (REW)** is the hobbyist standard: sweeps, filter fitting, biquad export, a
  REST API. It runs on a PC and expects a USB measurement mic (UMIK-1 and the like). It has no
  phone app. Its exported filters could still feed our plugin (a side door for owners who have
  a measurement mic).
- **Phone analysers** (AudioTools and SignalScope on iOS, Spectroid on Android) are real-time
  spectrum analysers. They are not synchronised to our playback and export no filters.
- **Dirac Live and Audyssey** use their own mic, or the receiver's mic; the phone is only a
  remote there.

## The approach: the web app in the phone's browser

No app to install. The calibration page opens on the phone and records the phone's mic while the
speaker plays a sweep:

- `getUserMedia` with `echoCancellation`, `noiseSuppression` and `autoGainControl` off. iOS
  then switches to a near-measurement mode; Android varies by model.
- The sweep is found in the recording by cross-correlation, so no clock sync is needed (magnitude
  only).
- The deconvolution runs in the browser, or the speaker runs it on the uploaded capture.

**Cancelling the phone's mic without knowing it: relative measurement.** Measure twice:

1. **Near field:** the phone a few centimetres from the speaker. This captures the speaker plus
   the phone's mic, with little room.
2. **Listening position:** the speaker, plus the room, plus the phone's mic. Several positions,
   averaged.

Dividing (2) by (1) cancels both the phone's mic and the speaker's own response. What is left is
the room's contribution, which is exactly what the correction should undo, and no house curve
is involved.

Limits:
- Below about 80–100 Hz many phone mics roll off hard, so the signal-to-noise ratio is poor
  exactly where room modes live. Repeats or a longer sweep help; a louder one is not allowed:
  the sweep cap of [acoustic-calibration.md](../acoustic-calibration.md) stays.
- Near-field placement must be repeatable. The page says where to hold the phone and checks the
  level.

## The blocker: a secure context

Browsers give a page the microphone only on HTTPS (or localhost). The web app is served over
plain HTTP on the LAN. Options:

| Option | Trade-off |
|---|---|
| A self-signed certificate on the speaker | a browser warning on every new phone; iOS is strict about such certificates |
| A Chrome flag that treats the speaker's origin as secure (Android) | fine for the owner, not something to ask of users |
| The measurement page served through HA (usually already on HTTPS), talking to the speaker's API | another moving part, plus CORS and the login across origins |
| A tiny companion app | an app to install and maintain, the thing this plan avoids |

To decide after the prototype.

## Bonus: the mic curves existing apps already have

If the per-model curves can be taken from existing apps, absolute measurement works too (no
near-field step, and the low end compensated), and Android stops being second-class. Where to
look:

- **The Sonos app**, for Trueplay's per-iPhone tables: bundled in the app, or fetched from the
  vendor's servers.
- **Measurement apps** that ship per-device calibration presets: AudioTools (iOS), SignalScope
  (iOS), the Android sound-meter apps (often only a dB offset per model, not a curve).
- **Public data:** REW and audio forum threads with measured phone mic curves; papers on
  smartphone mics as sound level meters.

Rules if we find them:
- Treat the extracted data as vendor data. It goes to the private vendor repo, never to this
  public one (the same rule as vendor binaries).
- The CFW only loads a curve file the owner supplies.
- Static inspection only: the apps' code is never run outside the phone it was installed on
  (the house rule for foreign data).

## Phases

0. **Prototype outside the firmware.** A bare HTML page, plus the existing sweep on the dev
   Station 3 at the capped level, on the owner's phone. Questions it must answer:
   - Do repeated captures agree within ~1–2 dB?
   - Are the room modes visible?
   - Does the near-field ratio stay stable when the phone moves a little?
1. **Secure context**, picked from the table above.
2. **The Calibration page flow:** a guided near-field capture, then the listening positions, the
   curve, the chosen filters.
3. **The correction:** the plugin and the fit of [acoustic-correction-design.md](acoustic-correction-design.md),
   phases 2–4, with the measurement swapped for this one.
4. **Optional:** load a mic curve or REW filters supplied by the owner.

Hardware scope: Station 3 first, since its sweep level is verified. The Minis need their own
verified sweep level before they can play one.
