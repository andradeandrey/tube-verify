# Vetor de pacote com lacunas

Gerado em 09/12/2026 por `tube pack originais.csv 0.05 lac --keyframe 50` (240 amostras, 15 lacunas em NaN:
início, rajada no meio, lacuna isolada e fim). Congela o formato da máscara (`lac.lac`) e o manifest com
`n_validas`/`lacunas`/`lacunas_sha256`. O teste está em `../../lacunas_test.go`.

| arquivo | o que deve acontecer |
|---|---|
| `originais.csv` | VERIFICADO |
| `originais-valor-na-lacuna.csv` | amostra 100 tem valor e o pacote diz lacuna (amostra jogada fora): FALHOU |
| `originais-lacuna-no-valor.csv` | amostra 50 é NaN e o pacote tem valor (amostra inventada): FALHOU |
