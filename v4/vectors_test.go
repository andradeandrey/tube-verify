package v4_test

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/andradeandrey/tube-verify/v4"
	"github.com/andradeandrey/tube-verify/vectors"
)

func iguais(t *testing.T, nome string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d amostras, esperava %d", nome, len(got), len(want))
	}
	for i := range got {
		if math.Float64bits(got[i]) != math.Float64bits(want[i]) {
			t.Fatalf("%s: amostra %d = %v, esperava %v (bit a bit)", nome, i, got[i], want[i])
		}
	}
}

// Os vetores congelam o formato: o decodificador estrito e o tolerante têm de
// devolver a reconstrução esperada bit a bit, em todas as variantes.
func TestVetores(t *testing.T) {
	for _, c := range vectors.Load() {
		n := len(c.Data)
		batch := []struct {
			nome  string
			hex   string
			bound float64
			want  []float64
		}{
			{"v4", c.V4, c.Bound, c.V4Decoded},
			{"v4alta", c.V4Alta, c.Bound, c.V4AltaDec},
			{"v4gar", c.V4Gar, c.V4GarBound, c.V4GarDec},
		}
		for _, b := range batch {
			enc := vectors.Hex(b.hex)
			rec, err := v4.DecodeChannel(enc, n, b.bound, 0)
			if err != nil {
				t.Fatalf("%s/%s: %v", c.Name, b.nome, err)
			}
			iguais(t, c.Name+"/"+b.nome, rec, b.want)
			iguais(t, c.Name+"/"+b.nome+" (Must)", v4.MustDecodeChannel(enc, n, b.bound, 0), b.want)
		}
		for _, s := range []struct {
			nome string
			hex  string
			want []float64
		}{{"v4seek", c.V4Seek, c.V4SeekDec}, {"v4seekalta", c.V4SeekAlta, c.V4SeekAltaDec}} {
			enc := vectors.Hex(s.hex)
			rec, err := v4.DecodeChannelSeek(enc, n, c.Keyframe, c.Bound, 0)
			if err != nil {
				t.Fatalf("%s/%s: %v", c.Name, s.nome, err)
			}
			iguais(t, c.Name+"/"+s.nome, rec, s.want)
			iguais(t, c.Name+"/"+s.nome+" (Must)", v4.MustDecodeChannelSeek(enc, n, c.Keyframe, c.Bound, 0), s.want)
			// GOP a GOP = fatia do canal inteiro
			for g := 0; g < v4.NumBlocks(n, c.Keyframe); g++ {
				gop, err := v4.DecodeGOPSeek(enc, g, c.Keyframe, n, c.Bound, 0)
				if err != nil {
					t.Fatalf("%s/%s GOP %d: %v", c.Name, s.nome, g, err)
				}
				iguais(t, c.Name+"/"+s.nome+" GOP", gop, s.want[g*c.Keyframe:min((g+1)*c.Keyframe, n)])
			}
		}
		// a garantia do formato, medida: o canal conferido cumpre o bound pela letra
		for i, v := range c.Data {
			if e := math.Abs(v - c.V4GarDec[i]); !(e <= c.Bound) {
				t.Fatalf("%s/v4gar: amostra %d com erro %g > bound %g", c.Name, i, e, c.Bound)
			}
		}
	}
}

// Índice: serializa, lê de volta, e a consulta com poda responde o mesmo que
// a varredura da reconstrução inteira.
func TestIndiceEConsulta(t *testing.T) {
	for _, c := range vectors.Load() {
		n := len(c.Data)
		enc := vectors.Hex(c.V4Seek)
		ix, rec, err := v4.BuildIndex(enc, n, c.Keyframe, c.Bound)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		ix2, err := v4.DecodeIndex(ix.Encode())
		if err != nil {
			t.Fatalf("%s: índice não relê: %v", c.Name, err)
		}
		for g := range ix.Kmin {
			if ix.Kmin[g] != ix2.Kmin[g] || ix.Kmax[g] != ix2.Kmax[g] {
				t.Fatalf("%s: índice mudou na ida e volta, GOP %d", c.Name, g)
			}
		}
		lo, hi := rec[0], rec[0]
		for _, v := range rec {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		for _, q := range []float64{0.1, 0.5, 0.9, 0.99} {
			thr := lo + q*(hi-lo)
			res, err := v4.Query(enc, ix2, n, c.Keyframe, c.Bound, c.Bound, thr, math.Inf(1))
			if err != nil {
				t.Fatalf("%s: consulta: %v", c.Name, err)
			}
			var def, pos []int
			for i, v := range rec {
				switch {
				case v-c.Bound > thr:
					def = append(def, i)
				case v+c.Bound > thr:
					pos = append(pos, i)
				}
			}
			if !mesmos(def, res.Definite) || !mesmos(pos, res.Possible) {
				t.Fatalf("%s q=%.2f: poda mudou a resposta (def %d/%d, poss %d/%d)",
					c.Name, q, len(res.Definite), len(def), len(res.Possible), len(pos))
			}
			// soundness contra o original: garantido-dentro está dentro,
			// e quem ficou de fora das duas listas está fora
			marca := make([]byte, n)
			for _, i := range res.Definite {
				marca[i] = 1
			}
			for _, i := range res.Possible {
				marca[i] = 2
			}
			tol := c.Bound * 1e-9 // folga de arredondamento do pacote sem conferência
			for i, v := range c.Data {
				if marca[i] == 1 && !(v > thr-tol) {
					t.Fatalf("%s: amostra %d dada como dentro e o original %g ≤ %g", c.Name, i, v, thr)
				}
				if marca[i] == 0 && v > thr+tol {
					t.Fatalf("%s: amostra %d dada como fora e o original %g > %g", c.Name, i, v, thr)
				}
			}
		}
	}
}

func mesmos(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Stream adulterado: o decodificador estrito nunca entra em pânico, nunca
// trava, e nunca devolve "ok" com a reconstrução original para bytes trocados.
func TestAdulterado(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	aceitos, total := 0, 0
	fim := time.Now().Add(20 * time.Second)
	for _, c := range vectors.Load() {
		n := len(c.Data)
		orig := vectors.Hex(c.V4Seek)
		for trial := 0; trial < 300 && time.Now().Before(fim); trial++ {
			enc := append([]byte(nil), orig...)
			switch trial % 4 {
			case 0: // um bit
				enc[r.Intn(len(enc))] ^= 1 << uint(r.Intn(8))
			case 1: // truncado
				enc = enc[:r.Intn(len(enc))]
			case 2: // lixo no fim
				enc = append(enc, byte(r.Intn(256)))
			case 3: // um byte qualquer
				enc[r.Intn(len(enc))] = byte(r.Intn(256))
			}
			if string(enc) == string(orig) {
				continue
			}
			total++
			rec, err := v4.DecodeChannelSeek(enc, n, c.Keyframe, c.Bound, 0)
			if err != nil {
				continue
			}
			aceitos++
			igual := len(rec) == len(c.V4SeekDec)
			for i := 0; igual && i < len(rec); i++ {
				igual = math.Float64bits(rec[i]) == math.Float64bits(c.V4SeekDec[i])
			}
			if igual && trial%4 != 0 && trial%4 != 3 {
				t.Fatalf("%s: stream truncado/estendido aceito com a mesma reconstrução", c.Name)
			}
		}
		// parâmetros absurdos do manifest não derrubam nem alocam o mundo. (n um
		// pouco maior que o real pode passar: um range coder não sabe quantos
		// símbolos tem — n é autenticado pelo manifest, não pelo stream.)
		for _, p := range []struct{ n, kf int }{{-1, 10}, {n, 0}, {math.MaxInt, 10}, {n + 5*c.Keyframe, c.Keyframe}, {n, 1 << 30}} {
			if _, err := v4.DecodeChannelSeek(orig, p.n, p.kf, c.Bound, 0); err == nil && (p.n != n) {
				t.Fatalf("%s: n=%d keyframe=%d aceito", c.Name, p.n, p.kf)
			}
		}
		for _, b := range []float64{0, -1, math.NaN(), math.Inf(1)} {
			if _, err := v4.DecodeChannelSeek(orig, n, c.Keyframe, b, 0); err == nil {
				t.Fatalf("%s: bound=%g aceito", c.Name, b)
			}
		}
	}
	// A integridade é do SHA-256 do manifest, não do decodificador: um bit
	// trocado pode decodificar para OUTRA série válida. O que se exige aqui é
	// só que o decodificador se comporte.
	t.Logf("%d streams adulterados, %d decodificaram sem erro (pegos pelo hash, não pelo decoder)", total, aceitos)
}
