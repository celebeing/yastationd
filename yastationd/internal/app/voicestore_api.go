package app

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/celebeing/yastationd/yastationd/internal/voiceid"
)

// The voices over the web API (/api/voices): the album, the log, the threshold's preview.

// readJSON decodes a small request body into v, answering 400 itself when it can't.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	return true
}

// --- the Voices tab's API ---

type voiceEntryView struct {
	*voiceid.Entry
	Group string `json:"group"`
	Pin   bool   `json:"pinned,omitempty"`
}

// apiVoices: GET /api/voices (the groups, or where the store is), /api/voices/log, /api/voices/preview;
// POST /api/voices/groups/<id> {name?, household?}, /api/voices/merge {from, into}, /api/voices/entries/<id> {group};
// DELETE /api/voices/groups/<id> (forget a person), /api/voices (forget everything).
func (a *App) apiVoices(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/voices"), "/")
	st := a.vstore
	if st == nil {
		if r.Method != http.MethodGet || rest != "" {
			writeErr(w, http.StatusNotFound, "the voices are kept on another speaker")
			return
		}
		writeJSON(w, http.StatusOK, a.voiceStatus())
		return
	}
	switch {
	case rest == "" && r.Method == http.MethodGet:
		st.mu.Lock()
		out := a.voiceStatus()
		out["groups"] = st.al.Groups()
		out["entries"] = len(st.al.Entries)
		st.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
	case rest == "" && r.Method == http.MethodDelete:
		st.mu.Lock()
		st.al = voiceid.NewAlbum()
		st.writeLog(a)
		st.writeEdits(a)
		st.mu.Unlock()
		a.log.Info("voice store: everything forgotten")
		a.voicePublish()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case rest == "log" && r.Method == http.MethodGet:
		a.apiVoiceLog(w, r)
	case rest == "preview" && r.Method == http.MethodGet:
		a.apiVoicePreview(w, r)
	case rest == "merge" && r.Method == http.MethodPost:
		var req struct{ From, Into string }
		if !readJSON(w, r, &req) {
			return
		}
		a.voiceEdit(w, func(al *voiceid.Album) error { return al.Merge(req.From, req.Into) })
	case strings.HasPrefix(rest, "groups/"):
		id := strings.TrimPrefix(rest, "groups/")
		switch r.Method {
		case http.MethodPost: // {name}, {household} and/or {places}
			var req struct {
				Name      *string
				Household *bool
				Places    *[]string
			}
			if !readJSON(w, r, &req) {
				return
			}
			a.voiceEdit(w, func(al *voiceid.Album) error {
				if req.Name != nil {
					if err := al.Rename(id, strings.TrimSpace(*req.Name)); err != nil {
						return err
					}
				}
				if req.Household != nil {
					if err := al.SetHousehold(id, *req.Household); err != nil {
						return err
					}
				}
				if req.Places != nil {
					return al.SetPlaces(id, *req.Places)
				}
				return nil
			})
		case http.MethodDelete:
			st.mu.Lock()
			n := st.al.Forget(id)
			st.writeLog(a)
			st.writeEdits(a)
			st.mu.Unlock()
			a.log.Info("voice store: a voice forgotten", "group", id, "entries", n)
			a.voicePublish()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "forgotten": n})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "POST or DELETE")
		}
	case strings.HasPrefix(rest, "entries/") && r.Method == http.MethodPost:
		id := strings.TrimPrefix(rest, "entries/")
		var req struct{ Group string }
		if !readJSON(w, r, &req) {
			return
		}
		a.voiceEdit(w, func(al *voiceid.Album) error { _, err := al.Move(id, req.Group); return err })
	default:
		writeErr(w, http.StatusNotFound, "no such voices call")
	}
}

// voiceStatus: what every speaker can say about voice ID.
func (a *App) voiceStatus() map[string]any {
	out := map[string]any{"on": a.vid != nil, "store": a.vstore != nil, "threshold": a.cfg().GuestThreshold}
	if a.vid != nil {
		out["model"] = a.vid.host.Tag()
		out["people"] = len(a.vid.household())
		out["ignore_guests"] = a.store.get().VoiceIgnoreGuests
		a.vid.mu.Lock()
		out["store_id"] = a.vid.storeID
		a.vid.mu.Unlock()
	}
	return out
}

// voiceEdit applies an owner's edit, saves it and republishes the people.
func (a *App) voiceEdit(w http.ResponseWriter, fn func(*voiceid.Album) error) {
	st := a.vstore
	st.mu.Lock()
	err := fn(st.al)
	if err == nil {
		st.writeEdits(a)
	}
	st.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.voicePublish()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiVoiceLog: the newest entries first (?group= one group's, ?limit= how many, default 100,
// ?before= an entry's id: the page after that entry; none if it has gone since).
func (a *App) apiVoiceLog(w http.ResponseWriter, r *http.Request) {
	st := a.vstore
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	group, before := r.URL.Query().Get("group"), r.URL.Query().Get("before")
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []voiceEntryView{}
	i := len(st.al.Entries) - 1
	if before != "" {
		for i >= 0 && st.al.Entries[i].ID != before {
			i--
		}
		i--
	}
	for ; i >= 0 && len(out) < limit; i-- {
		e := st.al.Entries[i]
		g := st.al.GroupOf(e.ID)
		if group != "" && g != group {
			continue
		}
		_, pin := st.al.Edits.Pins[e.ID]
		out = append(out, voiceEntryView{Entry: e, Group: g, Pin: pin})
	}
	writeJSON(w, http.StatusOK, out)
}

// apiVoicePreview: what a threshold (?threshold=, default the current one) would have done to the
// last requests of real speech: each one's score against the named people, and which would have
// been taken for a guest.
func (a *App) apiVoicePreview(w http.ResponseWriter, r *http.Request) {
	st := a.vstore
	th, err := strconv.ParseFloat(r.URL.Query().Get("threshold"), 64)
	if err != nil {
		th = a.cfg().GuestThreshold
	}
	type row struct {
		ID         string  `json:"id"`
		At         int64   `json:"at"`
		Speaker    string  `json:"speaker"`
		Transcript string  `json:"transcript,omitempty"`
		Group      string  `json:"group"`
		Score      float64 `json:"score"`
		Closest    string  `json:"closest,omitempty"`
		State      string  `json:"state"`
		Name       string  `json:"name,omitempty"`
	}
	st.mu.Lock()
	people := st.al.People()
	rows := []row{}
	for i := len(st.al.Entries) - 1; i >= 0 && len(rows) < 100; i-- {
		e := st.al.Entries[i]
		g := st.al.GroupOf(e.ID)
		if g == voiceid.Noise || len(e.Emb) == 0 {
			continue
		}
		v := voiceid.Match(e.Emb, people, th, a.cfg().GuestMargin)
		rows = append(rows, row{ID: e.ID, At: e.At, Speaker: e.Speaker, Transcript: e.Transcript, Group: g,
			Score: v.Score, Closest: v.Closest, State: v.State, Name: v.Name})
	}
	st.mu.Unlock()
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].At > rows[j].At })
	guests := 0
	for _, r := range rows {
		if r.State == voiceid.Guest {
			guests++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"threshold": th, "people": len(people), "rows": rows, "guests": guests})
}
