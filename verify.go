package tubeverify

import (
	"bytes"
	"fmt"
	"math"
	"strings"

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

// remendo decodifica o remendo de limiares (nil, nil, nil se o manifest não
// declara limiares) e confere que os limiares são os do manifest.
func remendo(m Manifest, lim []byte) (thetas []float64, trocas [][]bool, err error) {
	if !m.TemLimiares() {
		return nil, nil, nil
	}
	if lim == nil {
		return nil, nil, fmt.Errorf("o manifest declara limiares (%s) e o remendo não veio", m.Remendo)
	}
	thetas, trocas, err = v4.DecodeLimiares(lim, m.NStream())
	if err != nil {
		return nil, nil, err
	}
	if len(thetas) != len(m.Limiares) {
		return nil, nil, fmt.Errorf("o remendo tem %d limiares e o manifest declara %d", len(thetas), len(m.Limiares))
	}
	for i := range thetas {
		if thetas[i] != m.Limiares[i] {
			return nil, nil, fmt.Errorf("limiar %d: remendo %g, manifest %g", i, thetas[i], m.Limiares[i])
		}
	}
	return thetas, trocas, nil
}

// VerifyLac: VerifyLim sem remendo de limiares.
func VerifyLac(m Manifest, stream, index, lac []byte, orig []float64) Relatorio {
	return VerifyLim(m, stream, index, lac, nil, orig)
}

// VerifyLim roda as provas de um pacote, com a máscara de lacunas e o remendo
// de limiares quando o manifest os declara (nil se não declara). Com lacunas,
// a prova do bound também confere a máscara contra os originais, que marcam a
// lacuna com NaN: lacuna no pacote onde o original tem valor (amostra jogada
// fora) e valor no pacote onde o original é NaN (amostra inventada) reprovam.
// Com limiares, o bound é conferido na reconstrução JÁ remendada, e a prova
// "limiares exatos" exige, com os originais, que "≤ θ" dê o mesmo em toda
// amostra válida.
func VerifyLim(m Manifest, stream, index, lac, lim []byte, orig []float64) Relatorio {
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
	if m.TemLimiares() {
		ok = ok && lim != nil && SHA256Hex(lim) == m.RemendoSHA
		det = strings.Replace(det, " contra o manifest", " e do remendo de limiares contra o manifest", 1)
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

	// 2b. remendo de limiares: aplicado antes do bound
	thetas, trocas, err := remendo(m, lim)
	if m.TemLimiares() {
		if err != nil {
			r.add("limiares", Falhou, err.Error())
			r.add("bound cumprido", Falhou, "sem o remendo a reconstrução entregue não existe")
			r.add("limiares exatos", Falhou, "sem o remendo não há o que conferir")
			return r
		}
		rec = append([]float64(nil), rec...)
		v4.AplicaLimiares(rec, thetas, trocas)
		nt := 0
		for _, tr := range trocas {
			for _, t := range tr {
				if t {
					nt++
				}
			}
		}
		r.add("limiares", Passou, fmt.Sprintf("remendo decodificado: limiares %v, %d amostras corrigidas", thetas, nt))
	}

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

	// 4. limiares exatos
	if m.TemLimiares() {
		switch {
		case orig == nil:
			r.add("limiares exatos", NaoConferido,
				fmt.Sprintf("sem os originais: \"≤ θ\" exato para θ em %v é afirmação de quem comprimiu", thetas))
		case len(orig) != m.N:
			r.add("limiares exatos", Falhou, "os originais não têm o tamanho do manifest")
		default:
			difere := make([]int, len(thetas))
			j := 0
			for i, v := range orig {
				if valida != nil && !valida[i] {
					continue
				}
				x := rec[j]
				j++
				if math.IsNaN(v) {
					continue // já reprovado como amostra inventada
				}
				for k, th := range thetas {
					if (v <= th) != (x <= th) {
						difere[k]++
					}
				}
			}
			tot := 0
			det := ""
			for k, th := range thetas {
				tot += difere[k]
				det += fmt.Sprintf("θ=%g: %d amostras de lado trocado; ", th, difere[k])
			}
			r.add("limiares exatos", se(tot == 0), strings.TrimSuffix(det, "; "))
		}
	}
	return r
}

// Recon reconstrói a série inteira de um pacote sem lacunas.
func Recon(m Manifest, stream []byte) ([]float64, error) { return ReconLim(m, stream, nil, nil) }

// ReconLac: ReconLim sem remendo de limiares.
func ReconLac(m Manifest, stream, lac []byte) ([]float64, error) {
	return ReconLim(m, stream, lac, nil)
}

// ReconLim reconstrói a série inteira; lacuna volta como NaN, nunca
// interpolada; com limiares declarados, o remendo é aplicado (e é
// obrigatório: sem ele a reconstrução perderia a garantia de lado).
func ReconLim(m Manifest, stream, lac, lim []byte) ([]float64, error) {
	valida, _, err := mascara(m, lac)
	if err != nil {
		return nil, err
	}
	thetas, trocas, err := remendo(m, lim)
	if err != nil {
		return nil, err
	}
	rec, err := v4.DecodeChannelSeek(stream, m.NStream(), m.Keyframe, m.Bound, 0)
	if err != nil {
		return nil, err
	}
	if thetas != nil {
		v4.AplicaLimiares(rec, thetas, trocas)
	}
	if valida == nil {
		return rec, nil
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
	return ReconFaixaLim(m, stream, nil, nil, de, ate)
}

// ReconFaixaLac: ReconFaixaLim sem remendo de limiares.
func ReconFaixaLac(m Manifest, stream, lac []byte, de, ate int) ([]float64, error) {
	return ReconFaixaLim(m, stream, lac, nil, de, ate)
}

// ReconFaixaLim: [de, ate) em posições da série ORIGINAL; lacuna volta NaN;
// remendo de limiares aplicado quando declarado.
func ReconFaixaLim(m Manifest, stream, lac, lim []byte, de, ate int) ([]float64, error) {
	if de < 0 || ate > m.N || de >= ate {
		return nil, fmt.Errorf("faixa [%d, %d) fora de [0, %d)", de, ate, m.N)
	}
	valida, _, err := mascara(m, lac)
	if err != nil {
		return nil, err
	}
	thetas, trocas, err := remendo(m, lim)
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
	if thetas != nil {
		parte := make([][]bool, len(trocas))
		for k := range trocas {
			parte[k] = trocas[k][sde:sate]
		}
		v4.AplicaLimiares(srec, thetas, parte)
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

// Indicador devolve, por posição da série ORIGINAL, se o original é ≤ θ, EXATO
// (não "dentro do ε"): θ tem de ser um dos limiares declarados no manifest.
// Lacuna dá false (não há valor). A resposta herda a garantia do pacote:
// confira o pacote antes.
func Indicador(m Manifest, stream, lac, lim []byte, theta float64) ([]bool, error) {
	declarado := false
	for _, t := range m.Limiares {
		declarado = declarado || t == theta
	}
	if !declarado {
		return nil, fmt.Errorf("θ=%g não é um limiar declarado no manifest (%v): só há o bound ε, use Consulta", theta, m.Limiares)
	}
	rec, err := ReconLim(m, stream, lac, lim)
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(rec))
	for i, v := range rec {
		out[i] = !math.IsNaN(v) && v <= theta
	}
	return out, nil
}
