package tubeverify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Vetor congelado de pacote com limiar exato (vectors/limiares/LEIAME.md).
func TestVetorLimiares(t *testing.T) {
	dir := filepath.Join("vectors", "limiares")
	le := func(n string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	m, err := ParseManifest(le("lim.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	stream, index, lac, lim := le(m.Stream), le(m.Index), le(m.Lacunas), le(m.Remendo)
	orig := func(n string) []float64 {
		x, err := LoadColumn(filepath.Join(dir, n), 0)
		if err != nil || len(x) != m.N {
			t.Fatalf("%s: %d amostras, %v", n, len(x), err)
		}
		return x
	}
	prova := func(r Relatorio, nome string) Prova {
		for _, p := range r.Provas {
			if p.Nome == nome {
				return p
			}
		}
		t.Fatalf("sem a prova %q: %+v", nome, r.Provas)
		return Prova{}
	}

	if rel := VerifyLim(m, stream, index, lac, lim, orig("originais.csv")); !rel.OK {
		t.Fatalf("vetor íntegro reprovado: %+v", rel.Provas)
	}
	rel := VerifyLim(m, stream, index, lac, lim, orig("originais-lado-trocado.csv"))
	if rel.OK || prova(rel, "bound cumprido").Estado != Passou ||
		prova(rel, "limiares exatos").Estado != Falhou || !strings.Contains(prova(rel, "limiares exatos").Detalhe, "1 amostras") {
		t.Fatalf("lado trocado: esperava bound passa e limiar falha, veio %+v", rel.Provas)
	}
	// sem o remendo, ou adulterado: recusa
	if rel := VerifyLim(m, stream, index, lac, nil, nil); rel.OK {
		t.Fatal("aprovado sem o remendo")
	}
	ruim := append([]byte(nil), lim...)
	ruim[len(ruim)-1] ^= 0x01
	if rel := VerifyLim(m, stream, index, lac, ruim, nil); rel.OK {
		t.Fatal("remendo adulterado aprovado")
	}
	// indicador exato: 320 amostras ≤ −10, iguais ao original
	ind, err := Indicador(m, stream, lac, lim, -10)
	if err != nil {
		t.Fatal(err)
	}
	o, n := orig("originais.csv"), 0
	for i, b := range ind {
		if b != (o[i] <= -10) {
			t.Fatalf("amostra %d: indicador %v, original %g", i, b, o[i])
		}
		if b {
			n++
		}
	}
	if n != 320 {
		t.Fatalf("%d amostras ≤ −10, esperava 320", n)
	}
}
