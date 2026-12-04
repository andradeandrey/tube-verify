# tube-verify

Formato, decodificador e verificador dos pacotes TUBE: séries temporais
comprimidas com erro máximo por amostra (±ε) que qualquer pessoa confere sem
confiar em quem comprimiu.

Este repositório é a parte aberta. Ele lê, reconstrói, consulta e confere
pacotes; não comprime. Não importa nenhum código fechado.

## O pacote

| arquivo | o que é |
|---|---|
| `<nome>.v4s` | stream: blocos (GOPs) independentes, decodificáveis isoladamente |
| `<nome>.idx` | índice: mínimo e máximo da reconstrução por bloco |
| `<nome>.manifest.json` | n, ε, tamanho do bloco e SHA-256 dos dois arquivos |
| `<nome>.recibo.json` | opcional: entrada assinada de um razão GIRDER que sela o manifest |

## As provas

1. **integridade** — os SHA-256 do stream e do índice batem com o manifest;
2. **índice honesto** — o índice é refeito da decodificação e comparado byte a byte;
3. **bound cumprido** — `max|original − reconstrução| ≤ ε`, só com os originais em mãos.

Cada prova sai em um de três estados: passou, falhou, não conferido. Não
conferido não é aprovado. Com recibo, conferem-se ainda o hash do manifest, a
assinatura Ed25519, a inclusão na árvore de Merkle (RFC 9162) e, se a chave
pública veio de fora do recibo, a autoria.

## Uso

    go install github.com/andradeandrey/tube-verify/cmd/tube-verify@latest

    tube-verify verify   x.manifest.json [originais.csv] [--col N] [--recibo x.recibo.json --pub HEX]
    tube-verify recon    x.manifest.json [--de A --ate B]
    tube-verify consulta x.manifest.json --acima X | --abaixo X | --entre A,B

`consulta` responde em três valores por amostra — dentro com certeza,
indecidível a este ε, fora com certeza — decodificando só os blocos que o
índice não resolve.

Como biblioteca: `tubeverify.Verify`, `Recon`, `ReconFaixa`, `Consulta`,
`VerifyRecibo`; o formato de baixo nível está em `v4/`. Entrada malformada
devolve erro, nunca pânico.

No navegador: `GOOS=js GOARCH=wasm go build -o tube-verify.wasm ./wasm`.

## Limites

- Só o formato v4 (um canal por pacote).
- Sem os originais, ε é afirmação de quem comprimiu.
- O carimbo de tempo do recibo é coberto pela assinatura, mas o relógio é o do produtor.

`vectors/` traz vetores de teste: qualquer implementação que os reproduza
decodifica o formato.

## Licença

Apache-2.0. Veja `LICENSE`.
