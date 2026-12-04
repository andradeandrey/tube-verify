package v4

import (
	"bytes"
	"encoding/binary"
	"math"
)

type Index struct {
	Kmin, Kmax []int64 // por GOP, na grade step = 2*bound
}

// MustBuildIndex decodifica o stream uma vez (custo do lado de quem grava)
// e resume cada GOP em (kmin, kmax). Blocos são independentes: o resumo por
// fatia do decode inteiro é idêntico ao decode bloco a bloco.
//
// Quem JÁ tem a reconstrução em mãos — todo produtor tem, o encoder a produz —
// deve chamar BuildIndexFromRec e não pagar o decode de novo.
func MustBuildIndex(data []byte, n, keyframe int, bound, period float64) *Index {
	if period != 0 {
		panic("índice por GOP: canal circular não suportado (min/max no círculo)")
	}
	return BuildIndexFromRec(MustDecodeChannelSeek(data, n, keyframe, bound, period), keyframe, bound)
}

// BuildIndexFromRec resume a reconstrução em (kmin, kmax) por GOP sem
// decodificar nada. Como a reconstrução vive na grade ε (rec = k·step), o
// floor/ceil é exato e a divisão vira multiplicação pelo recíproco.
func BuildIndexFromRec(rec []float64, keyframe int, bound float64) *Index {
	n := len(rec)
	inv := 1 / (2 * bound)
	nb := (n + keyframe - 1) / keyframe
	ix := &Index{Kmin: make([]int64, nb), Kmax: make([]int64, nb)}
	for g := 0; g < nb; g++ {
		s := rec[g*keyframe : min((g+1)*keyframe, n)]
		lo, hi := s[0], s[0]
		for _, v := range s[1:] {
			if v < lo {
				lo = v
			} else if v > hi {
				hi = v
			}
		}
		ix.Kmin[g] = int64(math.Floor(lo * inv))
		ix.Kmax[g] = int64(math.Ceil(hi * inv))
	}
	return ix
}

// encode serializa em varint delta: uvarint(nb), depois por bloco
// varint(Δkmin) + uvarint(kmax−kmin). Tipicamente 2–4 B por GOP.
func (ix *Index) Encode() []byte {
	tmp := make([]byte, binary.MaxVarintLen64)
	var out bytes.Buffer
	n := binary.PutUvarint(tmp, uint64(len(ix.Kmin)))
	out.Write(tmp[:n])
	var prev int64
	for g := range ix.Kmin {
		n = binary.PutVarint(tmp, ix.Kmin[g]-prev)
		out.Write(tmp[:n])
		n = binary.PutUvarint(tmp, uint64(ix.Kmax[g]-ix.Kmin[g]))
		out.Write(tmp[:n])
		prev = ix.Kmin[g]
	}
	return out.Bytes()
}

func MustDecodeIndex(b []byte) *Index {
	r := bytes.NewReader(b)
	nb, err := binary.ReadUvarint(r)
	if err != nil {
		panic(err)
	}
	ix := &Index{Kmin: make([]int64, nb), Kmax: make([]int64, nb)}
	var prev int64
	for g := range ix.Kmin {
		d, err := binary.ReadVarint(r)
		if err != nil {
			panic(err)
		}
		w, err := binary.ReadUvarint(r)
		if err != nil {
			panic(err)
		}
		ix.Kmin[g] = prev + d
		ix.Kmax[g] = ix.Kmin[g] + int64(w)
		prev = ix.Kmin[g]
	}
	return ix
}

type QueryResult struct {
	Definite, Possible []int // índices de amostra, em ordem
	BlocksTouched      int   // blocos decodificados
	BlocksTotal        int
	BytesTouched       int // bytes de payload decodificados
	BytesTotal         int // tamanho do stream v4s
}

// MustQuery responde "quais amostras têm orig no intervalo aberto (lo, hi)?"
// tocando só os blocos que o índice não consegue podar. lo=−Inf ou hi=+Inf
// dão as queries de threshold. Anda pelos prefixos de tamanho (o mecanismo de
// seek existente) e decodifica apenas blocos candidatos.
func MustQuery(data []byte, ix *Index, n, keyframe int, bound, lo, hi float64) QueryResult {
	step := 2 * bound
	useBin := data[0]&0x80 != 0
	res := QueryResult{BlocksTotal: len(ix.Kmin), BytesTotal: len(data)}
	off := 1
	for g := range ix.Kmin {
		l, m := binary.Uvarint(data[off:])
		off += m
		blk := data[off : off+int(l)]
		off += int(l)
		// poda: nenhum orig do bloco pode cair em (lo, hi)
		if float64(ix.Kmax[g])*step+bound <= lo || float64(ix.Kmin[g])*step-bound >= hi {
			continue
		}
		res.BlocksTouched++
		res.BytesTouched += len(blk)
		bn := min(keyframe, n-g*keyframe)
		rec := MustDecodeSeekBlock(blk, bn, step, useBin, 0)
		for i, v := range rec {
			si := g*keyframe + i
			switch {
			case v-bound > lo && v+bound < hi:
				res.Definite = append(res.Definite, si)
			case v+bound > lo && v-bound < hi:
				res.Possible = append(res.Possible, si)
			}
		}
	}
	return res
}
