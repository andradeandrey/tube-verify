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
// Pacote com lacunas precisa da máscara: use VerifyLac.
func Verify(m Manifest, stream, index []byte, orig []float64) Relatorio {
	return VerifyLac(m, stream, index, nil, orig)
}

// mascara: posição original de cada amostra válida (nil = sem lacunas).
func mascara(m Manifest, lac []byte) (valida []bool, pos []int, err error) {
	if !m.TemLacunas() {
		return nil, nil, nil
	}
	if lac == nil {
		return nil, nil, fmt.Errorf("o manifest declara lacunas (%s) e a máscara não veio", m.Lacunas)
	}
	valida, nv, err := v4.DecodeLacunas(lac, m.N)
	if err != nil {
		return nil, nil, err
	}
	if nv != m.NValidas {
		return nil, nil, fmt.Errorf("a máscara tem %d amostras válidas e o manifest diz %d", nv, m.NValidas)
	}
	pos = make([]int, 0, nv)
	for i, ok := range valida {
		if ok {
			pos = append(pos, i)
		}
	}
	return valida, pos, nil
}

// VerifyLac roda as provas de um pacote, com a máscara de lacunas quando o
// manifest a declara (lac == nil se não declara). Com lacunas, a prova do
// bound também confere a máscara contra os originais, que marcam a lacuna
// com NaN: lacuna no pacote onde o original tem valor (amostra jogada fora)
// e valor no pacote onde o original é NaN (amostra inventada) reprovam.
func VerifyLac(m Manifest, stream, index, lac []byte, orig []float64) Relatorio {
	r := Relatorio{OK: true, Amostras: m.N}
	ns := m.NStream()
	if m.Keyframe > 0 {
		r.GOPs = v4.NumBlocks(ns, m.Keyframe)
	}

	// 1. integridade
	ok := SHA256Hex(stream) == m.StreamSHA && SHA256Hex(index) == m.IndexSHA
	det := "SHA-256 do stream e do índice contra o manifest"
	if m.TemLacunas() {
		ok = ok && lac != nil && SHA256Hex(lac) == m.LacunasSHA
		det = "SHA-256 do stream, do índice e da máscara de lacunas contra o manifest"
	}
	r.add("integridade", se(ok), det)

	// 1b. máscara de lacunas
	valida, _, err := mascara(m, lac)
	if m.TemLacunas() {
		if err != nil {
			r.add("lacunas", Falhou, err.Error())
			r.add("índice honesto", Falhou, "sem máscara não há como posicionar as amostras")
			r.add("bound cumprido", Falhou, "sem máscara não há o que conferir")
			return r
		}
		r.add("lacunas", Passou, fmt.Sprintf("máscara decodificada: %d válidas e %d lacunas em %d amostras", m.NValidas, m.N-m.NValidas, m.N))
	}

	// 2. índice honesto
	rebuilt, rec, err := v4.BuildIndex(stream, ns, m.Keyframe, m.Bound)
	if err != nil {
		r.add("índice honesto", Falhou, "o stream não decodifica: "+err.Error())
		r.add("bound cumprido", Falhou, "sem reconstrução não há o que conferir")
		return r
	}
	r.add("índice honesto", se(bytes.Equal(rebuilt.Encode(), index)),
		fmt.Sprintf("%d GOPs reconstruídos da decodificação e comparados byte a byte com o índice embarcado", r.GOPs))

	// 3. bound cumprido (e, com lacunas, a máscara contra os originais)
	bound, folga := m.Promessa()
	switch {
	case orig == nil:
		r.add("bound cumprido", NaoConferido,
			fmt.Sprintf("sem os originais: ε=±%g é afirmação de quem comprimiu", bound))
	case len(orig) != m.N:
		r.add("bound cumprido", Falhou,
			fmt.Sprintf("os originais têm %d amostras e o manifest diz %d", len(orig), m.N))
	default:
		fora, jogadas, inventadas := 0, 0, 0
		j := 0
		for i, v := range orig {
			if valida != nil && !valida[i] {
				if !math.IsNaN(v) {
					jogadas++
				}
				continue
			}
			if valida != nil && math.IsNaN(v) {
				inventadas++
				j++
				continue
			}
			e := math.Abs(v - rec[j])
			j++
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
		if valida != nil {
			det += fmt.Sprintf(", só nas %d válidas", m.NValidas)
		}
		if fora > 0 {
			det += fmt.Sprintf("; %d amostras fora", fora)
		}
		if jogadas > 0 {
			det += fmt.Sprintf("; %d lacunas onde o original tem valor (amostra jogada fora)", jogadas)
		}
		if inventadas > 0 {
			det += fmt.Sprintf("; %d valores onde o original é lacuna (amostra inventada)", inventadas)
		}
		r.add("bound cumprido", se(fora == 0 && jogadas == 0 && inventadas == 0), det)
	}
	return r
}

// Recon reconstrói a série inteira de um pacote sem lacunas.
func Recon(m Manifest, stream []byte) ([]float64, error) { return ReconLac(m, stream, nil) }

// ReconLac reconstrói a série inteira; lacuna volta como NaN, nunca
// interpolada.
func ReconLac(m Manifest, stream, lac []byte) ([]float64, error) {
	valida, _, err := mascara(m, lac)
	if err != nil {
		return nil, err
	}
	rec, err := v4.DecodeChannelSeek(stream, m.NStream(), m.Keyframe, m.Bound, 0)
	if err != nil || valida == nil {
		return rec, err
	}
	out := make([]float64, m.N)
	j := 0
	for i, ok := range valida {
		if ok {
			out[i] = rec[j]
			j++
		} else {
			out[i] = math.NaN()
		}
	}
	return out, nil
}

// ReconFaixa reconstrói só as amostras [de, ate), decodificando apenas os
// GOPs que elas tocam.
func ReconFaixa(m Manifest, stream []byte, de, ate int) ([]float64, error) {
	return ReconFaixaLac(m, stream, nil, de, ate)
}

// ReconFaixaLac: [de, ate) em posições da série ORIGINAL; lacuna volta NaN.
func ReconFaixaLac(m Manifest, stream, lac []byte, de, ate int) ([]float64, error) {
	if de < 0 || ate > m.N || de >= ate {
		return nil, fmt.Errorf("faixa [%d, %d) fora de [0, %d)", de, ate, m.N)
	}
	valida, _, err := mascara(m, lac)
	if err != nil {
		return nil, err
	}
	// faixa nas coordenadas do stream
	sde, sate := de, ate
	if valida != nil {
		sde, sate = 0, 0
		for i := 0; i < ate; i++ {
			if valida[i] {
				if i < de {
					sde++
				}
				sate++
			}
		}
	}
	var srec []float64
	for g := sde / m.Keyframe; g*m.Keyframe < sate; g++ {
		rec, err := v4.DecodeGOPSeek(stream, g, m.Keyframe, m.NStream(), m.Bound, 0)
		if err != nil {
			return nil, err
		}
		lo := max(sde-g*m.Keyframe, 0)
		hi := min(sate-g*m.Keyframe, len(rec))
		srec = append(srec, rec[lo:hi]...)
	}
	if valida == nil {
		return srec, nil
	}
	out := make([]float64, 0, ate-de)
	j := 0
	for i := de; i < ate; i++ {
		if valida[i] {
			out = append(out, srec[j])
			j++
		} else {
			out = append(out, math.NaN())
		}
	}
	return out, nil
}

// Consulta: quais amostras têm o ORIGINAL em (lo, hi)? Resposta em três
// valores, tocando só os GOPs que o índice não exclui. Use ±Inf para limiar.
// A resposta herda a garantia do pacote: confira o pacote antes.
func Consulta(m Manifest, stream, index []byte, lo, hi float64) (v4.QueryResult, error) {
	return ConsultaLac(m, stream, index, nil, lo, hi)
}

// ConsultaLac: idem, com as posições devolvidas na série ORIGINAL. Lacuna
// nunca aparece na resposta: não há valor para estar no intervalo.
func ConsultaLac(m Manifest, stream, index, lac []byte, lo, hi float64) (v4.QueryResult, error) {
	_, pos, err := mascara(m, lac)
	if err != nil {
		return v4.QueryResult{}, err
	}
	ix, err := v4.DecodeIndex(index)
	if err != nil {
		return v4.QueryResult{}, err
	}
	bound, folga := m.Promessa()
	res, err := v4.Query(stream, ix, m.NStream(), m.Keyframe, m.Bound, bound*(1+folga), lo, hi)
	if err != nil || pos == nil {
		return res, err
	}
	for k, i := range res.Definite {
		res.Definite[k] = pos[i]
	}
	for k, i := range res.Possible {
		res.Possible[k] = pos[i]
	}
	return res, nil
}
