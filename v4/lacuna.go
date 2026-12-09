package v4

import (
	"encoding/binary"
	"fmt"
)

// Máscara de lacunas: o fluxo LATERAL de um pacote com amostras faltando.
//
// O stream v4 carrega só as amostras válidas, em sequência (o preditor
// atravessa a lacuna sem reinício). A máscara diz, SEM PERDA, onde estavam as
// lacunas na série original: corridas alternadas válido/lacuna, a primeira
// sempre de válidas (pode ter comprimento 0), cada corrida como varint pelo
// range coder deste pacote, com modelo próprio para corrida válida e para
// corrida de lacuna. Toda corrida depois da primeira tem comprimento ≥ 1 e
// viaja como comprimento − 1.
//
//	[versão 1 B = 1] + uvarint(n) + range coder(corridas)
//
// O n viaja na própria máscara: sem ele, um range coder pode decodificar uma
// corrida a mais sem consumir byte, e um manifest com n maior "acharia" uma
// lacuna que ninguém codificou.
//
// Uma série sem lacuna não tem máscara: o pacote é byte a byte o de antes.
const LacunaVersao = 1

// EncodeLacunas codifica a máscara (true = amostra válida).
func EncodeLacunas(valida []bool) []byte {
	e := NewRCEncoder()
	mv, ml := NewModels(false), NewModels(false)
	i, primeira := 0, true
	for i < len(valida) {
		j := i
		for j < len(valida) && valida[j] {
			j++
		}
		if primeira {
			mv.PutU(e, uint64(j-i))
			primeira = false
		} else {
			mv.PutU(e, uint64(j-i-1))
		}
		if j == len(valida) {
			break
		}
		k := j
		for k < len(valida) && !valida[k] {
			k++
		}
		ml.PutU(e, uint64(k-j-1))
		i = k
	}
	out := binary.AppendUvarint([]byte{LacunaVersao}, uint64(len(valida)))
	return append(out, e.Finish()...)
}

// DecodeLacunas decodifica a máscara de uma série de n amostras e devolve
// também quantas são válidas. Dado não confiável: erro, nunca pânico.
func DecodeLacunas(b []byte, n int) (valida []bool, nValidas int, err error) {
	defer guarda(&err)
	if n < 0 || n > MaxSamples {
		return nil, 0, fmt.Errorf("%w: n=%d", ErrCorrupt, n)
	}
	if len(b) < 1 || b[0] != LacunaVersao {
		return nil, 0, fmt.Errorf("%w: máscara de lacunas com versão desconhecida", ErrCorrupt)
	}
	hn, k := binary.Uvarint(b[1:])
	if k <= 0 || hn != uint64(n) {
		return nil, 0, fmt.Errorf("%w: a máscara é de %d amostras e o manifest diz %d", ErrCorrupt, hn, n)
	}
	d := NewRCDecoder(b[1+k:])
	mv, ml := NewModels(false), NewModels(false)
	valida = make([]bool, 0, capInicial(n))
	primeira := true
	for len(valida) < n {
		u := mv.GetU(d)
		if !primeira {
			u++
		}
		primeira = false
		if d.bad || u > uint64(n-len(valida)) {
			return nil, 0, fmt.Errorf("%w: corrida de válidas passa do fim", ErrCorrupt)
		}
		for range u {
			valida = append(valida, true)
		}
		nValidas += int(u)
		if len(valida) == n {
			break
		}
		g := ml.GetU(d) + 1
		if d.bad || g > uint64(n-len(valida)) {
			return nil, 0, fmt.Errorf("%w: corrida de lacunas passa do fim", ErrCorrupt)
		}
		for range g {
			valida = append(valida, false)
		}
	}
	if !d.consumiuTudo() {
		return nil, 0, fmt.Errorf("%w: sobram ou faltam bytes no fim da máscara", ErrCorrupt)
	}
	return valida, nValidas, nil
}
