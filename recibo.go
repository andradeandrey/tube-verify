package tubeverify

// recibo.go — o recibo de um pacote: a entrada do livro-razão que o selou.
//
// O manifest diz O QUE foi comprimido e com que bound. O recibo diz QUEM
// afirmou isso, QUANDO, e prova que a afirmação está num registro append-only
// que não foi reescrito:
//
//	entrada      {seq, prev, kind, ref, payload_sha256, summary, t_plumb, …}
//	             payload_sha256 = SHA-256 do arquivo de manifest
//	hash         SHA-256 da entrada (forma canônica: JSON na ordem dos campos)
//	sig          Ed25519(chave do produtor, hash)
//	inclusão     prova de Merkle (RFC 9162) de que a entrada está na árvore
//	checkpoint   cabeça da árvore assinada (formato C2SP signed-note)
//
// O que o recibo NÃO prova: que o dado comprimido é verdadeiro, nem que o
// bound foi cumprido — isso é a prova 3 do Verify, e exige os originais. Ele
// prova autoria, integridade e ordem. A confiança mora em como a chave
// pública chegou até quem verifica: uma chave lida do próprio recibo só prova
// que o recibo é coerente consigo mesmo.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// EntradaCore são os campos assinados, na ordem em que entram no hash.
type EntradaCore struct {
	Seq        int             `json:"seq"`
	Prev       string          `json:"prev"`
	Kind       string          `json:"kind"`
	Ref        string          `json:"ref"`
	PayloadSHA string          `json:"payload_sha256,omitempty"`
	Summary    json.RawMessage `json:"summary,omitempty"`
	TPlumb     json.RawMessage `json:"t_plumb,omitempty"`
	Parents    []string        `json:"parents,omitempty"`
	Branch     string          `json:"branch,omitempty"`
}

type Entrada struct {
	EntradaCore
	Hash string `json:"hash"`
	Sig  string `json:"sig"`
}

// HashEntrada é o hash canônico: SHA-256 do JSON dos campos assinados.
func HashEntrada(c EntradaCore) []byte {
	b, _ := json.Marshal(c)
	h := sha256.Sum256(b)
	return h[:]
}

type Inclusao struct {
	Seq   int      `json:"seq"`
	Size  int      `json:"size"`
	Proof []string `json:"proof"` // base64, ordem do RFC 9162
}

type Recibo struct {
	V          int       `json:"v"`
	Entrada    Entrada   `json:"entrada"`
	Pub        string    `json:"pub,omitempty"` // Ed25519 em hex — informativa
	Inclusao   *Inclusao `json:"inclusao,omitempty"`
	Checkpoint string    `json:"checkpoint,omitempty"`
}

func ParseRecibo(b []byte) (Recibo, error) {
	var r Recibo
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("recibo inválido: %w", err)
	}
	if r.V != 1 {
		return r, fmt.Errorf("recibo de versão %d: este verificador lê a versão 1", r.V)
	}
	return r, nil
}

// VerifyRecibo confere o recibo contra o arquivo de manifest. pubConfiada é a
// chave pública do produtor obtida FORA do recibo (hex); vazia ⇒ usa a do
// próprio recibo e o relatório diz que a autoria não foi conferida.
func VerifyRecibo(manifest []byte, rc Recibo, pubConfiada string) Relatorio {
	r := Relatorio{OK: true}
	e := rc.Entrada

	r.add("recibo do manifest", se(e.PayloadSHA == SHA256Hex(manifest)),
		"o SHA-256 do manifest é o que a entrada selou")

	h := HashEntrada(e.EntradaCore)
	r.add("entrada íntegra", se(hex.EncodeToString(h) == e.Hash),
		fmt.Sprintf("entrada #%d [%s] %s: hash refeito dos campos assinados", e.Seq, e.Kind, e.Ref))

	pubHex, propria := strings.TrimSpace(pubConfiada), false
	if pubHex == "" {
		pubHex, propria = strings.TrimSpace(rc.Pub), true
	}
	pub, err := hex.DecodeString(pubHex)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		r.add("assinatura", Falhou, "sem chave pública Ed25519 válida para conferir")
		return r
	}
	sig, _ := hex.DecodeString(e.Sig)
	okSig := ed25519.Verify(pub, h, sig)
	switch {
	case !okSig:
		r.add("assinatura", Falhou, "a entrada não foi assinada por esta chave")
	case propria:
		r.add("assinatura", Passou, "confere com a chave que veio no próprio recibo")
		r.add("autoria", NaoConferido, "nenhuma chave pública de fora foi dada: o recibo só é coerente consigo mesmo")
	default:
		r.add("assinatura", Passou, "Ed25519 confere com a chave pública dada: "+pubHex[:16]+"…")
		r.add("autoria", Passou, "a chave veio de fora do recibo")
	}

	if rc.Inclusao == nil || rc.Checkpoint == "" {
		r.add("inclusão no razão", NaoConferido, "o recibo não traz prova de inclusão nem checkpoint")
	} else if det, err := confereInclusao(rc, pub, h); err != nil {
		r.add("inclusão no razão", Falhou, err.Error())
	} else {
		r.add("inclusão no razão", Passou, det)
	}

	if len(e.TPlumb) > 0 && string(e.TPlumb) != "null" {
		var t struct {
			T     string  `json:"t_corrigido"`
			Delta float64 `json:"delta_us"`
		}
		if json.Unmarshal(e.TPlumb, &t) == nil && t.T != "" {
			r.add("carimbo de tempo", NaoConferido,
				fmt.Sprintf("%s ± %.1f ms — coberto pela assinatura, mas o relógio é o do produtor", t.T, t.Delta/1000))
		}
	}
	return r
}

func confereInclusao(rc Recibo, pub ed25519.PublicKey, hashEntrada []byte) (string, error) {
	cp, err := parseCheckpoint([]byte(rc.Checkpoint), pub)
	if err != nil {
		return "", err
	}
	inc := rc.Inclusao
	if inc.Seq != rc.Entrada.Seq {
		return "", fmt.Errorf("a prova é da entrada #%d e o recibo é da #%d", inc.Seq, rc.Entrada.Seq)
	}
	if inc.Size != cp.size {
		return "", fmt.Errorf("a prova é para uma árvore de %d entradas e o checkpoint é de %d", inc.Size, cp.size)
	}
	var proof [][32]byte
	for _, s := range inc.Proof {
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(raw) != 32 {
			return "", errors.New("prova de inclusão malformada")
		}
		proof = append(proof, [32]byte(raw))
	}
	if err := verifyInclusion(inc.Seq, inc.Size, leafHash(hashEntrada), proof, cp.root); err != nil {
		return "", err
	}
	return fmt.Sprintf("entrada #%d está na árvore de %d entradas de %s (%d hashes de prova); cabeça assinada pela mesma chave",
		inc.Seq, inc.Size, cp.origin, len(proof)), nil
}

// ---- checkpoint: C2SP signed-note + tlog-checkpoint ----

type checkpoint struct {
	origin string
	size   int
	root   [32]byte
}

func keyHash(name string, alg byte, pub []byte) uint32 {
	h := sha256.New()
	h.Write([]byte(name))
	h.Write([]byte{'\n', alg})
	h.Write(pub)
	return binary.BigEndian.Uint32(h.Sum(nil)[:4])
}

// parseCheckpoint lê a nota e exige a assinatura Ed25519 (alg 0x01) de pub
// sobre o corpo. Outras linhas de assinatura (testemunhas, ML-DSA) são
// ignoradas aqui: não enfraquecem nem são conferidas.
func parseCheckpoint(raw []byte, pub ed25519.PublicKey) (checkpoint, error) {
	var cp checkpoint
	i := bytes.Index(raw, []byte("\n\n"))
	if i < 0 {
		return cp, errors.New("checkpoint sem linha em branco entre corpo e assinaturas")
	}
	body, sigs := raw[:i+1], raw[i+2:]
	ls := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	if len(ls) != 3 {
		return cp, errors.New("checkpoint precisa de origem, tamanho e raiz")
	}
	size, err := strconv.Atoi(ls[1])
	if err != nil || size < 0 || strconv.Itoa(size) != ls[1] {
		return cp, fmt.Errorf("tamanho inválido no checkpoint: %q", ls[1])
	}
	rb, err := base64.StdEncoding.DecodeString(ls[2])
	if err != nil || len(rb) != 32 {
		return cp, errors.New("raiz inválida no checkpoint")
	}
	cp = checkpoint{origin: ls[0], size: size, root: [32]byte(rb)}
	kh := keyHash(cp.origin, 0x01, pub)
	for _, ln := range strings.Split(string(sigs), "\n") {
		f := strings.Fields(strings.TrimPrefix(ln, "— "))
		if !strings.HasPrefix(ln, "— ") || len(f) != 2 || f[0] != cp.origin {
			continue
		}
		sb, err := base64.StdEncoding.DecodeString(f[1])
		if err != nil || len(sb) < 5 || binary.BigEndian.Uint32(sb[:4]) != kh {
			continue
		}
		if ed25519.Verify(pub, body, sb[4:]) {
			return cp, nil
		}
		return cp, errors.New("assinatura do checkpoint inválida")
	}
	return cp, errors.New("o checkpoint não tem assinatura desta chave")
}

// ---- árvore de Merkle do RFC 9162 ----

func leafHash(d []byte) [32]byte { return sha256.Sum256(append([]byte{0x00}, d...)) }

func nodeHash(l, r [32]byte) [32]byte {
	b := make([]byte, 0, 65)
	b = append(b, 0x01)
	b = append(b, l[:]...)
	b = append(b, r[:]...)
	return sha256.Sum256(b)
}

// verifyInclusion é o algoritmo do RFC 9162 §2.1.3.2: precisa da folha, do
// índice, do tamanho e da raiz — nunca do razão.
func verifyInclusion(index, size int, leaf [32]byte, proof [][32]byte, root [32]byte) error {
	if index < 0 || index >= size {
		return errors.New("índice fora da árvore")
	}
	fn, sn := uint64(index), uint64(size-1)
	r := leaf
	for _, p := range proof {
		if sn == 0 {
			return errors.New("prova de inclusão longa demais")
		}
		if fn&1 == 1 || fn == sn {
			r = nodeHash(p, r)
			if fn&1 == 0 {
				for fn&1 == 0 && fn != 0 {
					fn >>= 1
					sn >>= 1
				}
			}
		} else {
			r = nodeHash(r, p)
		}
		fn >>= 1
		sn >>= 1
	}
	if sn != 0 {
		return errors.New("prova de inclusão curta demais")
	}
	if r != root {
		return errors.New("a raiz refeita pela prova não é a do checkpoint")
	}
	return nil
}
