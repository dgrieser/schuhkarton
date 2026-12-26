// Package video defines the encoding controls shared by settings and FFmpeg.
package video

import (
	"fmt"
	"slices"
)

// Profile describes an MP4. Zero values keep the platform defaults.
// Edge is a maximum, never a request to upscale.
type Profile struct {
	Codec string `yaml:"codec" json:"codec"`
	Edge  int    `yaml:"edge" json:"edge"`
	CRF   int    `yaml:"crf" json:"crf"`
	Speed string `yaml:"speed" json:"speed"`
	Kbps  int    `yaml:"kbps" json:"kbps"`
}

// Presets is the fixed MP4 allowlist shared by setup and the player.
// Adaptive uses an HLS bundle, custom uses the administrator's profile.
var Presets = map[string]Profile{
	"auto":  {},
	"saver": {Codec: "h264", Edge: 640, CRF: 29, Speed: "ultrafast", Kbps: 650},
	"wifi":  {Codec: "h264", Edge: 960, CRF: 26, Speed: "ultrafast", Kbps: 1600},
	"hd":    {Codec: "h264", Edge: 1280, CRF: 23, Speed: "veryfast", Kbps: 3200},
}

var Speeds = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium"}

func (p Profile) Validate() error {
	switch {
	case p.Codec != "" && p.Codec != "h264" && p.Codec != "hevc":
		return fmt.Errorf("codec: h264 / hevc")
	case p.Edge != 0 && (p.Edge < 320 || p.Edge > 4096 || p.Edge%2 != 0):
		return fmt.Errorf("edge: 0 / 320–4096 (2 px)")
	case p.CRF != 0 && (p.CRF < 14 || p.CRF > 35):
		return fmt.Errorf("crf: 0 / 14–35")
	case p.Speed != "" && !slices.Contains(Speeds, p.Speed):
		return fmt.Errorf("speed: %v", Speeds)
	case p.Kbps != 0 && (p.Kbps < 250 || p.Kbps > 50000):
		return fmt.Errorf("kbps: 0 / 250–50000")
	}
	return nil
}

// Resolve fills in only omitted controls. Imports retain source resolution.
func (p Profile) Resolve(playback, pi bool) Profile {
	if p.Codec == "" {
		p.Codec = "h264"
	}
	if playback && p.Edge == 0 {
		p.Edge = 1920
		if pi {
			p.Edge = 960
		}
	}
	if p.Speed == "" {
		p.Speed = "veryfast"
		if playback && pi {
			p.Speed = "ultrafast"
		}
	}
	if p.CRF == 0 {
		p.CRF = 23
		if playback && pi {
			p.CRF = 26
		}
	}
	return p
}
