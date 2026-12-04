package tubeverify

import (
	"bufio"
	"compress/gzip"
	"io"
	"os"
	"strconv"
	"strings"
)

// ReadColumn lê a coluna col (separada por vírgula) de um texto, pulando as
// linhas em que ela não é um número (cabeçalho, comentário).
func ReadColumn(r io.Reader, col int) ([]float64, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var out []float64
	for sc.Scan() {
		f := strings.Split(sc.Text(), ",")
		if col >= len(f) {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(f[col]), 64)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	return out, sc.Err()
}

// LoadColumn abre um CSV (ou .csv.gz) e lê uma coluna. col < 0 tenta as
// colunas 0 a 3 e fica com a primeira que tiver números.
func LoadColumn(path string, col int) ([]float64, error) {
	ler := func(c int) ([]float64, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		var r io.Reader = f
		if strings.HasSuffix(path, ".gz") {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return nil, err
			}
			defer gz.Close()
			r = gz
		}
		return ReadColumn(r, c)
	}
	if col >= 0 {
		return ler(col)
	}
	var data []float64
	var err error
	for c := 0; c < 4 && len(data) == 0; c++ {
		if data, err = ler(c); err != nil {
			return nil, err
		}
	}
	return data, nil
}
