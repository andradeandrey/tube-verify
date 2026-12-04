// Package tubeverify é o verificador aberto de pacotes TUBE.
//
// Um PACOTE são três arquivos: o stream v4 seek, o índice min/max por GOP e o
// manifest (n, bound, keyframe e o SHA-256 dos dois). Quem recebe o pacote
// confere, sozinho e só com este código:
//
//  1. INTEGRIDADE — os SHA-256 do manifest batem com os arquivos;
//  2. ÍNDICE HONESTO — o índice é reconstruído da DECODIFICAÇÃO e comparado
//     byte a byte com o embarcado: toda exclusão que uma consulta fizer pelo
//     índice está coberta pela reconstrução real;
//  3. BOUND CUMPRIDO — com os originais em mãos, |orig − rec| ≤ ε em TODA
//     amostra.
//
// (1) e (2) auditam um arquivo frio. (3) exige os originais: sem eles, o bound
// é uma afirmação de quem comprimiu, e o RECIBO (recibo.go) diz quem afirmou,
// quando, e que a afirmação não foi trocada depois.
package tubeverify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type Manifest struct {
	Name string `json:"name"`
	N    int    `json:"n"`
	// Bound é o que o decodificador usa.
	Bound float64 `json:"bound"`
	// BoundPrometido só aparece quando o codificador encolheu o bound do
	// decodificador para cumprir pela letra o bound pedido: a promessa do
	// pacote é BoundPrometido, sem folga nenhuma.
	BoundPrometido float64 `json:"bound_prometido,omitempty"`
	Keyframe       int     `json:"keyframe"`
	Stream         string  `json:"stream"`
	Index          string  `json:"index"`
	StreamSHA      string  `json:"stream_sha256"`
	IndexSHA       string  `json:"index_sha256"`
}

func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("manifest inválido: %w", err)
	}
	if m.N <= 0 || m.Keyframe <= 0 || !(m.Bound > 0) {
		return m, fmt.Errorf("manifest inválido: n=%d keyframe=%d bound=%g", m.N, m.Keyframe, m.Bound)
	}
	return m, nil
}

// Promessa é o bound que o pacote promete e a folga relativa com que ele é
// conferido: 0 quando o codificador conferiu pela letra, 1e-9 no pacote
// antigo (arredondamento de float no meio passo exato).
func (m Manifest) Promessa() (bound, folga float64) {
	if m.BoundPrometido > 0 {
		return m.BoundPrometido, 0
	}
	return m.Bound, 1e-9
}

func SHA256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
