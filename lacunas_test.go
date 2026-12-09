package tubeverify

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Vetor congelado de pacote com lacunas (vectors/lacunas/LEIAME.md): o
// verificador sozinho, sem o codificador.
func TestVetorLacunas(t *testing.T) {
	dir := filepath.Join("vectors", "lacunas")
	le := func(n string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	m, err := ParseManifest(le("lac.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	stream, index, lac := le(m.Stream), le(m.Index), le(m.Lacunas)
	orig := func(n string) []float64 {
		x, err := LoadColumn(filepath.Join(dir, n), 0)
		if err != nil || len(x) != m.N {
			t.Fatalf("%s: %d amostras, %v", n, len(x), err)
		}
		return x
	}

	if rel := VerifyLac(m, stream, index, lac, orig("originais.csv")); !rel.OK {
		t.Fatalf("vetor íntegro reprovado: %+v", rel.Provas)
	}
	casos := map[string]string{
		"originais-valor-na-lacuna.csv": "jogada fora",
		"originais-lacuna-no-valor.csv": "inventada",
	}
	for arq, motivo := range casos {
		rel := VerifyLac(m, stream, index, lac, orig(arq))
		ult := rel.Provas[len(rel.Provas)-1]
		if rel.OK || ult.Estado != Falhou || !strings.Contains(ult.Detalhe, motivo) {
			t.Fatalf("%s: esperava falha por %q, veio %+v", arq, motivo, rel.Provas)
		}
	}
	// sem a máscara, ou com a máscara adulterada: recusa
	if rel := VerifyLac(m, stream, index, nil, nil); rel.OK {
		t.Fatal("aprovado sem a máscara")
	}
	ruim := append([]byte(nil), lac...)
	ruim[len(ruim)-2] ^= 0x10
	if rel := VerifyLac(m, stream, index, ruim, nil); rel.OK {
		t.Fatal("máscara adulterada aprovada")
	}
	// reconstrução: NaN só nas lacunas do original
	rec, err := ReconLac(m, stream, lac)
	if err != nil {
		t.Fatal(err)
	}
	o := orig("originais.csv")
	for i := range o {
		if math.IsNaN(o[i]) != math.IsNaN(rec[i]) {
			t.Fatalf("amostra %d: lacuna fora do lugar", i)
		}
	}
}
