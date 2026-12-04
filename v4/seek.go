package v4

import "encoding/binary"

func MustDecodeSeekBlock(blk []byte, bn int, step float64, useBin bool, period float64) []float64 {
	ms := NewModels(useBin)
	dec := NewRCDecoder(blk)
	return DecodeSegment(ms, dec, nil, 0, bn, step, period)
}

func MustDecodeChannelSeek(data []byte, n, keyframe int, bound float64, period float64) []float64 {
	step := 2 * bound
	useBin := data[0]&0x80 != 0
	out := make([]float64, 0, n)
	off := 1
	for len(out) < n {
		l, m := binary.Uvarint(data[off:])
		off += m
		blk := data[off : off+int(l)]
		off += int(l)
		bn := min(keyframe, n-len(out))
		if data[0]&AltaBit != 0 { // ordem alta com seek (codec4h.go)
			out = append(out, MustDecodeSeekBlockAlta(blk, bn, step, useBin)...)
			continue
		}
		out = append(out, MustDecodeSeekBlock(blk, bn, step, useBin, period)...)
	}
	return out
}

// MustDecodeGOPSeek decodifica só o GOP g — pula prefixos sem decodificar.
func MustDecodeGOPSeek(data []byte, g, keyframe, n int, bound float64, period float64) []float64 {
	useBin := data[0]&0x80 != 0
	off := 1
	var blk []byte
	for i := 0; i <= g; i++ {
		l, m := binary.Uvarint(data[off:])
		off += m
		blk = data[off : off+int(l)]
		off += int(l)
	}
	bn := min(keyframe, n-g*keyframe)
	if data[0]&AltaBit != 0 {
		return MustDecodeSeekBlockAlta(blk, bn, 2*bound, useBin)
	}
	return MustDecodeSeekBlock(blk, bn, 2*bound, useBin, period)
}
