package app

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/fsutil"
	"github.com/celebeing/yastationd/yastationd/internal/voiceid"
)

// The voice store (docs/voice-id.md, "One store, two one-way streams"): on the speaker with
// voice_store, the log of every speaker's requests (voiceprint, transcript, verdict) and the album
// that groups them into people. Speakers post events (voiceid.go); the store publishes the named
// people's centroids, retained, for every speaker to classify against. Only the store edits.
//
// Files under <cfw>/voices: log.jsonl (one entry per line, appended; rewritten when entries go)
// and edits.json (the owner's names and pins).

const (
	voicePublishIn = 2 * time.Second
)

type voiceStore struct {
	published bool // this run published the people at least once
	mu        sync.Mutex
	dir       string
	al        *voiceid.Album
	model     string // the voiceprint model of the newest entry
	pub       *time.Timer
}

// storedEntry is a log line: the entry and its voiceprint.
type storedEntry struct {
	voiceid.Entry
	Emb string `json:"emb"`
}

// newVoiceStore loads the store when this speaker keeps the voices (nil otherwise).
func (a *App) newVoiceStore() *voiceStore {
	if a.vid == nil || !a.cfg().VoiceStore {
		return nil
	}
	st := &voiceStore{dir: a.cfwFile("voices"), al: voiceid.NewAlbum()}
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		a.log.Warn("voice store: off", "err", err)
		return nil
	}
	if b, err := os.ReadFile(filepath.Join(st.dir, "edits.json")); err == nil {
		var e voiceid.Edits
		if json.Unmarshal(b, &e) == nil {
			if e.Names != nil {
				st.al.Edits.Names = e.Names
			}
			if e.Pins != nil {
				st.al.Edits.Pins = e.Pins
			}
			if e.Places != nil {
				st.al.Edits.Places = e.Places
			}
			if e.Home != nil {
				st.al.Edits.Home = e.Home
			} else { // edits from before the household mark: a name made one
				for id := range st.al.Edits.Names {
					st.al.Edits.Home[id] = true
				}
			}
		}
	}
	if f, err := os.Open(filepath.Join(st.dir, "log.jsonl")); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var se storedEntry
			if json.Unmarshal(sc.Bytes(), &se) != nil || se.ID == "" {
				continue
			}
			e := se.Entry
			e.Emb = unpackEmb(se.Emb)
			st.al.Entries = append(st.al.Entries, &e)
			if e.Model != "" {
				st.model = e.Model
			}
		}
		f.Close()
	}
	st.al.Regroup()
	a.log.Info("voice store: on", "entries", len(st.al.Entries), "people", len(st.al.People()))
	return st
}

// onVoiceEvent files a speaker's event.
func (a *App) onVoiceEvent(payload []byte) {
	st := a.vstore
	var ev voiceEvent
	if json.Unmarshal(payload, &ev) != nil || ev.ID == "" {
		return
	}
	e := &voiceid.Entry{ID: ev.ID, At: ev.At, Speaker: ev.Speaker, Src: ev.Src, Transcript: ev.Transcript,
		Ignored: ev.Ignored, Secs: ev.Verdict.Secs, Female: ev.Verdict.Female, Age: ev.Verdict.Age,
		Model: ev.Verdict.Model, Score: ev.Verdict.Score, Verdict: ev.Verdict.State, Emb: unpackEmb(ev.Emb)}
	if e.Verdict == voiceid.Known {
		e.Verdict = ev.Verdict.Name
	}
	if x := ev.Early; x != nil {
		e.Early, e.EarlyScore, e.EarlySecs = x.State, x.Score, x.Secs
		if x.State == voiceid.Known {
			e.Early = x.Name
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.model != "" && e.Model != "" && e.Model != st.model {
		a.log.Warn("voice store: an event from another voiceprint model, not filed", "speaker", e.Speaker, "model", e.Model)
		return
	}
	if !st.al.Add(e) {
		return
	}
	if e.Model != "" {
		st.model = e.Model
	}
	if st.al.Trim() {
		st.writeEdits(a) // first: a pin of an entry that is gone does no harm, an entry that lost its pin does
		st.writeLog(a)
		a.log.Info("voice store: trimmed", "entries", len(st.al.Entries))
	} else {
		st.appendLog(a, e)
	}
	a.voicePublishSoon()
}

func entryLine(e *voiceid.Entry) []byte {
	b, _ := json.Marshal(storedEntry{Entry: *e, Emb: packEmb(e.Emb)})
	return append(b, '\n')
}

func (st *voiceStore) appendLog(a *App, e *voiceid.Entry) {
	f, err := os.OpenFile(filepath.Join(st.dir, "log.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		a.log.Warn("voice store: log", "err", err)
		return
	}
	f.Write(entryLine(e))
	f.Close()
}

// writeLog rewrites the log from the album (entries gone).
func (st *voiceStore) writeLog(a *App) {
	var b []byte
	for _, e := range st.al.Entries {
		b = append(b, entryLine(e)...)
	}
	if err := fsutil.WriteAtomic(filepath.Join(st.dir, "log.jsonl"), b, 0o600); err != nil {
		a.log.Warn("voice store: log", "err", err)
	}
}

func (st *voiceStore) writeEdits(a *App) {
	b, _ := json.MarshalIndent(st.al.Edits, "", " ")
	if err := fsutil.WriteAtomic(filepath.Join(st.dir, "edits.json"), b, 0o600); err != nil {
		a.log.Warn("voice store: edits", "err", err)
	}
}

// voicePublishSoon publishes the people after a short quiet spell (events come in bursts).
func (a *App) voicePublishSoon() {
	st := a.vstore
	if st.pub != nil {
		st.pub.Stop()
	}
	st.pub = time.AfterFunc(voicePublishIn, a.voicePublishAny)
}

// voiceAnnounce tells the speakers this one keeps the voices, and what it has of them.
func (a *App) voiceAnnounce() {
	if a.mqtt != nil {
		a.mqtt.Publish(a.topics.VoiceStore(), a.cfg().DeviceID)
	}
	a.voicePublishAny()
}

// voicePublishAny publishes the people unless there are none and never were here: a store that
// starts with an empty album (a new speaker, a config restored without <cfw>/voices/) must not
// clear the household every speaker holds. Forgetting people goes through voicePublish itself.
func (a *App) voicePublishAny() {
	st := a.vstore
	st.mu.Lock()
	none := len(st.al.People()) == 0 && !st.published
	st.mu.Unlock()
	if !none {
		a.voicePublish()
	}
}

// voicePublish sends the named people's centroids to every speaker (retained).
func (a *App) voicePublish() {
	st := a.vstore
	st.mu.Lock()
	msg := map[string]any{"model": st.model, "store": a.cfg().DeviceID, "people": st.al.People()}
	st.published = true
	st.mu.Unlock()
	if msg["people"] == nil {
		msg["people"] = []voiceid.Person{}
	}
	b, _ := json.Marshal(msg)
	if a.mqtt != nil {
		a.mqtt.Publish(a.topics.VoicePeople(), string(b))
	}
	a.onVoicePeople(b) // this speaker too, broker or not
}
