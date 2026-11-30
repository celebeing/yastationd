package wyoming

// The events a satellite sends, built in one place: the field names and the values Home
// Assistant expects are the protocol, not the caller's business.

// AudioFormat is the format of PCM audio: sample rate, bytes per sample, channels.
type AudioFormat struct{ Rate, Width, Channels int }

// AudioFormat reads an audio-start or audio-chunk event's format; a field the sender left out
// is def's.
func (ev Event) AudioFormat(def AudioFormat) AudioFormat {
	return AudioFormat{ev.Int("rate", def.Rate), ev.Int("width", def.Width), ev.Int("channels", def.Channels)}
}

// Detection tells which wake word started the run that follows.
func Detection(name string) Event {
	return Event{Type: TypeDetection, Data: map[string]any{"name": name}}
}

// RunPipeline asks for a pipeline run from one stage to another ("asr" to "tts": speech to a
// spoken reply), once (no restart at its end).
func RunPipeline(start, end string) Event {
	return Event{Type: TypeRunPipeline, Data: map[string]any{
		"start_stage": start, "end_stage": end, "restart_on_end": false,
	}}
}

// AudioStart opens a stream of audio in format f.
func AudioStart(f AudioFormat) Event {
	return Event{Type: TypeAudioStart, Data: map[string]any{
		"rate": f.Rate, "width": f.Width, "channels": f.Channels, "timestamp": 0,
	}}
}

// AudioChunk is pcm, in format f, timestampMs into the stream.
func AudioChunk(f AudioFormat, timestampMs int64, pcm []byte) Event {
	return Event{Type: TypeAudioChunk, Data: map[string]any{
		"rate": f.Rate, "width": f.Width, "channels": f.Channels, "timestamp": timestampMs,
	}, Payload: pcm}
}

// Pong answers ping, with its text when it has one.
func Pong(ping Event) Event {
	pong := Event{Type: TypePong}
	if t := ping.String("text"); t != "" {
		pong.Data = map[string]any{"text": t}
	}
	return pong
}
