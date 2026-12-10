package v4

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// Remendo de limiares declarados: o fluxo LATERAL que deixa EXATA a decisão
// "amostra ≤ θ" para cada θ que quem comprimiu declarou.
//
// O stream v4 garante |x − r| ≤ ε, mas não o lado do limiar: perto de θ, x e r
// podem ficar de lados opostos, e toda decisão de limiar (alarme, alerta,
// classe) pode mudar. O remendo lista, para cada θ em ordem crescente, as
// amostras do stream em que r trocou de lado; o decodificador corrige cada uma:
//
//	r > θ  →  r' = θ                      (x ≤ θ < r)
//	r ≤ θ  →  r' = próximo float acima de θ (r ≤ θ < x)
//
// r' cai entre x e r, então |x − r'| ≤ |x − r| ≤ ε (o bound continua) e
// nenhum lado já certo de outro limiar muda: os limiares podem ser corrigidos
// um depois do outro.
//
//	[versão 1 B = 1] + uvarint(n) + uvarint(k)
//	+ k × ( θ float64 little-endian + uvarint(len) + máscara )
//
// máscara = EncodeLacunas(!troca): o mesmo formato de corridas da máscara de
// lacunas (true = amostra sem troca). n é o número de amostras do STREAM (as
// válidas, quando há lacunas).
const LimiarVersao = 1

// MaxLimiares limita k num remendo (dado não confiável).
const MaxLimiares = 64

// ValidaLimiares: finitos e estritamente crescentes.
func ValidaLimiares(thetas []float64) error {
	if len(thetas) == 0 || len(thetas) > MaxLimiares {
		return fmt.Errorf("%d limiares: precisa de 1 a %d", len(thetas), MaxLimiares)
	}
	for i, t := range thetas {
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return fmt.Errorf("limiar %d é %v: precisa ser finito", i, t)
		}
		if i > 0 && !(t > thetas[i-1]) {
			return fmt.Errorf("limiares precisam ser estritamente crescentes (%g depois de %g)", t, thetas[i-1])
		}
	}
	return nil
}

// OrdenaLimiares devolve uma cópia ordenada e sem repetidos.
func OrdenaLimiares(thetas []float64) []float64 {
	t := append([]float64(nil), thetas...)
	sort.Float64s(t)
	out := t[:0]
	for i, v := range t {
		if i == 0 || v != t[i-1] {
			out = append(out, v)
		}
	}
	return out
}

func corrige(r, th float64) float64 {
	if r > th {
		return th
	}
	return math.Nextafter(th, math.Inf(1))
}

// RemendoLimiares (lado do codificador): compara x com rec, corrige rec NO
// LUGAR e devolve as trocas por limiar. thetas validados por ValidaLimiares;
// x sem NaN.
func RemendoLimiares(x, rec []float64, thetas []float64) [][]bool {
	trocas := make([][]bool, len(thetas))
	for k, th := range thetas {
		tr := make([]bool, len(x))
		for i := range x {
			if (x[i] <= th) != (rec[i] <= th) {
				tr[i] = true
				rec[i] = corrige(rec[i], th)
			}
		}
		trocas[k] = tr
	}
	return trocas
}

// AplicaLimiares (lado do decodificador): corrige rec NO LUGAR.
func AplicaLimiares(rec []float64, thetas []float64, trocas [][]bool) {
	for k, th := range thetas {
		for i, t := range trocas[k] {
			if t {
				rec[i] = corrige(rec[i], th)
			}
		}
	}
}

// EncodeLimiares codifica o remendo de n amostras.
func EncodeLimiares(n int, thetas []float64, trocas [][]bool) []byte {
	out := binary.AppendUvarint([]byte{LimiarVersao}, uint64(n))
	out = binary.AppendUvarint(out, uint64(len(thetas)))
	for k, th := range thetas {
		out = binary.LittleEndian.AppendUint64(out, math.Float64bits(th))
		sem := make([]bool, len(trocas[k]))
		for i, t := range trocas[k] {
			sem[i] = !t
		}
		m := EncodeLacunas(sem)
		out = binary.AppendUvarint(out, uint64(len(m)))
		out = append(out, m...)
	}
	return out
}

// DecodeLimiares decodifica o remendo de um stream de n amostras. Dado não
// confiável: erro, nunca pânico.
func DecodeLimiares(b []byte, n int) (thetas []float64, trocas [][]bool, err error) {
	defer guarda(&err)
	if n < 0 || n > MaxSamples {
		return nil, nil, fmt.Errorf("%w: n=%d", ErrCorrupt, n)
	}
	if len(b) < 1 || b[0] != LimiarVersao {
		return nil, nil, fmt.Errorf("%w: remendo de limiares com versão desconhecida", ErrCorrupt)
	}
	p := 1
	uv := func() (uint64, bool) {
		v, k := binary.Uvarint(b[p:])
		if k <= 0 {
			return 0, false
		}
		p += k
		return v, true
	}
	hn, ok := uv()
	if !ok || hn != uint64(n) {
		return nil, nil, fmt.Errorf("%w: o remendo é de %d amostras e o stream tem %d", ErrCorrupt, hn, n)
	}
	k, ok := uv()
	if !ok || k == 0 || k > MaxLimiares {
		return nil, nil, fmt.Errorf("%w: %d limiares no remendo", ErrCorrupt, k)
	}
	for range k {
		if len(b)-p < 8 {
			return nil, nil, fmt.Errorf("%w: remendo truncado", ErrCorrupt)
		}
		th := math.Float64frombits(binary.LittleEndian.Uint64(b[p:]))
		p += 8
		l, ok := uv()
		if !ok || l > uint64(len(b)-p) {
			return nil, nil, fmt.Errorf("%w: remendo truncado", ErrCorrupt)
		}
		sem, _, err := DecodeLacunas(b[p:p+int(l)], n)
		if err != nil {
			return nil, nil, err
		}
		p += int(l)
		tr := make([]bool, n)
		for i, s := range sem {
			tr[i] = !s
		}
		thetas = append(thetas, th)
		trocas = append(trocas, tr)
	}
	if p != len(b) {
		return nil, nil, fmt.Errorf("%w: sobram %d bytes no fim do remendo", ErrCorrupt, len(b)-p)
	}
	if err := ValidaLimiares(thetas); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return thetas, trocas, nil
}
