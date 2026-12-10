package v4

import (
	"encoding/hex"
	"math"
	"math/rand"
	"testing"
)

// Propriedade: depois do remendo, todo "≤ θ" bate com x, e |x − r'| ≤ |x − r|.
// Vários limiares, alguns colados uns nos outros e nos valores.
func TestLimiaresPropriedade(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for caso := 0; caso < 200; caso++ {
		n := 1 + rng.Intn(400)
		eps := []float64{0.01, 0.1, 1}[rng.Intn(3)]
		x := make([]float64, n)
		v := rng.NormFloat64()
		for i := range x {
			v += rng.NormFloat64() * eps
			x[i] = math.Round(v*100) / 100 // grade de 0,01, como dado real
		}
		rec := make([]float64, n)
		for i := range x {
			rec[i] = x[i] + (2*rng.Float64()-1)*eps
		}
		var th []float64
		for k := 0; k < 1+rng.Intn(5); k++ {
			th = append(th, x[rng.Intn(n)]+[]float64{0, eps / 3, -eps / 2}[rng.Intn(3)])
		}
		th = OrdenaLimiares(th)
		if err := ValidaLimiares(th); err != nil {
			t.Fatal(err)
		}
		r0 := append([]float64(nil), rec...)
		tr := RemendoLimiares(x, rec, th)
		b := EncodeLimiares(n, th, tr)
		th2, tr2, err := DecodeLimiares(b, n)
		if err != nil {
			t.Fatalf("caso %d: %v", caso, err)
		}
		dec := append([]float64(nil), r0...)
		AplicaLimiares(dec, th2, tr2)
		for i := range x {
			if dec[i] != rec[i] {
				t.Fatalf("caso %d: decodificador difere do codificador na amostra %d", caso, i)
			}
			if math.Abs(dec[i]-x[i]) > math.Abs(r0[i]-x[i]) {
				t.Fatalf("caso %d: remendo afastou a amostra %d", caso, i)
			}
			for _, h := range th {
				if (x[i] <= h) != (dec[i] <= h) {
					t.Fatalf("caso %d: θ=%g lado trocado na amostra %d", caso, h, i)
				}
			}
		}
	}
}

func TestLimiaresCorrompido(t *testing.T) {
	x := []float64{0, 1, 2, 3, 2, 1, 0, -1, -2, -1}
	rec := []float64{0.2, 0.8, 2.1, 1.95, 1.9, 1.1, -0.1, -0.9, -2.2, -0.8}
	th := []float64{-1, 1, 2}
	tr := RemendoLimiares(x, rec, th)
	b := EncodeLimiares(len(x), th, tr)
	if _, _, err := DecodeLimiares(b, len(x)); err != nil {
		t.Fatal(err)
	}
	ruins := map[string][]byte{
		"vazio":      nil,
		"versão":     append([]byte{9}, b[1:]...),
		"truncado":   b[:len(b)-1],
		"byte extra": append(append([]byte(nil), b...), 0),
	}
	for nome, r := range ruins {
		if _, _, err := DecodeLimiares(r, len(x)); err == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	for _, n := range []int{len(x) - 1, len(x) + 1, -1} {
		if _, _, err := DecodeLimiares(b, n); err == nil {
			t.Errorf("n=%d: aceito", n)
		}
	}
	// limiares fora de ordem no arquivo: recusado
	fora := EncodeLimiares(len(x), []float64{2, 1}, [][]bool{tr[2], tr[1]})
	if _, _, err := DecodeLimiares(fora, len(x)); err == nil {
		t.Error("limiares decrescentes aceitos")
	}
	// lixo e bits trocados: erro ou aceitação, nunca pânico
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 2000; i++ {
		c := append([]byte(nil), b...)
		c[rng.Intn(len(c))] ^= byte(1 << rng.Intn(8))
		DecodeLimiares(c, len(x))
		g := make([]byte, rng.Intn(40))
		rng.Read(g)
		DecodeLimiares(g, rng.Intn(50))
	}
}

func TestLimiaresValida(t *testing.T) {
	for _, th := range [][]float64{nil, {math.NaN()}, {math.Inf(1)}, {1, 1}, {2, 1}} {
		if ValidaLimiares(th) == nil {
			t.Errorf("%v aceito", th)
		}
	}
	if got := OrdenaLimiares([]float64{3, -1, 3, 0}); len(got) != 3 || got[0] != -1 || got[2] != 3 {
		t.Errorf("OrdenaLimiares: %v", got)
	}
}

// Vetor congelado: muda o formato, quebra aqui.
func TestLimiaresVetor(t *testing.T) {
	x := []float64{0, 1, 2, 3, 2, 1, 0, -1, -2, -1}
	rec := []float64{0.2, 0.8, 2.1, 1.95, 1.9, 1.1, -0.1, -0.9, -2.2, -0.8}
	th := []float64{-1, 1, 2}
	tr := RemendoLimiares(x, rec, th)
	b := EncodeLimiares(len(x), th, tr)
	const esperado = "010a03000000000000f0bf0a010a06fffff900000000000000000000f03f0a010a04fffffb0c000000000000000000004009010a0201372ffc0000"
	if got := hex.EncodeToString(b); got != esperado {
		t.Fatalf("formato do remendo mudou:\n got %s\nwant %s", got, esperado)
	}
	// à mão: θ=2 desce a amostra 2 (r>θ≥x) e sobe a 3 (r≤θ<x); θ=1 desce a 5;
	// θ=−1 desce a 7 e a 9.
	want := []float64{0.2, 0.8, 2, math.Nextafter(2, 3), 1.9, 1, -0.1, -1, -2.2, -1}
	for i := range want {
		if rec[i] != want[i] {
			t.Fatalf("amostra %d: %v, esperado %v", i, rec[i], want[i])
		}
	}
}
