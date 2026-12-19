# tube-verify

Format, decoder and verifier for TUBE packages: time series compressed with a
maximum per-sample error (±ε) that anyone can check without trusting whoever
compressed them.

[Português](README.pt-BR.md)

It reads, reconstructs, queries and checks packages; it does not compress.
Compression is done by [tube](https://github.com/andradeandrey/tube), which is
also open. This repository does not depend on it: whoever checks a package does
not need the encoder.

## The package

| file | what it is |
|---|---|
| `<name>.v4s` | stream: independent blocks (GOPs), each decodable on its own |
| `<name>.idx` | index: minimum and maximum of the reconstruction per block |
| `<name>.manifest.json` | n, ε, block size and the SHA-256 of both files |
| `<name>.lac` | only if the series has gaps: a lossless mask of where they were (valid/gap runs) |
| `<name>.lim` | only if thresholds are declared: a patch that makes the decision "value ≤ θ" exact |
| `<name>.recibo.json` | optional: a signed entry from a GIRDER ledger that seals the manifest |

### Gaps

A series with missing samples (NaN in the originals) becomes a package with a
mask: the stream and the index carry only the valid samples, in sequence;
`<name>.lac` says, losslessly, where the gaps were; the manifest gains
`n_validas`, `lacunas` and `lacunas_sha256` (`n` is still the length of the
original series). The bound holds only on valid samples. Reconstruction returns
NaN at a gap, never an interpolated value; a query never answers with a gap. A
series without gaps has no mask and the package is the same as before.

### Exact thresholds

The bound says the reconstruction is within ±ε of the original, not which side
of a threshold it falls on. Near the threshold, original and reconstruction can
land on opposite sides, and every alarm, alert or class that depends on
"value ≤ θ" changes. Measured on real data: with the same ε, changing only
where the error falls, 25 of 58 threshold decisions flipped.

Whoever compresses can declare the thresholds (`tube pack --limiar -10,-20`).
The package gains `<name>.lim`, the list of samples that changed sides, and the
manifest gains `limiares`, `remendo` and `remendo_sha256`. On reconstruction
each of those samples is moved to the threshold, on the correct side. It stays
between the original and the reconstruction, so the bound still holds and the
decision "≤ θ" comes out EXACT on every sample. Measured cost: less than 1% of
the bits with one threshold. Stream and index do not change.

## The proofs

1. **integrity** — the SHA-256 of the stream and of the index match the manifest;
2. **honest index** — the index is rebuilt from the decoded data and compared byte for byte;
3. **bound met** — `max|original − reconstruction| ≤ ε`, only with the originals at hand.
   With gaps, it also fails a discarded sample (a gap in the package where the
   original has a value) and an invented sample (a value where the original is NaN).

With gaps there is also the **gaps** proof: the mask decodes and the count of
valid samples matches the manifest (its SHA is part of integrity).

With thresholds, the **thresholds** proof checks that the patch decodes and
carries the thresholds from the manifest; the bound is then checked on the
patched reconstruction; and **exact thresholds**, with the originals, requires
"≤ θ" to give the same answer on every valid sample. An original tampered with
inside ε but on the other side of the threshold passes the bound and fails
here.

Each proof ends in one of three states: passed, failed, not checked. Not
checked is not approved. With a receipt, the manifest hash, the Ed25519
signature and the inclusion in the Merkle tree (RFC 9162) are checked as well,
and, if the public key came from outside the receipt, the authorship.

## Usage

    go install github.com/andradeandrey/tube-verify/cmd/tube-verify@latest

    tube-verify verify   x.manifest.json [originals.csv] [--col N] [--recibo x.recibo.json --pub HEX]
    tube-verify recon    x.manifest.json out.csv [--de A --ate B]
    tube-verify consulta x.manifest.json --acima X | --abaixo X | --entre A,B
    tube-verify limiar   x.manifest.json --theta X [--lista]

`consulta` (query) answers in three values per sample — inside for certain,
undecidable at this ε, outside for certain — decoding only the blocks the index
does not settle. `limiar` (threshold) answers exactly, but only for a declared
threshold.

Exit code: 0 no proof failed, 1 some proof failed, 2 wrong usage.

As a library: `tubeverify.Verify`, `Recon`, `ReconFaixa`, `Consulta`,
`VerifyRecibo`; the variants `VerifyLac`, `ReconLac`, `ReconFaixaLac`,
`ConsultaLac`, which take the mask (the first ones refuse a package with gaps);
`VerifyLim`, `ReconLim`, `ReconFaixaLim`, which also take the patch (the
previous ones refuse a package with thresholds); and `Indicador` (the exact
decision). The low-level format is in `v4/`. Malformed input returns an error,
never a panic.

In the browser: `GOOS=js GOARCH=wasm go build -o tube-verify.wasm ./wasm`.

### A note on names

The tool prints in Portuguese, and identifiers, flags and manifest fields are
in Portuguese. A short glossary:

| in the code | meaning |
|---|---|
| `lacuna`, `n_validas` | gap; number of valid samples |
| `limiar`, `remendo` | threshold; the patch that makes a threshold decision exact |
| `recibo` | receipt |
| `consulta`, `acima`, `abaixo`, `entre` | query, above, below, between |
| `de`, `ate`, `lista` | from, to, list |

## Limits

- Only the v4 format (one channel per package).
- Without the originals, ε is a claim by whoever compressed.
- The receipt timestamp is covered by the signature, but the clock is the producer's.
- The verifier is the encoder's decoder, extracted: a bug shared by both would
  pass in both.

`vectors/` holds test vectors: any implementation that reproduces them decodes
the format. `vectors/lacunas/` holds a package with gaps and two tampered
originals that must fail. `vectors/limiares/` holds real Bz data from a storm
with a −10 nT threshold and a tampered original that passes the bound and fails
the threshold. In the originals CSV, a gap is `NaN`: a line with no number is
skipped as a header and does not become a gap.

## License

Apache-2.0. See `LICENSE`.
