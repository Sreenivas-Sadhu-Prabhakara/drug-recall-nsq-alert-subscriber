# Drug Recall & NSQ Alert Subscriber

A free, offline tool for pharmacies and diagnostic labs in **India** and the
**Philippines**. Record the medicines you stock, import the recall and
not-of-standard-quality (NSQ) lists the regulators publish, and see which of
your own batches a list names — then quarantine the affected stock in an
append-only, hash-chained register you can show an inspector.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) —
open-source software for micro and small businesses. MIT licensed.

## What it does

- **Subscribe by what you stock.** Enter the medicines you carry: brand,
  molecule, maker and the batch/lot numbers on the shelf.
- **Import the lists yourself.** CDSCO monthly NSQ and spurious-drug lists
  (India), FDA recall advisories (Philippines). The tool fetches nothing.
- **Match, graded by certainty.** Every tie shows which fields agreed and the
  exact list row:
  - *Your batch is recalled* — a batch on your shelf is named, product/maker agree.
  - *A product you stock is recalled* — same product+maker, but the recalled batch
    is not among those you recorded (or you recorded none).
  - *Worth a look* — same molecule different maker, a batch-number collision, or a
    look-alike spelling. Shown so you confirm, never silently dropped.
- **Revised lists supersede old ones.** A reissued CDSCO list replaces the one it
  revises: the old list stops matching but stays on record.
- **Quarantine register.** Append-only, no edit or delete; a correction is a new
  entry that supersedes an earlier one; current status is derived by replaying
  the log; a SHA-256 hash chain makes a change outside the tool detectable.

## Who it's for

Small pharmacies, chemists and diagnostic labs where the person who checks the
recalls is also the person at the counter.

## The named rules it implements

This tool prints **no statutory rate, fine, threshold or deadline** — a recall
either names your stock or it does not, which depends on no such figure. What it
relies on is the sources of the lists and the fact that they are revised.

| Rule / source | What the tool does | Source | Checked |
|---|---|---|---|
| CDSCO monthly NSQ lists (central lab, state lab) and spurious/adulterated drug lists (India). Reissued/revised monthly. | Imports each as a dated list; matches on product, batch and maker; lets a revised list supersede the one it replaces. | CDSCO "NSQ Drugs" page: `https://cdsco.gov.in/opencms/opencms/en/Notifications/nsq-drugs/` | `law_check`, confirmed by a second agent, 22 Dec 2026 |
| CDSCO NSQ list column layout (Name of Product, Batch No, Manufactured By, NSQ Result, reporting lab/state/month). Headings vary between months. | Reads a CSV with leniently-matched headings; reports any column it did not recognise; treats its layout as the tool's own working layout, not a published spec. | CDSCO monthly NSQ alert PDFs (e.g. `cdsco.gov.in/.../UploadAlertsFiles/`) | Web search, 29 Dec 2026 |
| FDA recall advisories (Philippines). Published as advisories, no fixed machine format. | Imported the same way as any other list, using the tool's own column layout, mapped by hand from the advisory. | FDA-PH advisories: `https://www.fda.gov.ph/advisories/` | Not independently settled (see `law_check`: "FDA-PH recall format … not researched"); treated as a user-mapped import |

The CSV layouts the tool reads are **this tool's own working layouts**, stated as
such in the interface and here. Always check an import against the original list.

## Install and run

One binary, Go standard library only. Go 1.25 or later:

```sh
go build -o drug-recall-nsq-alert-subscriber .
./drug-recall-nsq-alert-subscriber -addr 127.0.0.1:8080 -data ./my-pharmacy.json
# open http://127.0.0.1:8080
```

- `-addr` the loopback address to serve on (default `127.0.0.1:8080`).
- `-data` the JSON data file (default `./drug-recall-nsq-alert-subscriber-data.json`).

Run the tests with `go test ./...`.

## Scope and accuracy — what it does NOT do

- **It does not fetch recall lists.** No network connection of any kind; you
  import the lists yourself and keep them current.
- **It ships no recall data.** A medicine it has never been told about cannot be
  reported. There is no seeded list to go stale or be wrong. A match requires a
  list you imported.
- **A clean screen is not a clean shelf.** When nothing matches, the tool says
  "none of your stock is named in these lists" — never "your stock is safe". A
  recall in a list you did not import, or a medicine named differently from how
  you recorded it, will not appear.
- **It does not certify** anyone compliant, safe or recall-free. It reports only
  what the lists you loaded say about the stock you recorded.
- **It is not a FEFO/expiry tracker, a sale register, or a stock-valuation
  system** — those are separate Open MSME tools.
- **Quantities** are whole units, parsed by one shared parser that accepts plain,
  Indian (`1,00,000`) and international (`100,000`) grouping and refuses anything
  malformed.

## Where your data lives

Everything is in one JSON file, written readable only by its owner (mode 0600).
It holds your stock and your recall/quarantine history — no patient or customer
data is needed. Back it up by copying that one file. Nothing is ever uploaded,
and no identifier appears in any log or exported filename.
