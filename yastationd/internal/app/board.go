package app

import (
	"cmp"
	"strconv"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
)

// boardKey is a config key that stands for a value of the board profile: the profile's value is
// what the settings page shows as the key's default ("the board's"), and a key set in the config
// replaces it.
type boardKey struct {
	key string
	// value is the board's own value, as the settings page shows it.
	value func(p *board.Profile) []string
	// apply puts the config's value into the profile at start (resolveBoard), for a key that is
	// set; nil for a key read where it is used, against the profile (the three zeroIsBoard keys,
	// the brightness curve).
	apply func(p *board.Profile, c *config.Config)
	// zeroIsBoard: the key's 0 means "the board's value".
	zeroIsBoard bool
}

func oneValue(s string) []string { return []string{s} }
func numValue(n int) []string    { return oneValue(strconv.Itoa(n)) }

// boardKeys: every such key, once. A new one is a row here (and its overrideV in the registry).
var boardKeys = []boardKey{
	{key: "aplay_device", value: func(p *board.Profile) []string { return oneValue(p.Audio.Playback) },
		apply: func(p *board.Profile, c *config.Config) { p.Audio.Playback = c.AplayDevice }},
	{key: "amixer_card", value: func(p *board.Profile) []string { return oneValue(p.Audio.Card) },
		apply: func(p *board.Profile, c *config.Config) { p.Audio.Card = c.AmixerCard }},
	{key: "unmute", value: func(p *board.Profile) []string { return append([]string{}, p.Audio.Unmute...) },
		apply: func(p *board.Profile, c *config.Config) { p.Audio.Unmute = c.Unmute }},
	{key: "mic_pdm_gain", value: func(p *board.Profile) []string { return numValue(p.Audio.MicGainValue) },
		apply: func(p *board.Profile, c *config.Config) { p.Audio.MicGainValue = c.MicPDMGain }},
	{key: "mic_device", value: func(p *board.Profile) []string { return oneValue(p.Mic.Device) },
		apply: func(p *board.Profile, c *config.Config) { p.Mic.Device = c.MicDevice }},
	{key: "mic_channels", value: func(p *board.Profile) []string { return numValue(p.Mic.Channels) },
		apply: func(p *board.Profile, c *config.Config) { p.Mic.Channels = c.MicChannels }},
	{key: "mic_rate", value: func(p *board.Profile) []string { return numValue(p.Mic.Rate) },
		apply: func(p *board.Profile, c *config.Config) { p.Mic.Rate = c.MicRate }},
	{key: "mic_channel", value: func(p *board.Profile) []string { return numValue(p.Mic.Voice) },
		apply: func(p *board.Profile, c *config.Config) { p.Mic.Voice = c.MicChannel }},
	{key: "wake_model", value: func(p *board.Profile) []string { return oneValue(p.Wake.Model) },
		apply: func(p *board.Profile, c *config.Config) { p.Wake.Model = c.WakeModel }},
	{key: "command_model", value: func(p *board.Profile) []string { return oneValue(p.Wake.CommandModel) },
		apply: func(p *board.Profile, c *config.Config) { p.Wake.CommandModel = c.CommandModel }},
	{key: "spotter_libs", value: func(p *board.Profile) []string { return oneValue(p.Wake.Libs) },
		apply: func(p *board.Profile, c *config.Config) { p.Wake.Libs = c.SpotterLibs }},
	{key: "mic_spl_offset", zeroIsBoard: true,
		value: func(p *board.Profile) []string { return oneValue(strconv.FormatFloat(p.Mic.SPLOffset, 'f', -1, 64)) }},
	{key: "auto_brightness_curve",
		value: func(p *board.Profile) []string {
			return oneValue(config.CurveString(brightnessCurve(config.Default(), *p)))
		}},
	{key: "auto_brightness_min", zeroIsBoard: true,
		value: func(p *board.Profile) []string { return numValue(max(p.Matrix.MinBrightness, 1)) }},
	{key: "preroll_ms", zeroIsBoard: true,
		value: func(p *board.Profile) []string { return numValue(cmp.Or(p.Wake.PrerollMs, defaultPrerollMs)) }},
}

// zeroIsBoard: keys whose 0 means "the board's value".
var zeroIsBoard = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range boardKeys {
		if k.zeroIsBoard {
			m[k.key] = true
		}
	}
	return m
}()

// resolveBoard loads the board profile (built-in, detected or named, plus the override file)
// and applies the hardware keys that are explicitly set in the daemon config on top.
func resolveBoard(cfg config.Config) (board.Profile, error) {
	p, err := board.Load(cfg.SysRoot, cfg.Board, cfg.BoardFile)
	if err != nil {
		return p, err
	}
	for _, k := range boardKeys {
		if k.apply != nil && cfg.Has(k.key) {
			k.apply(&p, &cfg)
		}
	}
	return p, p.Validate()
}

// boardValues are the board profile's own values of the board keys, for the settings page (nil
// when the profile cannot be read).
func (a *App) boardValues() map[string][]string {
	c := a.cfg()
	p, err := board.Load(c.SysRoot, a.prof.Name, c.BoardFile)
	if err != nil {
		return nil
	}
	out := map[string][]string{}
	for _, k := range boardKeys {
		out[k.key] = k.value(&p)
	}
	return out
}
