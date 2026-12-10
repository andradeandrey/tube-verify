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

	"github.com/andradeandrey/tube-verify/v4"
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
	// Lacunas: série com amostras faltando. N continua sendo o comprimento da
	// série original; o stream e o índice cobrem só as NValidas amostras
	// válidas, em sequência; a máscara (v4/lacuna.go) diz, sem perda, onde
	// estavam as lacunas. O bound vale só nas válidas. Ausente = série sem
	// lacuna, pacote idêntico ao formato anterior.
	NValidas   int    `json:"n_validas,omitempty"`
	Lacunas    string `json:"lacunas,omitempty"`
	LacunasSHA string `json:"lacunas_sha256,omitempty"`
	// Limiares declarados: para cada θ (crescentes), a decisão "original ≤ θ"
	// é EXATA na reconstrução, por um remendo lateral (v4/limiar.go) que
	// corrige as amostras que trocaram de lado. Ausente = só o bound.
	Limiares    []float64 `json:"limiares,omitempty"`
	Remendo     string    `json:"remendo,omitempty"`
	RemendoSHA  string    `json:"remendo_sha256,omitempty"`
}

func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("manifest inválido: %w", err)
	}
	if m.N <= 0 || m.Keyframe <= 0 || !(m.Bound > 0) {
		return m, fmt.Errorf("manifest inválido: n=%d keyframe=%d bound=%g", m.N, m.Keyframe, m.Bound)
	}
	if m.Lacunas != "" {
		if m.NValidas < 1 || m.NValidas > m.N || m.LacunasSHA == "" {
			return m, fmt.Errorf("manifest inválido: lacunas com n_validas=%d de n=%d, sha %q", m.NValidas, m.N, m.LacunasSHA)
		}
	} else if m.NValidas != 0 || m.LacunasSHA != "" {
		return m, fmt.Errorf("manifest inválido: n_validas/lacunas_sha256 sem arquivo de lacunas")
	}
	if m.Remendo != "" {
		if err := v4.ValidaLimiares(m.Limiares); err != nil || m.RemendoSHA == "" {
			return m, fmt.Errorf("manifest inválido: remendo com limiares %v (%v), sha %q", m.Limiares, err, m.RemendoSHA)
		}
	} else if len(m.Limiares) != 0 || m.RemendoSHA != "" {
		return m, fmt.Errorf("manifest inválido: limiares/remendo_sha256 sem arquivo de remendo")
	}
	return m, nil
}

// TemLimiares: o pacote declara limiares exatos (e traz o remendo).
func (m Manifest) TemLimiares() bool { return m.Remendo != "" }

// TemLacunas: o pacote declara máscara de lacunas.
func (m Manifest) TemLacunas() bool { return m.Lacunas != "" }

// NStream: amostras no stream e no índice (as válidas).
func (m Manifest) NStream() int {
	if m.TemLacunas() {
		return m.NValidas
	}
	return m.N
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
