//go:build js && wasm

// O verificador no navegador: as mesmas provas do CLI, rodando na máquina de
// quem audita. Nenhum byte do pacote ou dos originais sai da página.
//
//	GOOS=js GOARCH=wasm go build -o tube-verify.wasm ./wasm
//
// Expõe em globalThis:
//
//	tubeVerify(manifest, stream, indice, originaisCSV|null, coluna, recibo|null, pubHex[, lacunas[, remendo]]) → JSON
//	tubeRecon(manifest, stream, de, ate[, lacunas[, remendo]]) → Float64Array | {erro}
//	tubeConsulta(manifest, stream, indice, lo, hi[, lacunas]) → JSON
//
// lacunas (Uint8Array, opcional) é a máscara <nome>.lac, obrigatória quando o
// manifest a declara. Na reconstrução, lacuna volta como NaN. remendo
// (Uint8Array, opcional) é o <nome>.lim dos limiares declarados, obrigatório
// quando o manifest o declara; passe null em lacunas se não houver máscara.
//
//	tubeBlocos(manifest, stream) → JSON (bytes por GOP)
//
// manifest, stream, indice, originaisCSV e recibo são Uint8Array.
package main

import (
	"bytes"
	"encoding/json"
	"math"
	"syscall/js"
	"unsafe"

	tubeverify "github.com/andradeandrey/tube-verify"
	"github.com/andradeandrey/tube-verify/v4"
)

func bytesDe(v js.Value) []byte {
	if v.IsNull() || v.IsUndefined() {
		return nil
	}
	b := make([]byte, v.Get("length").Int())
	js.CopyBytesToGo(b, v)
	return b
}

func jsonDe(x any) any {
	b, _ := json.Marshal(x)
	return string(b)
}

func erro(e error) any { return jsonDe(map[string]string{"erro": e.Error()}) }

// opcional: argumento i se veio (máscara de lacunas), senão nil.
func opcional(a []js.Value, i int) []byte {
	if len(a) <= i {
		return nil
	}
	return bytesDe(a[i])
}

func verify(_ js.Value, a []js.Value) any {
	mj := bytesDe(a[0])
	m, err := tubeverify.ParseManifest(mj)
	if err != nil {
		return erro(err)
	}
	var orig []float64
	if csv := bytesDe(a[3]); csv != nil {
		col := a[4].Int()
		for c := 0; c < 4 && len(orig) == 0; c++ {
			if col >= 0 {
				c = col
			}
			if orig, err = tubeverify.ReadColumn(bytes.NewReader(csv), c); err != nil {
				return erro(err)
			}
			if col >= 0 {
				break
			}
		}
		if orig == nil {
			orig = []float64{}
		}
	}
	out := map[string]any{"manifest": m, "pacote": tubeverify.VerifyLim(m, bytesDe(a[1]), bytesDe(a[2]), opcional(a, 7), opcional(a, 8), orig)}
	if rb := bytesDe(a[5]); rb != nil {
		rc, err := tubeverify.ParseRecibo(rb)
		if err != nil {
			return erro(err)
		}
		out["recibo"] = tubeverify.VerifyRecibo(mj, rc, a[6].String())
		out["entrada"] = rc.Entrada
	}
	return jsonDe(out)
}

func recon(_ js.Value, a []js.Value) any {
	m, err := tubeverify.ParseManifest(bytesDe(a[0]))
	if err != nil {
		return erro(err)
	}
	rec, err := tubeverify.ReconFaixaLim(m, bytesDe(a[1]), opcional(a, 4), opcional(a, 5), a[2].Int(), a[3].Int())
	if err != nil {
		return erro(err)
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(rec))), 8*len(rec))
	u8 := js.Global().Get("Uint8Array").New(len(raw))
	js.CopyBytesToJS(u8, raw)
	return js.Global().Get("Float64Array").New(u8.Get("buffer"))
}

func consulta(_ js.Value, a []js.Value) any {
	m, err := tubeverify.ParseManifest(bytesDe(a[0]))
	if err != nil {
		return erro(err)
	}
	lo, hi := a[3].Float(), a[4].Float()
	if a[3].IsNull() {
		lo = math.Inf(-1)
	}
	if a[4].IsNull() {
		hi = math.Inf(1)
	}
	res, err := tubeverify.ConsultaLac(m, bytesDe(a[1]), bytesDe(a[2]), opcional(a, 5), lo, hi)
	if err != nil {
		return erro(err)
	}
	return jsonDe(map[string]any{
		"dentro": len(res.Definite), "indecidivel": len(res.Possible),
		"fora":         m.N - len(res.Definite) - len(res.Possible),
		"gops_tocados": res.BlocksTouched, "gops": res.BlocksTotal,
	})
}

func blocos(_ js.Value, a []js.Value) any {
	m, err := tubeverify.ParseManifest(bytesDe(a[0]))
	if err != nil {
		return erro(err)
	}
	tam, err := v4.BlockSizes(bytesDe(a[1]), m.NStream(), m.Keyframe)
	if err != nil {
		return erro(err)
	}
	return jsonDe(tam)
}

func main() {
	g := js.Global()
	g.Set("tubeVerify", js.FuncOf(verify))
	g.Set("tubeRecon", js.FuncOf(recon))
	g.Set("tubeConsulta", js.FuncOf(consulta))
	g.Set("tubeBlocos", js.FuncOf(blocos))
	if cb := g.Get("tubePronto"); cb.Type() == js.TypeFunction {
		cb.Invoke()
	}
	select {}
}
