package keymap

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	Rows = 6
	Cols = 16
)

//go:embed keymap-rz09-0370.json
var embeddedKeymapJSON []byte

type RGB struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

type Matrix [Rows][Cols]RGB

type Key struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Row   int     `json:"row"`
	Col   int     `json:"col"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

type Layout struct {
	Model string   `json:"model"`
	VID   string   `json:"vid"`
	PID   string   `json:"pid"`
	Rows  int      `json:"rows"`
	Cols  int      `json:"cols"`
	Notes []string `json:"notes"`
	Keys  []Key    `json:"keys"`
}

var (
	defaultLayout Layout
	keysByID      map[string]Key
)

func init() {
	if err := json.Unmarshal(embeddedKeymapJSON, &defaultLayout); err != nil {
		panic(fmt.Sprintf("failed to parse embedded keymap: %v", err))
	}
	keysByID = make(map[string]Key, len(defaultLayout.Keys))
	for _, k := range defaultLayout.Keys {
		keysByID[k.ID] = k
	}
}

func Default() Layout {
	return defaultLayout
}

func KeyByID(id string) (Key, bool) {
	k, ok := keysByID[strings.ToLower(strings.TrimSpace(id))]
	return k, ok
}

func ParseHexColor(s string) (RGB, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return RGB{}, fmt.Errorf("invalid hex color %q", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return RGB{}, fmt.Errorf("invalid hex color %q: %w", s, err)
	}
	return RGB{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
	}, nil
}

func FormatHex(c RGB) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// BuildMatrix converts a base hex color plus per-key ID overrides into a 6x16 RGB matrix.
// Only the 78 physically present LED slots are populated; unused slots stay black.
func BuildMatrix(baseHex string, overrides map[string]string) Matrix {
	var m Matrix
	base, err := ParseHexColor(baseHex)
	if err != nil {
		base = RGB{}
	}
	for _, k := range defaultLayout.Keys {
		if k.Row >= 0 && k.Row < Rows && k.Col >= 0 && k.Col < Cols {
			m[k.Row][k.Col] = base
		}
	}
	for id, hex := range overrides {
		k, ok := KeyByID(id)
		if !ok {
			continue
		}
		c, err := ParseHexColor(hex)
		if err != nil {
			continue
		}
		if k.Row >= 0 && k.Row < Rows && k.Col >= 0 && k.Col < Cols {
			m[k.Row][k.Col] = c
		}
	}
	return m
}
