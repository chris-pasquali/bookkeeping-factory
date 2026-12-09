# Golden invoices, v1

Synthetic Australian invoices for `make eval`. Not client files. Not training data.

- `documents/` is what a reader sees: `.txt`, a PDF of that text, and a PNG of that text. No JSON.
- `truth/` is the answer key: fields, check verdicts, fraud flags, and the supplier master the checks need. The reader is not given this directory.
- `manifest.json` is the version, the case list, and the thresholds. It does not contain the answers.

The poor-scan document is an OCR transcript. Its label is the invoice a person would read. The reader is expected to miss fields on that one. Bank numbers on the changed-details bill are synthetic.

Do not add a client invoice here. A redacted invoice stays on this machine under [`../local/`](../local/README.md).

See [docs/golden-eval.md](../../../docs/golden-eval.md).
