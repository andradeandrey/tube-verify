# tube-verify

Formato, decodificador e verificador dos pacotes TUBE: séries temporais
comprimidas com erro máximo por amostra (±ε) que qualquer pessoa confere sem
confiar em quem comprimiu.

[English](README.md)

Ele lê, reconstrói, consulta e confere pacotes; não comprime. Quem comprime é
o [tube](https://github.com/andradeandrey/tube), também aberto. Este
repositório não depende dele: quem confere não precisa do codificador.

## O pacote

| arquivo | o que é |
|---|---|
| `<nome>.v4s` | stream: blocos (GOPs) independentes, decodificáveis isoladamente |
| `<nome>.idx` | índice: mínimo e máximo da reconstrução por bloco |
| `<nome>.manifest.json` | n, ε, tamanho do bloco e SHA-256 dos dois arquivos |
| `<nome>.lac` | só se a série tem lacunas: máscara sem perda de onde estavam (corridas válido/lacuna) |
| `<nome>.lim` | só se há limiares declarados: remendo que deixa exata a decisão "valor ≤ θ" |
| `<nome>.recibo.json` | opcional: entrada assinada de um razão GIRDER que sela o manifest |

### Lacunas

Série com amostras faltando (NaN nos originais) vira pacote com máscara: o
stream e o índice levam só as amostras válidas, em sequência; `<nome>.lac`
diz, sem perda, onde estavam as lacunas; o manifest ganha `n_validas`,
`lacunas` e `lacunas_sha256` (`n` continua sendo o tamanho da série
original). O bound vale só nas válidas. Reconstrução devolve NaN na lacuna,
nunca um valor interpolado; consulta nunca responde com lacuna. Série sem
lacuna não tem máscara e o pacote é o mesmo de antes.

### Limiares exatos

O bound diz que a reconstrução está a ±ε do original, não de que lado de um
limiar ela cai. Perto do limiar, original e reconstrução podem ficar de lados
opostos, e todo alarme, alerta ou classe que dependa de "valor ≤ θ" muda.
Medido em dado real: com o mesmo ε, só mudando onde o erro
cai, 25 de 58 decisões de limiar viraram.

Quem comprime pode declarar os limiares (`tube pack --limiar -10,-20`). O
pacote ganha `<nome>.lim`, a lista das amostras que trocaram de lado, e o
manifest ganha `limiares`, `remendo` e `remendo_sha256`. Na reconstrução cada
uma dessas amostras vai para o limiar, do lado certo. Ela fica entre o original
e a reconstrução, então o bound continua valendo e a decisão "≤ θ" sai EXATA em
toda amostra. Custo medido: menos de 1% dos bits com um limiar. Stream e índice
não mudam.

## As provas

1. **integridade** — os SHA-256 do stream e do índice batem com o manifest;
2. **índice honesto** — o índice é refeito da decodificação e comparado byte a byte;
3. **bound cumprido** — `max|original − reconstrução| ≤ ε`, só com os originais em mãos.
   Com lacunas, também reprova amostra jogada fora (lacuna no pacote onde o
   original tem valor) e amostra inventada (valor onde o original é NaN).

Com lacunas há ainda a prova **lacunas**: a máscara decodifica e a contagem de
válidas bate com o manifest (o SHA dela entra na integridade).

Com limiares, a prova **limiares** confere que o remendo decodifica e traz os
limiares do manifest; o bound passa a ser conferido na reconstrução já
remendada; e **limiares exatos**, com os originais, exige que "≤ θ" dê o mesmo
em toda amostra válida. Um original adulterado dentro do ε mas do outro lado do
limiar passa no bound e falha aqui.

Cada prova sai em um de três estados: passou, falhou, não conferido. Não
conferido não é aprovado. Com recibo, conferem-se ainda o hash do manifest, a
assinatura Ed25519, a inclusão na árvore de Merkle (RFC 9162) e, se a chave
pública veio de fora do recibo, a autoria.

## Uso

    go install github.com/andradeandrey/tube-verify/cmd/tube-verify@latest

    tube-verify verify   x.manifest.json [originais.csv] [--col N] [--recibo x.recibo.json --pub HEX]
    tube-verify recon    x.manifest.json saida.csv [--de A --ate B]
    tube-verify consulta x.manifest.json --acima X | --abaixo X | --entre A,B
    tube-verify limiar   x.manifest.json --theta X [--lista]

`consulta` responde em três valores por amostra — dentro com certeza,
indecidível a este ε, fora com certeza — decodificando só os blocos que o
índice não resolve. `limiar` responde exato, mas só para um limiar declarado.

Como biblioteca: `tubeverify.Verify`, `Recon`, `ReconFaixa`, `Consulta`,
`VerifyRecibo`, as variantes `VerifyLac`, `ReconLac`, `ReconFaixaLac`,
`ConsultaLac` que recebem a máscara (as primeiras recusam pacote com lacunas),
`VerifyLim`, `ReconLim`, `ReconFaixaLim` que recebem também o remendo (as
anteriores recusam pacote com limiares) e `Indicador` (a decisão exata); o formato de baixo nível está em `v4/`. Entrada malformada
devolve erro, nunca pânico.

No navegador: `GOOS=js GOARCH=wasm go build -o tube-verify.wasm ./wasm`.

## Limites

- Só o formato v4 (um canal por pacote).
- Sem os originais, ε é afirmação de quem comprimiu.
- O carimbo de tempo do recibo é coberto pela assinatura, mas o relógio é o do produtor.
- O verificador é o decodificador do codificador, extraído: um erro que os dois
  compartilhem passaria nos dois.

`vectors/` traz vetores de teste: qualquer implementação que os reproduza
decodifica o formato. `vectors/lacunas/` traz um pacote com lacunas e dois
originais adulterados que têm de reprovar. `vectors/limiares/` traz Bz real de
uma tempestade com limiar −10 nT e um original adulterado que passa no bound e
reprova no limiar. No CSV de originais, lacuna é
`NaN`: linha sem número é pulada como cabeçalho, não vira lacuna.

## Licença

Apache-2.0. Veja `LICENSE`.
