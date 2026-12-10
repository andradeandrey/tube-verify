# Vetor de pacote com limiar exato

Dado real: Bz GSM [nT] do NASA/SPDF OMNI HRO 1 min, de 19/01/2026 12:00 a 20/01/2026 12:00 UT (tempestade G4),
1440 minutos, 144 lacunas (fill do OMNI → NaN). Gerado em 09/12/2026 por
`tube pack originais.csv 0.25 lim --keyframe 120 --limiar -10`.

Congela o formato do remendo de limiares (`lim.lim`, `v4/limiar.go`) e o manifest com
`limiares`/`remendo`/`remendo_sha256`, junto com a máscara de lacunas. A ε = 0,25 nT, 3 amostras trocaram de
lado do −10 nT e foram corrigidas (27 B). O teste está em `../../limiares_test.go`.

| arquivo | o que deve acontecer |
|---|---|
| `originais.csv` | VERIFICADO; `limiar --theta -10` dá 320 amostras em 10 corridas |
| `originais-lado-trocado.csv` | amostra 1369 vale −9,99 em vez de −10,20: o bound PASSA (a reconstrução é −10, a 0,01), mas "limiares exatos" FALHA (1 amostra de lado trocado). É o caso que o bound sozinho não pega. |
