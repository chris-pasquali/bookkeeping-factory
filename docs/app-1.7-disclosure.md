# APP 1.7 automated decision disclosure

This statement describes personal information the bookkeeping factory uses, and the decisions a program makes or substantially supports. It is generated from the factory's case types.

## Registered agent

A registered tax or BAS agent has not yet been appointed.

## Personal information

The factory handles supplier and buyer names, ABNs, invoice descriptions, and, when they are printed on a bill, BSB and bank-account numbers. A tax file number that appears on a document is tokenised before it is stored and is not sent to a model. The factory does not lodge activity statements, pay suppliers, or finalise a ledger period.

## Decisions made solely by a program

None. No decision that changes a client's ledger, tax position, or a person's rights is made solely by a program.

## Decisions a program substantially supports

- **ap_extraction.** Uses the supplier and buyer details, amounts, and any bank details on the invoice. The program extracts those fields and suggests an account code. A person approves the item before a draft bill is written.
- **gst_review.** Uses the same invoice details to test GST, ABN registration, and duplicates. The program calculates the GST and flags failures. A person decides the coding and whether the item proceeds.
- **bas_prep.** Uses invoice and coding details that would feed a BAS worksheet. The program prepares supporting figures. A person reviews them. The factory does not prepare a lodgement.

A person reviews the extracted fields and the check results, and only then can the factory write a draft bill. The program's check verdicts and coding suggestions support that review.
