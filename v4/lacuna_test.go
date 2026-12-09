package v4

import (
	"encoding/hex"
	"math/rand/v2"
	"slices"
	"testing"
)

func mascaraDe(s string) []bool {
	m := make([]bool, len(s))
	for i, c := range s {
		m[i] = c == '1'
	}
	return m
}

func TestLacunasIdaEVolta(t *testing.T) {
	casos := map[string][]bool{
		"vazia":            {},
		"toda válida":      mascaraDe("1111111111"),
		"toda lacuna":      mascaraDe("0000000000"),
		"lacuna no início": mascaraDe("0001111111"),
		"lacuna no fim":    mascaraDe("1111111000"),
		"alternância 1/1":  mascaraDe("1010101010101"),
		"alternância 0/1":  mascaraDe("0101010101010"),
		"uma válida":       mascaraDe("0000100000"),
		"uma lacuna":       mascaraDe("1111011111"),
	}
	longa := make([]bool, 300000)
	for i := range longa {
		longa[i] = i < 1000 || i >= 299000 // corrida longa de lacuna no meio
	}
	casos["corrida longa"] = longa
	r := rand.New(rand.NewPCG(1, 2))
	for k := range 50 {
		m := make([]bool, 1+r.IntN(5000))
		p := r.Float64()
		for i := range m {
			m[i] = r.Float64() < p
		}
		casos["aleatória "+string(rune('A'+k%26))+string(rune('0'+k/26))] = m
	}
	for nome, m := range casos {
		b := EncodeLacunas(m)
		got, nv, err := DecodeLacunas(b, len(m))
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if !slices.Equal(got, m) {
			t.Fatalf("%s: máscara não voltou igual", nome)
		}
		want := 0
		for _, v := range m {
			if v {
				want++
			}
		}
		if nv != want {
			t.Fatalf("%s: nValidas %d, esperado %d", nome, nv, want)
		}
	}
}

// Dado não confiável: n errado, truncado, byte trocado, versão errada → erro,
// nunca pânico, nunca máscara diferente aceita em silêncio com o n certo.
func TestLacunasCorrompidas(t *testing.T) {
	m := mascaraDe("11100011111000000111110101011111110000001111")
	b := EncodeLacunas(m)
	if _, _, err := DecodeLacunas(b, len(m)+1); err == nil {
		t.Error("n maior aceito")
	}
	if _, _, err := DecodeLacunas(b, len(m)-1); err == nil {
		t.Error("n menor aceito")
	}
	if _, _, err := DecodeLacunas(b[:len(b)-1], len(m)); err == nil {
		t.Error("truncado aceito")
	}
	if _, _, err := DecodeLacunas(append(slices.Clone(b), 0), len(m)); err == nil {
		t.Error("byte a mais aceito")
	}
	v := slices.Clone(b)
	v[0] = 2
	if _, _, err := DecodeLacunas(v, len(m)); err == nil {
		t.Error("versão desconhecida aceita")
	}
	if _, _, err := DecodeLacunas(nil, len(m)); err == nil {
		t.Error("vazio aceito")
	}
	// bit trocado: erro ou máscara diferente (quem pega é o SHA do manifest);
	// o que importa aqui é não entrar em pânico
	for i := 1; i < len(b); i++ {
		for bit := range 8 {
			c := slices.Clone(b)
			c[i] ^= 1 << bit
			DecodeLacunas(c, len(m))
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		lixo := make([]byte, 1+r.IntN(40))
		for i := range lixo {
			lixo[i] = byte(r.IntN(256))
		}
		lixo[0] = LacunaVersao
		DecodeLacunas(lixo, 1+r.IntN(100000)) // não pode entrar em pânico
	}
}

// Vetor congelado: muda o formato, muda este hex. Qualquer implementação
// (Go, WASM, porte) tem de reproduzi-lo.
func TestLacunasVetor(t *testing.T) {
	m := mascaraDe("0011101111000001100000000001")
	const want = "011c000134cccf09c0e3218cff00"
	got := hex.EncodeToString(EncodeLacunas(m))
	if got != want {
		t.Fatalf("formato mudou: %s, esperado %s", got, want)
	}
}
