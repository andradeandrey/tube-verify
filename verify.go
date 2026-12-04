package tubeverify

import (
	"bytes"
	"fmt"
	"math"

	"github.com/andradeandrey/tube-verify/v4"
)

// Estado de uma prova: três valores, porque "não conferido" não é "passou".
type Estado string

const (
	Passou       Estado = "passou"
	Falhou       Estado = "falhou"
	NaoConferido Estado = "não conferido"
)

type Prova struct {
	Nome    string `json:"nome"`
	Estado  Estado `json:"estado"`
	Detalhe string `json:"detalhe"`
}

type Relatorio struct {
	Provas []Prova `json:"provas"`
	// OK: nenhuma prova falhou. Provas não conferidas não contam como falha,
	// mas aparecem em Provas — quem lê decide se bastam.
	OK bool `json:"ok"`
	// preenchidos quando os originais vieram
	MaxErro  float64 `json:"max_erro,omitempty"`
	ArgMax   int     `json:"arg_max,omitempty"`
	Amostras int     `json:"amostras"`
	GOPs     int     `json:"gops"`
}

func (r *Relatorio) add(nome string, e Estado, detalhe string) {
	r.Provas = append(r.Provas, Prova{nome, e, detalhe})
	if e == Falhou {
		r.OK = false
	}
}

func se(ok bool) Estado {
	if ok {
		return Passou
	}
	return Falhou
}

// Verify roda as três provas. orig == nil pula a terceira (e diz que pulou).
func Verify(m Manifest, stream, index []byte, orig []float64) Relatorio {
	r := Relatorio{OK: true, Amostras: m.N}
	if m.Keyframe > 0 {
		r.GOPs = v4.NumBlocks(m.N, m.Keyframe)
	}

	// 1. integridade
	r.add("integridade", se(SHA256Hex(stream) == m.StreamSHA && SHA256Hex(index) == m.IndexSHA),
		"SHA-256 do stream e do índice contra o manifest")

	// 2. índice honesto
	rebuilt, rec, err := v4.BuildIndex(stream, m.N, m.Keyframe, m.Bound)
	if err != nil {
		r.add("índice honesto", Falhou, "o stream não decodifica: "+err.Error())
		r.add("bound cumprido", Falhou, "sem reconstrução não há o que conferir")
		return r
	}
	r.add("índice honesto", se(bytes.Equal(rebuilt.Encode(), index)),
		fmt.Sprintf("%d GOPs reconstruídos da decodificação e comparados byte a byte com o índice embarcado", r.GOPs))

	// 3. bound cumprido
	bound, folga := m.Promessa()
	switch {
	case orig == nil:
		r.add("bound cumprido", NaoConferido,
			fmt.Sprintf("sem os originais: ε=±%g é afirmação de quem comprimiu", bound))
	case len(orig) != m.N:
		r.add("bound cumprido", Falhou,
			fmt.Sprintf("os originais têm %d amostras e o manifest diz %d", len(orig), m.N))
	default:
		fora := 0
		for i, v := range orig {
			e := math.Abs(v - rec[i])
			if !(e <= bound*(1+folga)) { // NaN conta como violação
				fora++
			}
			if e > r.MaxErro || math.IsNaN(e) {
				r.MaxErro, r.ArgMax = e, i
			}
		}
		det := fmt.Sprintf("max|orig−rec| = %.6g na amostra %d, contra ε=±%g", r.MaxErro, r.ArgMax, bound)
		if folga > 0 {
			det += fmt.Sprintf(" (folga de arredondamento %g)", folga)
		} else {
			det += " sem folga"
		}
		if fora > 0 {
			det += fmt.Sprintf("; %d amostras fora", fora)
		}
		r.add("bound cumprido", se(fora == 0), det)
	}
	return r
}

// Recon reconstrói a série inteira de um pacote.
func Recon(m Manifest, stream []byte) ([]float64, error) {
	return v4.DecodeChannelSeek(stream, m.N, m.Keyframe, m.Bound, 0)
}

// ReconFaixa reconstrói só as amostras [de, ate), decodificando apenas os
// GOPs que elas tocam.
func ReconFaixa(m Manifest, stream []byte, de, ate int) ([]float64, error) {
	if de < 0 || ate > m.N || de >= ate {
		return nil, fmt.Errorf("faixa [%d, %d) fora de [0, %d)", de, ate, m.N)
	}
	var out []float64
	for g := de / m.Keyframe; g*m.Keyframe < ate; g++ {
		rec, err := v4.DecodeGOPSeek(stream, g, m.Keyframe, m.N, m.Bound, 0)
		if err != nil {
			return nil, err
		}
		lo := max(de-g*m.Keyframe, 0)
		hi := min(ate-g*m.Keyframe, len(rec))
		out = append(out, rec[lo:hi]...)
	}
	return out, nil
}

// Consulta: quais amostras têm o ORIGINAL em (lo, hi)? Resposta em três
// valores, tocando só os GOPs que o índice não exclui. Use ±Inf para limiar.
// A resposta herda a garantia do pacote: confira o pacote antes.
func Consulta(m Manifest, stream, index []byte, lo, hi float64) (v4.QueryResult, error) {
	ix, err := v4.DecodeIndex(index)
	if err != nil {
		return v4.QueryResult{}, err
	}
	bound, folga := m.Promessa()
	return v4.Query(stream, ix, m.N, m.Keyframe, m.Bound, bound*(1+folga), lo, hi)
}
