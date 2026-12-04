// Package vectors carrega os vetores que congelam o formato v4: para cada
// série, o stream esperado (hex) e a reconstrução esperada, float a float.
// Qualquer implementação do formato — Go, JS, WASM, o codificador privado —
// tem de reproduzi-los exatamente.
package vectors

import (
	_ "embed"
	"encoding/hex"
	"encoding/json"
)

//go:embed vectors.json
var raw []byte

type Case struct {
	Name     string    `json:"name"`
	Bound    float64   `json:"bound"`
	Keyframe int       `json:"keyframe"`
	Data     []float64 `json:"data"`

	V4            string    `json:"v4"` // canal batch
	V4Decoded     []float64 `json:"v4decoded"`
	V4Seek        string    `json:"v4seek"` // blocos por GOP de Keyframe amostras
	V4SeekDec     []float64 `json:"v4seekdec"`
	V4Alta        string    `json:"v4alta"` // batch, o menor entre com e sem ordem alta
	V4AltaDec     []float64 `json:"v4altadec"`
	V4SeekAlta    string    `json:"v4seekalta"`
	V4SeekAltaDec []float64 `json:"v4seekaltadec"`
	// bound conferido pela letra: V4GarBound é o bound que vai ao decoder
	V4Gar      string    `json:"v4gar"`
	V4GarBound float64   `json:"v4garbound"`
	V4GarDec   []float64 `json:"v4gardec"`
	// série feita para passar do bound por arredondamento de float no codec
	// sem conferência; ali só V4Gar promete o bound pela letra
	ForaDaFolga bool `json:"foradafolga,omitempty"`
}

func Load() []Case {
	var f struct {
		Cases []Case `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		panic(err)
	}
	return f.Cases
}

func Hex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}
