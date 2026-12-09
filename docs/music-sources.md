# Music sources: Music Assistant and a phone over Bluetooth, side by side

Status (2026-11-04): built. Two things besides the assistant play music through a speaker: Music
Assistant's player ([music-sendspin.md](music-sendspin.md)) and, on Station 3 and Mini 3 Pro, a phone
over Bluetooth ([bluetooth.md](bluetooth.md)). Each is a *source* (`internal/app/media.go`), and the
rest of the daemon deals with sources, not with either one:

| | Music Assistant | Bluetooth |
|---|---|---|
| Plays when | its stream is up and the track is not paused | the phone's player (AVRCP) says `playing` |
| Ducks through | `duck` to `sendspin-host` (ramps in its sink) | the board's Bluetooth softvol, down at once, back over ~1 s |
| Pause from the speaker | no (the Sendspin player has no pause) | yes (AVRCP `Pause`) |
| Track title, pause/resume animations | from `META` | from AVRCP's track and status |
| Spectrum under the clock, ambilight music effects | from `LEVELS` | no (the audio does not pass through the daemon; [wishlist.md](wishlist.md)) |

What asks "does music play" asks the sources: a video does not start over music (and stops when music
starts), the volume keys' tick stays quiet over music, the acoustic measurement refuses to start.

## Ducking

One loop (every 100 ms) sets every source's level. While the assistant is busy (a voice session, a
reply, our own playback, a ringing timer, an intercom call) and 1.5 s after, every source is at
`music_duck_db` (default −26 dB). The wake word ducks at once, for 2 s on its own: before
arbitration, voice ID or HA get the speaker's own music, and until the session holds the duck.
Only the sources' own levels move, never the master, so `volume_max` caps them all.

## Two volumes: `volume_split`

Configuration → Sound → "Separate music volume" (off by default; a restart key, it adds an HA
entity). On, the speaker has two volumes, as a phone does: the speaker's (Master: replies,
announcements, the speaker's sounds) and music's own, so in the living room the answers can be loud
and the music in the background (`internal/app/musicvolume.go`).

- **Music's volume is a share of the speaker's**, never louder: a gain under Master, the square of
  its percentage (as the Sendspin player's own volume), applied in the loop above together with the
  duck. 100 % = music as loud as the voice, which is the one volume of before.
- **The keys and the ring move the volume in focus:** music's while music plays and the assistant
  is quiet, the speaker's otherwise (a reply over the music, or no music). The display shows the
  level being moved; over music there is no tick and no edge sound.
- **HA:** `number.<speaker>_music_volume` (`yastation/<id>/music_volume/set`, 0..100) beside
  `volume`; the web app's speaker card shows a Voice and a Music slider. Persisted (`music_level`
  in the state file).
- **Linked sliders follow music:** with `sendspin_volume = linked` the player volume in Music
  Assistant is music's volume (not the speaker's), and with `bluetooth_volume = linked` the phone's
  slider is. In the separate modes their own volume stays one more level under it.
- **A quiet answer to a quiet voice** ([soft-reply.md](soft-reply.md)) turns the dialog's own
  audio down under Master and leaves Master, and so the music, alone.
- **Later, a voice volume that also goes up** (in a noisy room) would move Master; it must then
  move music's gain the other way so music stays where the owner put it. The gain is computed in
  one place (`musicGain`) for that.

## Two at once: `music_overlap`

Configuration → Music → Music sources (with `music_duck_db`).

- `newest` (the default): the source that started last plays. The other is paused once (a phone) or,
  where it can't be (Music Assistant), muted until the newest stops, and then it comes back by itself.
  A phone paused this way stays paused: press play on it.
- `mix`: both play together, each ducked under the assistant.

## Adding a source

A source implements `mediaSource` (`name`, `playing`, `setDuck`, `pause`) and is registered with
`a.media.add` before the loop starts (`App.Run`). Its track and pauses go to the display through
`showMusicTitle` and `musicMoment` (`media_pause` / `media_resume`), like the two above.
