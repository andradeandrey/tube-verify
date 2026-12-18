package v4

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// MaxSamples limita n: acima disso a reconstrução não cabe em memória de
// verificador nenhum e um manifest forjado viraria negação de serviço.
// É 2³¹−1 e não 2³¹ para caber em int de 32 bits (microcontrolador, TinyGo
// em wasm): com 1<<31 o pacote nem compila nesses alvos.
const MaxSamples = 1<<31 - 1

func checkParams(n int, bound, period float64) error {
	if n < 0 || n > MaxSamples {
		return fmt.Errorf("%w: n=%d fora de [0, %d]", ErrCorrupt, n, MaxSamples)
	}
	if !(bound > 0) || math.IsInf(bound, 0) {
		return fmt.Errorf("%w: bound=%g (precisa ser finito e > 0)", ErrCorrupt, bound)
	}
	if !(period >= 0) || math.IsInf(period, 0) {
		return fmt.Errorf("%w: período=%g", ErrCorrupt, period)
	}
	return nil
}

// consumiuTudo: um stream íntegro é lido até o último byte, nem um a mais nem
// um a menos — o decodificador puxa 4 bytes no início e um por normalização,
// exatamente o que o codificador escreveu.
func (d *RCDecoder) consumiuTudo() bool { return !d.bad && d.alem == 0 && d.pos == len(d.in) }

func guarda(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("%w (%v)", ErrCorrupt, r)
	}
}

// capInicial evita alocar n amostras só porque o manifest disse n.
func capInicial(n int) int { return min(n, 1<<16) }

// DecodeChannel decodifica um canal v4 batch (sem seek).
func DecodeChannel(data []byte, n int, bound, period float64) (rec []float64, err error) {
	defer guarda(&err)
	if err := checkParams(n, bound, period); err != nil {
		return nil, err
	}
	if len(data) < 1 || int(data[0]&0x3F) >= len(SegLens) {
		return nil, fmt.Errorf("%w: cabeçalho do canal", ErrCorrupt)
	}
	step := 2 * bound
	seglen := SegLens[data[0]&0x3F]
	ms := NewModels(data[0]&0x80 != 0)
	if data[0]&AltaBit != 0 {
		ms.EnableAlta()
	}
	dec := NewRCDecoder(data[1:])
	rec = make([]float64, 0, capInicial(n))
	for s := 0; s < n; s += seglen {
		if rec, err = decodeSegment(ms, dec, rec, s, min(s+seglen, n), step, period, true); err != nil {
			return nil, err
		}
	}
	if !dec.consumiuTudo() {
		return nil, fmt.Errorf("%w: sobram ou faltam bytes no fim do canal", ErrCorrupt)
	}
	return rec, nil
}

// blocos percorre os GOPs de um stream v4 seek: [hdr 1 B] + por GOP
// uvarint(len) + bloco.
type blocos struct {
	data []byte
	off  int
}

func abreSeek(data []byte, n, keyframe int, bound, period float64) (*blocos, error) {
	if err := checkParams(n, bound, period); err != nil {
		return nil, err
	}
	if keyframe < 1 {
		return nil, fmt.Errorf("%w: keyframe=%d", ErrCorrupt, keyframe)
	}
	if len(data) < 1 || data[0]&0x3F != 0 {
		return nil, fmt.Errorf("%w: cabeçalho do stream seek", ErrCorrupt)
	}
	return &blocos{data: data, off: 1}, nil
}

func (b *blocos) prox() ([]byte, error) {
	l, m := binary.Uvarint(b.data[b.off:])
	if m <= 0 || l > uint64(len(b.data)-b.off-m) {
		return nil, fmt.Errorf("%w: prefixo de tamanho de bloco no byte %d", ErrCorrupt, b.off)
	}
	b.off += m
	blk := b.data[b.off : b.off+int(l)]
	b.off += int(l)
	return blk, nil
}

func decodeBloco(blk []byte, bn int, step float64, hdr byte, period float64) ([]float64, error) {
	useBin := hdr&0x80 != 0
	ms := NewModels(useBin)
	if hdr&AltaBit != 0 {
		ms = NewModelsSeekAlta(useBin)
		period = 0
	}
	dec := NewRCDecoder(blk)
	rec, err := decodeSegment(ms, dec, make([]float64, 0, capInicial(bn)), 0, bn, step, period, true)
	if err != nil {
		return nil, err
	}
	if !dec.consumiuTudo() {
		return nil, fmt.Errorf("%w: bloco com bytes sobrando ou faltando", ErrCorrupt)
	}
	return rec, nil
}

// NumBlocks é o número de GOPs de um canal de n amostras.
func NumBlocks(n, keyframe int) int { return (n + keyframe - 1) / keyframe }

// DecodeChannelSeek decodifica um canal v4 seek inteiro. Exige que o stream
// termine exatamente no último bloco.
func DecodeChannelSeek(data []byte, n, keyframe int, bound, period float64) (out []float64, err error) {
	defer guarda(&err)
	it, err := abreSeek(data, n, keyframe, bound, period)
	if err != nil {
		return nil, err
	}
	out = make([]float64, 0, capInicial(n))
	for g := 0; len(out) < n; g++ {
		blk, err := it.prox()
		if err != nil {
			return nil, err
		}
		rec, err := decodeBloco(blk, min(keyframe, n-len(out)), 2*bound, data[0], period)
		if err != nil {
			return nil, fmt.Errorf("GOP %d: %w", g, err)
		}
		out = append(out, rec...)
	}
	if it.off != len(data) {
		return nil, fmt.Errorf("%w: %d bytes depois do último bloco", ErrCorrupt, len(data)-it.off)
	}
	return out, nil
}

// DecodeGOPSeek decodifica só o GOP g, pulando os anteriores pelos prefixos.
func DecodeGOPSeek(data []byte, g, keyframe, n int, bound, period float64) (rec []float64, err error) {
	defer guarda(&err)
	it, err := abreSeek(data, n, keyframe, bound, period)
	if err != nil {
		return nil, err
	}
	if g < 0 || g >= NumBlocks(n, keyframe) {
		return nil, fmt.Errorf("GOP %d fora de [0, %d)", g, NumBlocks(n, keyframe))
	}
	var blk []byte
	for i := 0; i <= g; i++ {
		if blk, err = it.prox(); err != nil {
			return nil, err
		}
	}
	return decodeBloco(blk, min(keyframe, n-g*keyframe), 2*bound, data[0], period)
}

// DecodeIndex lê o índice por GOP serializado por (*Index).Encode.
func DecodeIndex(b []byte) (*Index, error) {
	r := bytes.NewReader(b)
	nb, err := binary.ReadUvarint(r)
	if err != nil || nb > uint64(len(b)) { // cada bloco ocupa ≥ 2 bytes
		return nil, fmt.Errorf("%w: cabeçalho do índice", ErrCorrupt)
	}
	ix := &Index{Kmin: make([]int64, nb), Kmax: make([]int64, nb)}
	var prev int64
	for g := range ix.Kmin {
		d, err1 := binary.ReadVarint(r)
		w, err2 := binary.ReadUvarint(r)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%w: índice truncado no bloco %d", ErrCorrupt, g)
		}
		ix.Kmin[g] = prev + d
		ix.Kmax[g] = ix.Kmin[g] + int64(w)
		prev = ix.Kmin[g]
	}
	if r.Len() != 0 {
		return nil, fmt.Errorf("%w: %d bytes depois do índice", ErrCorrupt, r.Len())
	}
	return ix, nil
}

// BuildIndex decodifica o stream e monta o índice por GOP a partir da
// RECONSTRUÇÃO — é o que o verificador compara com o índice embarcado.
func BuildIndex(data []byte, n, keyframe int, bound float64) (*Index, []float64, error) {
	rec, err := DecodeChannelSeek(data, n, keyframe, bound, 0)
	if err != nil {
		return nil, nil, err
	}
	return BuildIndexFromRec(rec, keyframe, bound), rec, nil
}

// Query responde "quais amostras têm o ORIGINAL no intervalo aberto (lo, hi)?"
// decodificando só os blocos que o índice não consegue excluir.
//
//	Definite: rec−margem > lo e rec+margem < hi  ⇒ original dentro, garantido
//	Possible: [rec−margem, rec+margem] toca (lo, hi) ⇒ indecidível
//	demais:   original fora, garantido
//
// bound é o do decodificador (define a grade do índice e a reconstrução);
// margem é o erro máximo que o pacote PROMETE entre original e reconstrução —
// igual a bound no caso comum, um nada maior quando o codificador encolheu o
// bound do decodificador para cumprir a promessa pela letra. A resposta só
// vale o que vale o índice: use depois de conferir o pacote.
func Query(data []byte, ix *Index, n, keyframe int, bound, margem, lo, hi float64) (res QueryResult, err error) {
	defer guarda(&err)
	it, err := abreSeek(data, n, keyframe, bound, 0)
	if err != nil {
		return res, err
	}
	if !(margem >= bound) || math.IsInf(margem, 0) {
		return res, fmt.Errorf("margem=%g menor que o bound do decodificador %g", margem, bound)
	}
	if len(ix.Kmin) != NumBlocks(n, keyframe) || len(ix.Kmax) != len(ix.Kmin) {
		return res, fmt.Errorf("%w: índice com %d blocos, stream com %d", ErrCorrupt, len(ix.Kmin), NumBlocks(n, keyframe))
	}
	step := 2 * bound
	res = QueryResult{BlocksTotal: len(ix.Kmin), BytesTotal: len(data)}
	for g := range ix.Kmin {
		blk, err := it.prox()
		if err != nil {
			return res, err
		}
		if float64(ix.Kmax[g])*step+margem <= lo || float64(ix.Kmin[g])*step-margem >= hi {
			continue
		}
		res.BlocksTouched++
		res.BytesTouched += len(blk)
		rec, err := decodeBloco(blk, min(keyframe, n-g*keyframe), step, data[0], 0)
		if err != nil {
			return res, fmt.Errorf("GOP %d: %w", g, err)
		}
		for i, v := range rec {
			si := g*keyframe + i
			switch {
			case v-margem > lo && v+margem < hi:
				res.Definite = append(res.Definite, si)
			case v+margem > lo && v-margem < hi:
				res.Possible = append(res.Possible, si)
			}
		}
	}
	return res, nil
}

// BlockSizes devolve o tamanho em bytes de cada GOP, lido só dos prefixos —
// sem decodificar nada. Bytes por amostra é o custo que o codificador pagou
// para manter o bound naquele trecho: sobe quando o sinal deixa de ser
// previsível. É um sinal de anomalia que sai de graça do stream.
func BlockSizes(data []byte, n, keyframe int) (tam []int, err error) {
	defer guarda(&err)
	it, err := abreSeek(data, n, keyframe, 1, 0)
	if err != nil {
		return nil, err
	}
	nb := NumBlocks(n, keyframe)
	if nb > len(data) { // cada bloco ocupa ≥ 1 byte de prefixo
		return nil, fmt.Errorf("%w: %d blocos não cabem em %d bytes", ErrCorrupt, nb, len(data))
	}
	tam = make([]int, nb)
	for g := range tam {
		blk, err := it.prox()
		if err != nil {
			return nil, err
		}
		tam[g] = len(blk)
	}
	return tam, nil
}
