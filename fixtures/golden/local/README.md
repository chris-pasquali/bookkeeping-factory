# Local redacted invoices

This directory is for an invoice you want to score on this machine. Git ignores everything here except this file.

Do not commit client files. The versioned set in `fixtures/golden/v1` is synthetic, and nothing in either place is used to train a model.

1. Put redacted text at `fixtures/golden/local/documents/<id>.txt`. Remove TFNs. Replace any BSB or account number with a synthetic one, or delete the payment block, before a model could see the file.
2. Write `fixtures/golden/local/truth/<id>.json` in the same shape as `fixtures/golden/v1/truth/g-clean.json`. That file is the answer key. Do not put it under `documents/`.
3. Run `make eval`. Local cases are printed. They do not change the CI pass/fail of v1.

`data/real-invoices/` is the drop folder for the review queue. It is separate from this eval.
