# Soft replies: a quiet answer to a quiet voice

Status (2026-12-09): built, tested on the desk (Go tests); not yet listened to on a unit. Off by
default (`soft_reply`).

A request said quietly in a quiet room is answered quieter than the speaker's volume: the
listening sound must not shout over someone who keeps their voice low at night, and neither
should the answer. The speaker then has two volumes: its own, which is how loud it may be (a
living room speaker set high keeps the right to be loud), and a **quiet volume** (the option
`quiet_volume`, a second slider on the same 0..100 scale) it comes down to when asked quietly. The answer is
only ever turned down.

## What it does

- **At the wake word** the speaker takes two readings from the raw mic channel the room sound
  sensors use ([sensor-calibration.md](sensor-calibration.md), "Sound"), both in dB SPL:
  - the **voice**: how loud «Алиса» was, the same number the wake arbitration claims with
    ([wake-arbitration.md](wake-arbitration.md): the loudest 20 ms blocks of the last 1.2 s);
  - the **room**: the quiet fifth of the last 2 s (the voice's own peaks stay out of it), or the
    last minute's median level (our own playback left out) when that is louder. The last
    seconds alone do right after a start, before the first minute closes (v1 waited for that
    minute and answered the first requests at full volume).
- **How far down** is decided there, once, as a share of the way from the speaker's volume to
  the quiet volume: how low the voice was × how quiet the room is (`softShare`,
  `internal/app/softreply.go`).

  | | the speaker's volume | the quiet volume |
  |---|---|---|
  | Voice | `soft_reply_from` (55 dB SPL) or louder | 10 dB under it (45) or lower |
  | Room | 48 dB SPL or louder | 42 dB SPL or under |

  A straight line between, the two multiplied: a voice at 50 in a silent room is answered half
  way (in dB) between the two volumes.
- **The cut in dB** is that share of the distance between the speaker's volume as it is when the
  sound plays and the quiet volume, both through the board's curve and `volume_max`, converted by
  the board's `audio.volume_db` (the amp's dB at Master 0 and at the top; hardvold's Master is a
  straight line in dB on all three boards). A speaker at 80 % with a quiet volume of 30 % comes
  down about 27 dB (Mini 3) for the lowest voice; one already at 30 % or under is not changed.
- **It lasts the dialog:** the sounds of the voice stages (the moments in the voice slot:
  `listening`, `thinking`, `dialog_end`, the errors), the answer and the follow-ups, for 5 min
  after the last answer started. The share never moves under a conversation (a volume key does
  count: the volume is read when each sound starts). The next wake word decides again.
- **Not touched:** announcements, alerts, notifications, timers, calls, the volume tick, music:
  what calls for attention keeps the speaker's volume. A dialog started with the voice key has no
  wake word to go by and plays as it is.
- **No reading, no cut:** no mic levels (less than a second of them), no calibration
  (`mic.spl_offset` 0), a board without `audio.volume_db`, or music playing (the room then reads
  loud by itself).
- **The quiet volume at or above the speaker's volume changes nothing:** an answer is never made
  louder.

How it is made quieter: the mixer has one volume for everything, so the gain is applied to the
samples. A sound file is read, scaled and handed to aplay on its stdin (`hw.Player`, `pcm.ScaleWAV`);
the answer's stream is scaled on its way to aplay (`pcm.Gain`). With no cut both paths are what
they were. Each decision is one log line (`soft reply voice=… room=… known=… share=… cut_db=…`),
which is what the thresholds are tuned from.

## Why these readings

Measured on three Station 3 units over ten days (2026-11-29 … 12-09):

- **The room's floor says little.** It read 37-40 dB SPL in dead silence and on an ordinary
  evening alike, and 47-48 with something running: the mic's own noise hides everything under
  about 39. So the room cannot tell "silent" from "calm"; it can only say "not noisy". That is
  why it gates the cut and the voice sizes it.
- **The voice spreads well.** At the speaker that answered, «Алиса» came at 50-66 dB SPL (the
  middle at 57, 10-25 dB over the floor); the quiet ones, and the speakers further away, at 42-48.

**One voice around one room (2026-12-09, Station 3, the daemon stopped, the raw 13-channel
96 kHz capture):** the owner spoke a sentence at each of 19 places and efforts, naming them
aloud. In the wake word's measure (the loudest 8 of 60 blocks, over each 1.2 s of the sentence,
the median; room at 40 dB SPL):

| Voice | Where | dB SPL |
|---|---|---|
| ordinary | 1 m, 1.5 m, 2 m; facing, sideways, back turned, behind an object | 54-57 |
| ordinary | about 4 m, the far wall | 53 |
| slightly raised | a far corner, no line of sight | 52 |
| raised | at the desk (1 m) / the two far corners | 69 / 61-62 |
| lowered, "not a whisper" | at the desk | 53.5 |
| very quiet | at the desk, four takes; the last a whisper | 51, 46, 46, 49 |
| ordinary / very quiet | 10-15 cm from the speaker | 73 / 61 |

- **Inside a room the distance costs little:** from 1 m to the far wall an ordinary voice loses
  3-4 dB, and turning away 1-2 dB: past about a metre the mic hears mostly the room, not the
  direct sound. How the voice is used moves the level by 20 dB. So the level at the mic is a fair
  measure of the voice's effort anywhere in the room, and the "far or quiet?" confusion is 3-4 dB
  wide there. It is not for a voice from the next room, and for one right at the speaker
  (+17 dB at 10 cm: a very quiet voice there reads as a raised one, and is answered at full
  volume).
- A voice only slightly lowered reads as an ordinary one; the very quiet ones stand 4-10 dB
  under. Hence `soft_reply_from` = 55 with the quiet volume reached at 45. One 1.2 s window
  wanders by a few dB around the sentence's median, so the same voice is not answered at exactly
  the same level each time.
- **What did not measure the distance** in the same recording: the coherence between the mics
  (1-4 kHz, all pairs) is 0.8 at 10-15 cm and 0.2-0.36 everywhere from 1 m on (facing within 2 m
  at the upper end, far or turned away at the lower): it tells "right at the speaker" from "in
  the room" and little more. The envelope's fastest decay and the share of 6-16 kHz showed no
  trend with the distance; in a quiet voice they are noise-limited. The channels above 20 kHz
  carried nothing of the voice. One take, one room, one voice: an indication, not a result.

Known limits:

- **A voice from far away reads lower**, by 3-4 dB across a room (above) and by much more
  from the next room, and is answered quieter for it. The room gate keeps this to quiet rooms,
  the arbitration to the nearest speaker, and the quiet volume is as low as it goes.
- A follow-up's own level is not measured: the dialog keeps the wake word's cut.

## Not built

- **Louder in a noisy room.** That moves Master above what the owner set and needs the music's
  gain moved the other way ([music-sources.md](music-sources.md), "Two volumes"); the owner asked
  for downward only.
- **The distance to the voice.** A compact array cannot range a far source from the delays
  between its mics (they give a direction, [wishlist.md](wishlist.md), "where a voice or a noise
  came from"). What could: the share of direct sound against the room's reverberation in the
  wake word (to be tried), or on Station 3 its ultrasound transducer as a sonar
  ([wishlist.md](wishlist.md), "Orion's ultrasound rig"). The levels of several speakers that heard
  the word are no measure: a door open or shut changes them more than the distance does.

## Settings

| Key | Default | |
|---|---|---|
| `soft_reply` | off | on/off; a restart key (it may be what starts the mic level meter); shared |
| `soft_reply_from` | 55 | on the Sound page beside the switch; «Алиса» under this level at the mic (dB SPL) starts the way down, 10 dB lower is the quiet volume; live; shared |

**The quiet volume** is an option, not a config key: `number.<speaker>_quiet_volume` in Home
Assistant (`yastation/<id>/quiet_volume/set`, 0..100, default 30), a "Quiet" slider under the
volume on the web app's speaker card, kept in the state file (`quiet_level`); each speaker has its
own. The entity and the slider exist only with `soft_reply` on. Its 0..100 is the volume's own
scale (the board's curve and `volume_max`): 25 is what the speaker's volume at 25 sounds like.

A sound's own volume in a moment's step (`"volume"`, [asset-packs.md](asset-packs.md)) multiplies
with the dialog's cut.

The room's thresholds are constants (`softRoomQuiet`, `softRoomNoisy`): the mic's noise leaves
them little room to move.
