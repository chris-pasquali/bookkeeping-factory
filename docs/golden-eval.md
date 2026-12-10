# Golden invoice eval

`make eval` scores a versioned set of synthetic Australian invoices. It exits non-zero when accuracy is below the thresholds in [`fixtures/golden/v1/manifest.json`](../fixtures/golden/v1/manifest.json). CI runs it.

`make scorecard` is a smoke test of the generated demo queue. The mock extractor reads an `.extract.json` sidecar, so that field score cannot fail on its own. The smoke test's median review time is simulated from a formula. It is labeled `review_time_source: simulated` and it does not gate the smoke result.

## What is scored

The set is `fixtures/golden/v1`, version `v1`.

| Path | Role |
|---|---|
| `documents/<id>.txt` | Invoice text. This is the only text the deterministic reader sees |
| `documents/<id>.pdf` | The same text rendered as a PDF |
| `documents/<id>.png` | The same text rendered as an image. A second page is `<id>-p2.png` |
| `truth/<id>.json` | Answer key: fields, check verdicts, fraud flags, and the books the checks need |

The answer key is not next to the document and it is not named `.extract.json`. The reader is given the text of the `.txt` file. It does not open the truth directory. Account code and tax code are coding inputs for the checks. They are not extraction fields, because a supplier invoice does not print the practice's chart code.

Check and fraud scores run the Checks Engine on the **labeled** invoice and compare each verdict with the answer key. A change to GST maths or a fraud rule fails this score even when the reader is perfect. Field scores compare the reader with the labeled fields. The poor scan is expected to miss fields. That is why field accuracy is not 100%, and why a further drop fails the threshold.

Thresholds in the manifest cannot sit below the floors in `internal/eval` (field accuracy 0.90, each field 0.85, checks 1, fraud flags 1). Lowering the manifest below those floors is an error, not a pass.

Hard cases in v1: multi-page invoices, GST-free lines (including a mixed bill), a poor scan, and a foreign-currency invoice. The demo's blocked shapes are in the set too: wrong GST (DL-778), GST registration ended, duplicate, quotation with no ABN, buyer missing on a bill over $1,000, suspense account 999, and the West End bill labeled from the paper rather than from the old sidecar.

## Review time

The golden eval does not invent a review time. With no timing file, the report says `not_measured`.

The console records a duration with `POST /api/items/<id>/timing`. Save those rows as a JSON array and pass them in:

```bash
go run ./cmd/eval -dir fixtures/golden/v1 -timings timings.json
```

```json
[{"id": "g-clean", "seconds": 6.2}, {"id": "g-paper", "seconds": 11.0}]
```

The median is then reported as `review_time_source: console`. It is still not a pass/fail gate.

## LLM extractor

The deterministic reader always runs.

If `AU_CLOUD_LLM_API_KEY` and `AU_CLOUD_LLM_BASE_URL` are both set, the eval also calls that model. Otherwise it uses `LOCAL_LLM_API_KEY` and `LOCAL_LLM_BASE_URL` when both are set. A base URL with an empty key does not count. With neither pair set, the LLM run is skipped and the exit code is unchanged.

Text is tokenised before the call. A TFN or a labelled BSB or account number still in the text refuses that call. The truth file is not sent. The synthetic golden clients are consented to the configured provider for this run only.

The LLM field score is reported. It changes the exit code only when `EVAL_LLM_GATE=1` (the floor is 0.90). CI does not set that.

## Not client files, and not training

Every invoice in `fixtures/golden/v1` is synthetic. Bank numbers in the fraud case (`999-999` / `22222223` on the paper, `062-000` / `11111111` on the master) are fake. There are no TFNs. Nothing in the set is used to train or fine-tune a model. Corrections in the product become versioned rules, not weights.

Do not replace a golden document with a client invoice. Do not commit a client file into `fixtures/golden/`.

## Adding a redacted invoice on this machine

`fixtures/golden/local/` is gitignored except its README. Cases there are scored and printed. They do not change the CI result.

1. Put the redacted text at `fixtures/golden/local/documents/<id>.txt`. Remove TFNs. Replace BSB and account numbers with synthetic ones, or delete the payment block.
2. Write `fixtures/golden/local/truth/<id>.json` in the same shape as `fixtures/golden/v1/truth/g-clean.json`. Keep the answer key out of `documents/`.
3. Run `make eval`. Local cases appear in the report and are not a gate.

Rendering a PDF and PNG is optional for a local case. The versioned set requires them because those files are the committed inputs. Regenerate them from the text with:

```bash
go run ./cmd/eval -render -dir fixtures/golden/v1
```

That command reads the document text only. It does not read the answer key.
