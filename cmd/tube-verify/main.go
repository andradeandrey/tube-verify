// tube-verify — confere, reconstrói e consulta um pacote TUBE sem confiar em
// quem o produziu.
//
//	tube-verify verify   <manifest> [originais.csv[.gz]] [--col N] [--recibo F] [--pub HEX|arquivo] [--json]
//	tube-verify recon    <manifest> <saida.csv> [--de A --ate B]
//	tube-verify consulta <manifest> (--acima X | --abaixo X | --entre A,B) [--lista]
//	tube-verify limiar   <manifest> --theta X [--lista]
//
// limiar responde EXATO "original ≤ X" para um limiar declarado no pacote
// (tube pack --limiar), em corridas de amostras; consulta responde a qualquer
// intervalo, em três valores, dentro do ε.
//
// Código de saída: 0 nenhuma prova falhou, 1 alguma falhou, 2 uso errado.
// "Não conferido" não é falha e não é aprovação: aparece no relatório.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tubeverify "github.com/andradeandrey/tube-verify"
)

func morre(code int, a ...any) {
	fmt.Fprintln(os.Stderr, a...)
	os.Exit(code)
}

// pacote lê o manifest e as peças (a máscara de lacunas e o remendo de
// limiares, se declarados). Os nomes do manifest são procurados como
// estão e, se não existirem, ao lado do manifest.
func pacote(path string, comIndice bool) (mj []byte, m tubeverify.Manifest, stream, index, lac, lim []byte) {
	mj, err := os.ReadFile(path)
	if err != nil {
		morre(1, "erro lendo manifest:", err)
	}
	if m, err = tubeverify.ParseManifest(mj); err != nil {
		morre(1, err)
	}
	le := func(nome string) []byte {
		b, err := os.ReadFile(nome)
		if err != nil {
			b, err = os.ReadFile(filepath.Join(filepath.Dir(path), filepath.Base(nome)))
		}
		if err != nil {
			morre(1, "erro lendo", nome, ":", err)
		}
		return b
	}
	stream = le(m.Stream)
	if comIndice {
		index = le(m.Index)
	}
	if m.TemLacunas() {
		lac = le(m.Lacunas)
	}
	if m.TemLimiares() {
		lim = le(m.Remendo)
	}
	return
}

func imprime(rel tubeverify.Relatorio) {
	marca := map[tubeverify.Estado]string{tubeverify.Passou: "✓", tubeverify.Falhou: "✗", tubeverify.NaoConferido: "—"}
	for _, p := range rel.Provas {
		fmt.Printf("  %s %-20s %s\n", marca[p.Estado], p.Nome, p.Detalhe)
	}
}

// flagsDepois separa os argumentos posicionais das flags, em qualquer ordem.
func flagsDepois(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for len(args) > 0 {
		fs.Parse(args)
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	return pos
}

func cmdVerify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	col := fs.Int("col", -1, "coluna do CSV de originais (-1: a primeira com números)")
	recibo := fs.String("recibo", "", "arquivo de recibo (.recibo.json)")
	pub := fs.String("pub", "", "chave pública Ed25519 do produtor: hex ou arquivo")
	comoJSON := fs.Bool("json", false, "relatório em JSON")
	pos := flagsDepois(fs, args)
	if len(pos) < 1 {
		morre(2, "uso: tube-verify verify <manifest> [originais.csv] [--col N] [--recibo F] [--pub HEX|arquivo] [--json]")
	}
	mj, m, stream, index, lac, lim := pacote(pos[0], true)
	var orig []float64
	if len(pos) > 1 {
		var err error
		if orig, err = tubeverify.LoadColumn(pos[1], *col); err != nil || len(orig) == 0 {
			morre(1, "erro lendo originais:", err)
		}
	}
	rel := tubeverify.VerifyLim(m, stream, index, lac, lim, orig)
	var relRecibo *tubeverify.Relatorio
	if *recibo != "" {
		rb, err := os.ReadFile(*recibo)
		if err != nil {
			morre(1, "erro lendo recibo:", err)
		}
		rc, err := tubeverify.ParseRecibo(rb)
		if err != nil {
			morre(1, err)
		}
		chave := *pub
		if b, err := os.ReadFile(chave); chave != "" && err == nil {
			chave = strings.TrimSpace(string(b))
		}
		r := tubeverify.VerifyRecibo(mj, rc, chave)
		relRecibo = &r
	}
	ok := rel.OK && (relRecibo == nil || relRecibo.OK)
	if *comoJSON {
		out, _ := json.MarshalIndent(map[string]any{"ok": ok, "pacote": rel, "recibo": relRecibo}, "", "  ")
		fmt.Println(string(out))
	} else {
		bound, _ := m.Promessa()
		fmt.Printf("pacote %s: %d amostras em %d GOPs, ε=±%g\n", m.Name, m.N, rel.GOPs, bound)
		if m.TemLacunas() {
			fmt.Printf("  %d válidas, %d lacunas (o bound vale nas válidas)\n", m.NValidas, m.N-m.NValidas)
		}
		if m.TemLimiares() {
			fmt.Printf("  limiares exatos (decisão \"≤ θ\"): %v\n", m.Limiares)
		}
		imprime(rel)
		if relRecibo != nil {
			fmt.Println("recibo:")
			imprime(*relRecibo)
		}
		if ok {
			fmt.Println("\nVEREDITO: VERIFICADO (nenhuma prova falhou; veja as não conferidas)")
		} else {
			fmt.Println("\nVEREDITO: FALHOU")
		}
	}
	if !ok {
		os.Exit(1)
	}
}

func cmdRecon(args []string) {
	fs := flag.NewFlagSet("recon", flag.ExitOnError)
	de := fs.Int("de", 0, "primeira amostra")
	ate := fs.Int("ate", -1, "uma depois da última (-1: até o fim)")
	pos := flagsDepois(fs, args)
	if len(pos) < 2 {
		morre(2, "uso: tube-verify recon <manifest> <saida.csv> [--de A --ate B]")
	}
	_, m, stream, _, lac, lim := pacote(pos[0], false)
	if *ate < 0 {
		*ate = m.N
	}
	rec, err := tubeverify.ReconFaixaLim(m, stream, lac, lim, *de, *ate)
	if err != nil {
		morre(1, "erro:", err)
	}
	var b bytes.Buffer
	for _, v := range rec {
		b.WriteString(strconv.FormatFloat(v, 'g', 17, 64))
		b.WriteByte('\n')
	}
	if err := os.WriteFile(pos[1], b.Bytes(), 0o644); err != nil {
		morre(1, "erro escrevendo:", err)
	}
	fmt.Printf("%d amostras [%d, %d) -> %s\n", len(rec), *de, *ate, pos[1])
}

func cmdConsulta(args []string) {
	fs := flag.NewFlagSet("consulta", flag.ExitOnError)
	acima := fs.String("acima", "", "original > X")
	abaixo := fs.String("abaixo", "", "original < X")
	entre := fs.String("entre", "", "A,B: A < original < B")
	lista := fs.Bool("lista", false, "imprime os índices das amostras")
	pos := flagsDepois(fs, args)
	if len(pos) < 1 {
		morre(2, "uso: tube-verify consulta <manifest> (--acima X | --abaixo X | --entre A,B) [--lista]")
	}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			morre(2, "número inválido:", s)
		}
		return v
	}
	lo, hi := math.Inf(-1), math.Inf(1)
	switch {
	case *acima != "":
		lo = num(*acima)
	case *abaixo != "":
		hi = num(*abaixo)
	case *entre != "":
		ab := strings.Split(*entre, ",")
		if len(ab) != 2 {
			morre(2, "--entre A,B")
		}
		lo, hi = num(ab[0]), num(ab[1])
	default:
		morre(2, "diga o intervalo: --acima, --abaixo ou --entre")
	}
	_, m, stream, index, lac, lim := pacote(pos[0], true)
	// a consulta só vale o que vale o índice: confere antes de responder
	if rel := tubeverify.VerifyLim(m, stream, index, lac, lim, nil); !rel.OK {
		imprime(rel)
		morre(1, "pacote não confere: consulta recusada")
	}
	res, err := tubeverify.ConsultaLac(m, stream, index, lac, lo, hi)
	if err != nil {
		morre(1, "erro:", err)
	}
	fora := m.NStream() - len(res.Definite) - len(res.Possible)
	fmt.Printf("original em (%g, %g), %d amostras:\n", lo, hi, m.N)
	fmt.Printf("  dentro, garantido   %d\n", len(res.Definite))
	fmt.Printf("  indecidível         %d\n", len(res.Possible))
	fmt.Printf("  fora, garantido     %d\n", fora)
	if m.TemLacunas() {
		fmt.Printf("  lacunas (sem valor) %d\n", m.N-m.NStream())
	}
	fmt.Printf("  GOPs decodificados  %d de %d (%d de %d bytes)\n",
		res.BlocksTouched, res.BlocksTotal, res.BytesTouched, res.BytesTotal)
	if *lista {
		for _, i := range res.Definite {
			fmt.Printf("%d\tdentro\n", i)
		}
		for _, i := range res.Possible {
			fmt.Printf("%d\tindecidível\n", i)
		}
	}
}

func cmdLimiar(args []string) {
	fs := flag.NewFlagSet("limiar", flag.ExitOnError)
	theta := fs.String("theta", "", "limiar declarado no pacote")
	lista := fs.Bool("lista", false, "imprime as corridas [início, fim]")
	pos := flagsDepois(fs, args)
	if len(pos) < 1 || *theta == "" {
		morre(2, "uso: tube-verify limiar <manifest> --theta X [--lista]")
	}
	th, err := strconv.ParseFloat(strings.TrimSpace(*theta), 64)
	if err != nil {
		morre(2, "número inválido:", *theta)
	}
	_, m, stream, index, lac, lim := pacote(pos[0], true)
	if rel := tubeverify.VerifyLim(m, stream, index, lac, lim, nil); !rel.OK {
		imprime(rel)
		morre(1, "pacote não confere: resposta recusada")
	}
	ind, err := tubeverify.Indicador(m, stream, lac, lim, th)
	if err != nil {
		morre(1, "erro:", err)
	}
	var corr [][2]int
	n := 0
	for i := 0; i < len(ind); i++ {
		if !ind[i] {
			continue
		}
		j := i
		for j+1 < len(ind) && ind[j+1] {
			j++
		}
		corr = append(corr, [2]int{i, j})
		n += j - i + 1
		i = j
	}
	fmt.Printf("original ≤ %g, EXATO (limiar declarado), %d amostras:\n", th, m.N)
	fmt.Printf("  amostras  %d\n  corridas  %d\n", n, len(corr))
	if *lista {
		for _, c := range corr {
			fmt.Printf("%d\t%d\n", c[0], c[1])
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		morre(2, "uso: tube-verify verify|recon|consulta|limiar … (veja o cabeçalho de cmd/tube-verify/main.go)")
	}
	switch os.Args[1] {
	case "verify":
		cmdVerify(os.Args[2:])
	case "recon":
		cmdRecon(os.Args[2:])
	case "consulta":
		cmdConsulta(os.Args[2:])
	case "limiar":
		cmdLimiar(os.Args[2:])
	default:
		morre(2, "comando desconhecido:", os.Args[1])
	}
}
