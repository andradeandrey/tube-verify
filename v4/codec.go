// Package v4 é a camada de FORMATO do codec TUBE v4: tudo o que é preciso para
// ler um stream v4 / v4 seek e reconstruir a série, mais as primitivas de
// escrita simétricas (range coder, modelos adaptativos, quantização do resíduo).
//
// O que está aqui é o contrato: quem tem este pacote decodifica qualquer
// stream v4 e confere, sozinho, o que o produtor prometeu. O que NÃO está aqui
// é a decisão do codificador (qual preditor por trecho, qual estágio de
// entropia, quando encolher o bound) — ela viaja no stream e o decoder só a lê.
//
// Garantia do formato: o resíduo k = round((v−p)/passo), passo = 2·bound, é
// quantizado CONTRA a predição; a reconstrução é p + k·passo. Então
// |v − rec| ≤ bound por amostra, em qualquer modo, por construção.
//
// As funções Must* supõem stream íntegro e entram em pânico com lixo; as
// funções sem prefixo devolvem erro e são as que um verificador deve usar em
// dado não confiável.
//
// Determinismo: toda a aritmética de reconstrução usa float64(...) explícito
// para impedir fusão FMA — o mesmo stream reconstrói os mesmos bits em
// qualquer arquitetura e no porte JS/WASM.
package v4

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
)

// ErrCorrupt: o stream não é um stream v4 válido (truncado, adulterado ou
// com parâmetros que não batem com os do manifest).
var ErrCorrupt = errors.New("v4: stream inválido")

const (
	rcTop = 1 << 24
	rcBot = 1 << 16
)

type RCEncoder struct {
	low uint32
	rng uint32
	out []byte
}

func NewRCEncoder() *RCEncoder { return &RCEncoder{rng: 0xFFFFFFFF} }

func (e *RCEncoder) Encode(cum, freq, tot uint32) {
	r := e.rng / tot
	e.low += r * cum
	e.rng = r * freq
	for {
		if e.low^(e.low+e.rng) < rcTop {
		} else if e.rng < rcBot {
			e.rng = -e.low & (rcBot - 1)
		} else {
			return
		}
		e.out = append(e.out, byte(e.low>>24))
		e.low <<= 8
		e.rng <<= 8
	}
}

func (e *RCEncoder) Finish() []byte {
	for range 4 {
		e.out = append(e.out, byte(e.low>>24))
		e.low <<= 8
	}
	return e.out
}

type RCDecoder struct {
	code, low, rng uint32
	in             []byte
	pos            int
	// bad: o fluxo é inválido (faixa zerada ou leitura muito além do fim).
	// Um codificador nunca produz isso; só aparece com dado corrompido. A
	// partir daí todo símbolo sai 0, o que encerra os laços de quem decodifica
	// (unário, varint) em vez de girar para sempre.
	bad  bool
	alem int
}

// rcFolga: bytes que o decodificador pode pedir depois do fim antes de o
// fluxo ser dado como inválido. Um fluxo íntegro não passa do fim.
const rcFolga = 16

func NewRCDecoder(in []byte) *RCDecoder {
	d := &RCDecoder{rng: 0xFFFFFFFF, in: in}
	for range 4 {
		d.code = d.code<<8 | uint32(d.byteIn())
	}
	return d
}

func (d *RCDecoder) byteIn() byte {
	if d.pos < len(d.in) {
		b := d.in[d.pos]
		d.pos++
		return b
	}
	if d.alem++; d.alem > rcFolga {
		d.bad = true
	}
	return 0
}

func (d *RCDecoder) GetFreq(tot uint32) uint32 {
	r := d.rng / tot
	if d.bad || r == 0 {
		d.bad = true
		return 0
	}
	f := (d.code - d.low) / r
	if f >= tot {
		return tot - 1
	}
	return f
}

func (d *RCDecoder) Decode(cum, freq, tot uint32) {
	if d.bad {
		return
	}
	r := d.rng / tot
	d.low += r * cum
	d.rng = r * freq
	for {
		if d.rng == 0 || d.bad {
			d.bad = true
			return
		}
		if d.low^(d.low+d.rng) < rcTop {
		} else if d.rng < rcBot {
			d.rng = -d.low & (rcBot - 1)
		} else {
			return
		}
		d.code = d.code<<8 | uint32(d.byteIn())
		d.low <<= 8
		d.rng <<= 8
	}
}

type Model struct {
	Freq []uint32
	Tot  uint32
}

func NewModel(n int) *Model {
	m := &Model{Freq: make([]uint32, n), Tot: uint32(n)}
	for i := range m.Freq {
		m.Freq[i] = 1
	}
	return m
}

func (m *Model) Encode(e *RCEncoder, s int) {
	var cum uint32
	for _, f := range m.Freq[:s] {
		cum += f
	}
	e.Encode(cum, m.Freq[s], m.Tot)
	m.Update(s)
}

func (m *Model) Decode(d *RCDecoder) int {
	f := d.GetFreq(m.Tot)
	if d.bad {
		return 0
	}
	var cum uint32
	s := 0
	for cum+m.Freq[s] <= f {
		cum += m.Freq[s]
		s++
	}
	d.Decode(cum, m.Freq[s], m.Tot)
	m.Update(s)
	return s
}

// incremento 64 / teto 2^16: adaptação rápida e tot < rcBot, exigência de
// precisão do range coder (64 venceu o sweep 16/32/64/128)
func (m *Model) Update(s int) {
	m.Freq[s] += 64
	m.Tot += 64
	if m.Tot > 1<<16 {
		m.Tot = 0
		for i := range m.Freq {
			m.Freq[i] = (m.Freq[i] >> 1) | 1
			m.Tot += m.Freq[i]
		}
	}
}

const (
	Alphabet = 100 // zigzag(k) em 0..98; 99 = escape (resto em bytes de varint)
	Escape   = Alphabet - 1
	Contexts = 7 + 3*4 // runs de zero + classe(prev) × classe(prev2)
)

func SymClass(s int) int {
	switch {
	case s == 0:
		return 0
	case s <= 2: // ±1
		return 1
	case s <= 8: // ±2..±4
		return 2
	default:
		return 3
	}
}

// CtxOf resume o estado recente: run de zeros em curso (bucket log), ou a
// classe dos dois últimos residuais.
func CtxOf(prevSym, prev2Sym, zeroRun int) int {
	if prevSym == 0 {
		switch {
		case zeroRun < 4:
			return zeroRun // 0..3 (run 1,2,3,4)
		case zeroRun < 8:
			return 4
		case zeroRun < 32:
			return 5
		default:
			return 6
		}
	}
	return 7 + (SymClass(prevSym)-1)*4 + SymClass(prev2Sym)
}

type Models struct {
	Sym    [Contexts]*Model
	Mode   *Model    // modo do preditor por trecho
	Esc    *Model    // bytes de varint (escapes e parâmetros)
	Bin    BinModels // estágio bitplane
	Binary bool      // estágio de entropia do canal: bitplane vs alfabeto
	Alta   bool      // modos de ordem alta habilitados (codec4h.go); muda o alfabeto de modo
	Rampa  bool      // ordem alta em bloco seek: no começo usa a ordem min(i, k) (codec4h.go)
	Prev   int
	Prev2  int
	Run    int
}

func NewModels(binary bool) *Models {
	ms := &Models{Esc: NewModel(256), Mode: NewModel(NumModes), Binary: binary}
	for i := range ms.Sym {
		ms.Sym[i] = NewModel(Alphabet)
	}
	return ms
}

func (ms *Models) Ctx() int { return CtxOf(ms.Prev, ms.Prev2, ms.Run) }

func (ms *Models) Advance(sym int) {
	if sym == 0 {
		ms.Run++
	} else {
		ms.Run = 0
	}
	ms.Prev2 = ms.Prev
	ms.Prev = sym
}

// varint (LSB-first, 7 bits) através do modelo de bytes do range coder
func (ms *Models) PutU(e *RCEncoder, u uint64) {
	for {
		b := int(u & 127)
		u >>= 7
		if u != 0 {
			ms.Esc.Encode(e, b|128)
		} else {
			ms.Esc.Encode(e, b)
			return
		}
	}
}

func (ms *Models) GetU(d *RCDecoder) uint64 {
	var u uint64
	shift := 0
	for {
		b := ms.Esc.Decode(d)
		u |= uint64(b&127) << shift
		if b < 128 {
			return u
		}
		shift += 7
	}
}

type BinModel struct{ C0, C1 uint32 }

func (b *BinModel) Enc(e *RCEncoder, bit int) {
	if b.C0 == 0 {
		b.C0, b.C1 = 1, 1
	}
	if bit == 0 {
		e.Encode(0, b.C0, b.C0+b.C1)
	} else {
		e.Encode(b.C0, b.C1, b.C0+b.C1)
	}
	b.Upd(bit)
}

func (b *BinModel) Dec(d *RCDecoder) int {
	if b.C0 == 0 {
		b.C0, b.C1 = 1, 1
	}
	tot := b.C0 + b.C1
	if f := d.GetFreq(tot); d.bad {
		return 0
	} else if f < b.C0 {
		d.Decode(0, b.C0, tot)
		b.Upd(0)
		return 0
	}
	d.Decode(b.C0, b.C1, tot)
	b.Upd(1)
	return 1
}

func (b *BinModel) Upd(bit int) {
	if bit == 0 {
		b.C0 += 64
	} else {
		b.C1 += 64
	}
	if b.C0+b.C1 > 1<<16 {
		b.C0 = b.C0>>1 | 1
		b.C1 = b.C1>>1 | 1
	}
}

type BinModels struct {
	Zero [Contexts]BinModel
	Sign BinModel
	Ulen [33]BinModel
	Mant [33]BinModel
}

func (ms *Models) EncodeSymBin(e *RCEncoder, k int64) {
	ctx := ms.Ctx()
	if k == 0 {
		ms.Bin.Zero[ctx].Enc(e, 0)
		ms.Advance(0)
		return
	}
	ms.Bin.Zero[ctx].Enc(e, 1)
	neg := 0
	m := uint64(k)
	if k < 0 {
		neg = 1
		m = uint64(-k)
	}
	ms.Bin.Sign.Enc(e, neg)
	nb := bits.Len64(m) - 1
	for j := 0; j < nb; j++ {
		ms.Bin.Ulen[min(j, 32)].Enc(e, 1)
	}
	ms.Bin.Ulen[min(nb, 32)].Enc(e, 0)
	for j := nb - 1; j >= 0; j-- {
		ms.Bin.Mant[min(j, 32)].Enc(e, int(m>>uint(j))&1)
	}
	s := Zigzag64(k)
	if s > Escape {
		s = Escape
	}
	ms.Advance(int(s))
}

func (ms *Models) DecodeSymBin(d *RCDecoder) int64 {
	ctx := ms.Ctx()
	if ms.Bin.Zero[ctx].Dec(d) == 0 {
		ms.Advance(0)
		return 0
	}
	neg := ms.Bin.Sign.Dec(d)
	nb := 0
	for ms.Bin.Ulen[min(nb, 32)].Dec(d) == 1 {
		// um resíduo cabe em 63 bits; passar disso só acontece com fluxo
		// corrompido, e o unário adaptativo giraria quase sem consumir bytes
		if nb++; nb > 63 {
			d.bad = true
			nb = 0
			break
		}
	}
	m := uint64(1)
	for j := nb - 1; j >= 0; j-- {
		m = m<<1 | uint64(ms.Bin.Mant[min(j, 32)].Dec(d))
	}
	k := int64(m)
	if neg == 1 {
		k = -k
	}
	s := Zigzag64(k)
	if s > Escape {
		s = Escape
	}
	ms.Advance(int(s))
	return k
}

func (ms *Models) EncodeSym(e *RCEncoder, k int64) {
	if ms.Binary {
		ms.EncodeSymBin(e, k)
		return
	}
	s := Zigzag64(k)
	ctx := ms.Ctx()
	if s < Escape {
		ms.Sym[ctx].Encode(e, int(s))
		ms.Advance(int(s))
	} else {
		ms.Sym[ctx].Encode(e, Escape)
		ms.PutU(e, s-Escape)
		ms.Advance(Escape)
	}
}

func (ms *Models) DecodeSym(d *RCDecoder) int64 {
	if ms.Binary {
		return ms.DecodeSymBin(d)
	}
	sym := ms.Sym[ms.Ctx()].Decode(d)
	s := uint64(sym)
	if sym == Escape {
		s = Escape + ms.GetU(d)
	}
	ms.Advance(sym)
	return int64(s>>1) ^ -int64(s&1) // unzigzag
}

const (
	ModeL1   = 0 // p = rec[i−1]
	ModeL2   = 1 // p = 2·rec[i−1] − rec[i−2]
	ModeReg  = 2 // p = a + b·j (reta transmitida)
	ModeSea  = 3 // p = rec[i−L] + rec[i−1] − rec[i−1−L] (com correção de deriva)
	ModeSea0 = 4 // p = rec[i−L] (sazonal puro — melhor quando a correção injeta ruído)

	NumModes = 5
	MaxLag   = 512
)

var SegLens = [3]int{64, 256, 1024}

type SegParams struct {
	Mode   int
	PA, PB float64 // regressão (já reconstruídos dos inteiros)
	Lag    int
	Period float64 // canal circular (0 = linear); vem do Channel, não do stream
	Rampa  bool    // ordem alta com rampa (só bloco seek); vem do header, não do trecho
}

// WrapPeriod dobra d para [−period/2, period/2] (empate half-away-from-zero,
// como o round da quantização). period == 0 ⇒ identidade. float64(...) anti-FMA:
// o wrap participa da reconstrução, fusão mudaria bytes entre arquiteturas.
func WrapPeriod(d, period float64) float64 {
	if period == 0 {
		return d
	}
	return d - float64(period*math.Round(d/period))
}

// Encoder e decoder usam ESTAS funções — mesma sequência de operações dos
// dois lados, round-trip exato dentro do Go.
func PredictAt(sp SegParams, rec []float64, i, s int) float64 {
	if i == 0 {
		return 0
	}
	if sp.Mode >= ModeH0 { // ordem alta (codec4h.go); só existe em stream com AltaBit
		if sp.Rampa {
			return PredictHighRampa(sp.Mode-ModeH0, rec, i)
		}
		return PredictHigh(sp.Mode-ModeH0, rec, i)
	}
	switch sp.Mode {
	case ModeL1:
		return rec[i-1]
	case ModeL2:
		if i == 1 {
			return rec[0]
		}
		if sp.Period != 0 { // velocidade circular: 179°→−179° é +2°, não −358°
			return rec[i-1] + WrapPeriod(rec[i-1]-rec[i-2], sp.Period)
		}
		return 2*rec[i-1] - rec[i-2]
	case ModeReg:
		// float64(...) anti-FMA: o JS nunca funde mul+add
		return sp.PA + float64(sp.PB*float64(i-s))
	case ModeSea:
		if sp.Period != 0 {
			return rec[i-sp.Lag] + WrapPeriod(rec[i-1]-rec[i-1-sp.Lag], sp.Period)
		}
		return rec[i-sp.Lag] + rec[i-1] - rec[i-1-sp.Lag]
	default: // ModeSea0: lag ≤ s−1 garantido na escolha
		return rec[i-sp.Lag]
	}
}

// Residual quantiza a DISTÂNCIA (circular se period != 0) entre valor e
// predição — é aqui que cruzar a costura deixa de custar ~period/step passos.
func Residual(v, p, step, period float64) int64 {
	return int64(math.Round(WrapPeriod(v-p, period) / step))
}

// Recon reconstrói e dobra de volta para o intervalo canônico. Garantia
// circular por construção: |wrap(v−p) − k·step| ≤ bound e bound < period/2,
// então |wrap(v−rec)| ≤ bound.
func Recon(p float64, k int64, step, period float64) float64 {
	r := p + float64(float64(k)*step) // float64(...) anti-FMA
	if period != 0 {
		r = WrapPeriod(r, period)
	}
	return r
}

// RegParams reconstrói (a, b) dos inteiros transmitidos — passo do
// intercepto step/2 relativo ao último rec, passo do slope step/(2·m).
// A precisão só afeta o TAMANHO (residuais maiores), nunca a garantia.
func RegParams(qa, qb int64, base float64, m int, step float64) (float64, float64) {
	// float64(...) anti-FMA no intercepto (mul alimentando add)
	return base + float64(float64(qa)*(step/2)), float64(qb) * step / (2 * float64(m))
}

// DecodeSegment espelha encodeV4Segment (period vem de fora, como o bound).
func DecodeSegment(ms *Models, dec *RCDecoder, rec []float64, s, e int, step float64, period float64) []float64 {
	rec, _ = decodeSegment(ms, dec, rec, s, e, step, period, false)
	return rec
}

// decodeSegment é o único laço de reconstrução do pacote. strict=true é o
// caminho do verificador: para no primeiro sinal de stream inválido em vez de
// seguir produzindo zeros, e recusa parâmetros que um codificador nunca grava.
func decodeSegment(ms *Models, dec *RCDecoder, rec []float64, s, e int, step float64, period float64, strict bool) ([]float64, error) {
	sp := SegParams{Mode: ms.Mode.Decode(dec), Period: period, Rampa: ms.Rampa}
	switch sp.Mode {
	case ModeReg:
		ua := ms.GetU(dec)
		ub := ms.GetU(dec)
		qa := int64(ua>>1) ^ -int64(ua&1)
		qb := int64(ub>>1) ^ -int64(ub&1)
		base := 0.0
		if s > 0 {
			base = rec[s-1]
		}
		sp.PA, sp.PB = RegParams(qa, qb, base, e-s, step)
	case ModeSea, ModeSea0:
		u := ms.GetU(dec)
		sp.Lag = int(u)
		if strict {
			// o codificador só escolhe sazonal com 2 ≤ lag ≤ s−1
			if u < 2 || u > MaxLag || sp.Lag > s-1 {
				return rec, fmt.Errorf("%w: lag %d inválido no trecho que começa em %d", ErrCorrupt, u, s)
			}
		}
	}
	if strict && dec.bad {
		return rec, ErrCorrupt
	}
	for i := s; i < e; i++ {
		p := PredictAt(sp, rec, i, s)
		k := ms.DecodeSym(dec)
		if strict && dec.bad {
			return rec, ErrCorrupt
		}
		rec = append(rec, Recon(p, k, step, period))
	}
	return rec, nil
}

func MustDecodeChannel(data []byte, n int, bound float64, period float64) []float64 {
	step := 2 * bound
	seglen := SegLens[data[0]&0x3F]
	ms := NewModels(data[0]&0x80 != 0)
	if data[0]&AltaBit != 0 {
		ms.EnableAlta()
	}
	dec := NewRCDecoder(data[1:])
	rec := make([]float64, 0, n)
	for s := 0; s < n; s += seglen {
		rec = DecodeSegment(ms, dec, rec, s, min(s+seglen, n), step, period)
	}
	return rec
}

const (
	ModeH0  = NumModes // ModeH0 + j ↔ ordem HighOrders[j]
	AltaBit = 0x40
)

var HighOrders = [8]int{3, 4, 5, 6, 7, 8, 9, 10}

// coeficientes binomiais com sinal alternado: inteiros exatos em float64.
// lorenzoCoef[m] é o Lorenzo de ordem m (1…10); highCoef[a] aponta para a
// ordem HighOrders[a].
var (
	lorenzoCoef [11][]float64
	highCoef    [len(HighOrders)][]float64
)

func init() {
	for k := 1; k <= 10; k++ {
		c := make([]float64, k)
		b := 1.0
		for j := 1; j <= k; j++ {
			b = b * float64(k-j+1) / float64(j)
			c[j-1] = b
			if j%2 == 0 {
				c[j-1] = -b
			}
		}
		lorenzoCoef[k] = c
	}
	for a, k := range HighOrders {
		highCoef[a] = lorenzoCoef[k]
	}
}

func (ms *Models) EnableAlta() {
	ms.Alta = true
	ms.Mode = NewModel(NumModes + len(HighOrders))
}

// PredictHigh: i ≥ 1 (i == 0 é tratado por PredictAt). No começo do canal,
// enquanto não há k amostras, cai para a ordem que couber (≤ 2). A soma é
// feita na ordem j = 1…k, com float64(...) anti-FMA: o JS repete as mesmas
// operações, uma a uma.
func PredictHigh(a int, rec []float64, i int) float64 {
	if i < HighOrders[a] {
		if i == 1 {
			return rec[0]
		}
		return 2*rec[i-1] - rec[i-2]
	}
	p := 0.0
	for j, c := range highCoef[a] {
		p += float64(c * rec[i-1-j])
	}
	return p
}

// PredictHighRampa: como PredictHigh, mas enquanto o bloco não tem k
// amostras usa a ordem i (1, 2, 3, …) em vez de parar na ordem 2. i ≥ 1.
func PredictHighRampa(a int, rec []float64, i int) float64 {
	c := highCoef[a]
	if i < HighOrders[a] {
		c = lorenzoCoef[i]
	}
	p := 0.0
	for j, cj := range c {
		p += float64(cj * rec[i-1-j])
	}
	return p
}

func NewModelsSeekAlta(useBin bool) *Models {
	ms := NewModels(useBin)
	ms.EnableAlta()
	ms.Rampa = true
	return ms
}

func MustDecodeSeekBlockAlta(blk []byte, bn int, step float64, useBin bool) []float64 {
	return DecodeSegment(NewModelsSeekAlta(useBin), NewRCDecoder(blk), nil, 0, bn, step, 0)
}

// Zigzag64 mapeia inteiro com sinal em sem sinal (0, −1, 1, −2, … → 0, 1, 2, 3, …).
func Zigzag64(r int64) uint64 { return uint64((r << 1) ^ (r >> 63)) }
