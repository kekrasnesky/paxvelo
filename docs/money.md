# Treasurer and spending requests

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Treasurer

- (Expenses / Requests / Income / Payments / Budget / Reports; Payments is card dues through Stripe, see docs/members.md Stripe)

- (`treasurer.go` books + report, `treasureradmin.go` pages, `admin-treasurer.html`; `Store.Treasury` in the data file): Expenses / Income / Budget / Reports.
- Board members only (Website → Board, see Admins).
- Lines (`LedgerEntry`: kind, date, cents, category, what, who, receipt) are added and edited by any board member; Remove keeps one for Undo (`Treasury.Removed`).

#### Paid (expenses only)

- a Paid button per line, for checking each one against the bank statement
- only the treasurer or president presses it (`POST /admin/treasurer/entries/{id}/paid`, `treasurerOnly`; pressed again = not paid), saving the day and who (`LedgerEntry.Paid`/`PaidBy`, hover shows "Paid Dec 2 · Barry")
- other board members see the tick read-only.
- Editing a line keeps it.
- Not paid shows yellow, red once the line's date is over 45 days ago (`paidLateDays`, `moneyView.LateIDs`); paid is green.
- "N not paid · M over 45 days" next to the total (red with late ones, else yellow) narrows the list to the rest (`?unpaid=1`, kept by the year/category picker and the buttons).

#### Ticking lines (a checkbox per expense, plus select all)

- a `.save-bar` along the bottom shows "N selected" and their sum, for every board member
- the treasurer or president also gets **Mark paid** (`POST /admin/treasurer/entries/paid`, `id`s, `treasurerOnly`, `MarkLedgerPaid`: already-paid lines keep their day, income is skipped).
- Others get the bar as a plain `div`, so no form posts to a treasurer-only route.
- Paid back on a request marks its line paid (if it isn't already); undoing Paid back takes it off.

#### Receipts and categories

- Receipts: photo (shrunk in the browser by photos.js, then `shrinkReceipt` to ≤2000px, EXIF gone) or PDF as is, in `data/receipts` (0700), served only at `/admin/treasurer/receipts/<name>` behind login.
- Categories are Barry's Quicken ones (seeded once, `seedTreasury`); a new one can be typed on the add form; the Budget page renames (lines, budgets and notes follow), reorders, adds and removes them (one with lines stays).

#### Membership income

- = `duesIncome`: every `PaidYears` year counts once on its `PaidOn` day (Mark paid, or the payment day from an orders import) or, with no date (profile imports), the member's join day that year, at today's `DUES_INDIVIDUAL`/`DUES_FAMILY` for their current plan
- deleted members drop out, so save reports for meetings.
- It goes in `Treasury.DuesCat` (Income → "Counted in"; empty = typed in by hand).

#### PayPal fees (`PayPalFee`, `Treasury.Fee`; Income → PayPal fee)

- worked out per dues payment as percent + fixed (default 3.49% + $0.49, `seedFee`),
  - only for payments marked paid on/after `Since` (default the day it shipped, Nov 5 2026: earlier dues went through Squarespace, whose fees were typed in) and not for a site-move payment (`MovedSent` within a day of `PaidOn`)
- counted as an expense in `Fee.Cat` (default Bank Fees), with membership income kept gross like Barry's report
- the Expenses list shows them as a read-only "Payment fees on dues" row.
- A year paid by card through Stripe (`stripe.go`, `Store.stripeFees`) uses the fee Stripe reported instead (`duesLine.Card`, "Card, through Stripe" on hover), in the same category.

#### Budget and reports

- Budget per year (`BudgetYear`: beginning balance, budget per category — missing = blank, 0 = "$ -" — Notes column per row, numbered notes).
- `buildReport(through)` lays it out like Barry's monthly report ("PaxVelo Income/Expense by Category", "2026 Budget - YTD Actuals through 7/31/2026")
- default through = end of last month
- Print (CSS), `/admin/treasurer/report.csv|.md` ("2026-07-31 Monthly Report.csv")
- Text cells in CSV exports escape leading spreadsheet formula markers, including after whitespace. Amount columns stay numeric.
- Save for the meeting freezes a copy (`SavedReport`).

#### Refunds

- Full portal refunds of Stripe dues appear as a negative entry on the day the site confirms settlement.
- The original charge and retained fee remain on their payment date.
- Kit refunds reduce the card amount shown on the order and in the kit spreadsheet.

### Spending requests

- (`requests.go` store, `requestsadmin.go` page and emails, `requestguess.go` category guess + budget, `requestanswer.go` answer-from-email, `requestreminders.go`; Treasurer → Requests; `Treasury.Requests`)

- any admin sends "I already bought it" (`reqReport`, a reimbursement) or "I want to buy something" (`reqPurchase`).

#### Reimbursements are PayPal only

- (`payTo`; no PayPal account, no reimbursement; no other method is offered), to `AdminUser.PayPalEmail()`: the "PayPal for reimbursements" email each admin can set on their own Admins entry (`POST /admin/admins/paypal`, blank = login email; shown under their email in the Admins list).
- Phone-first form, one column on computers too: receipt first (two file inputs both named `receipt`: Take a photo with `capture=environment`, which on a computer (`pointer:fine`) opens the webcam in a `.cam` panel and puts the snapped JPEG into the same input; and Upload a photo or PDF; thumbnail + Remove),
  - amount, what for, optional ride/event (`EventKey/EventName/EventDate`, for the per-event totals coming later), date tucked away (default today).

#### No category picker

- `guessCategory` (past requests sharing a word, sender's first → category name in the words → `catHints` → sender's last → club-rides category); officers change it on the waiting card (`/category`).
- Board sees `budgetHint` ("…: $140.00 of $400.00 left in 2026", warns over, never blocks; live via `/requests/guess`); website admins see no budget figures.
- Duplicate warning (same sender + amount, dates ≤3 days apart) re-renders with Send anyway (`dup_ok`); a receipt uploaded with a form that comes back rides along signed in `kept` (`keptReceipt`).
- Answers: `Treasurer` (an admin with a Treasurer board role) and `President` (`u.President` or the setup password); the sender's own role is filled in as `Own`.

#### One answer (`One`, `oneApproval`)

- amount ≤ `Treasury.OneLimit` (nil = $50, 0 = always two; "Treasurer alone approves up to" in the Budget page header, `POST /admin/treasurer/budget/one-ok`, board) and ≤ what's left of the category's budget (no budget = two)
- then only the treasurer's (or the president's when the treasurer sent it: `presidentNeeded`).
- Recomputed on category change and limit save (`ReweighSpendRequest`, can settle).
- A rejection needs a reason.

#### Email answers

- Opening a decision link or its receipt checks that the admin is still a treasurer or president. Receipt responses through these links cannot be cached.
- the ask email (`mailRequestAsk`, per approver) has the receipt photo and Approve/Reject linking `/request-answer/<id.admin.expiry.sig>` (HMAC of the store secret, 7 days)
- GET only shows the request, POST answers (like the member Confirm page), and once their answer is in the link only shows what happened
- `/receipt` under it serves the receipt.
- Admin CSP covers that path.

#### Tracker, reminders and booking

- Tracker: "My requests" (`Track()`: Sent → Approved → Paid back / Receipt added; rejected shows the reason).
- To reimburse list for officers ("Pay Allie $45.00 — PayPal allie@…", Paid); Paid emails a reimbursement receipt to `clubInbox` (PaxVeloClub@gmail.com) only (`mailReimbursed`), never the person paid.
- Reminders (`runRequestReminders`, from `automationLoop`, 9 am+): approver after 3 days (`Nudged`), Monday to-reimburse list to the treasurer (`Treasury.PayListSent`), purchase receipt after 10 days (`ReceiptNudged`, only within 30 days of approval)
- all marked before sending
- listed as built-in rows on Email → Automations.
- The treasurer and president are emailed when one arrives (only whoever's answer is wanted, `mailRequest` in the sent log), and the sender when it's settled.
- Approved = `bookRequest` adds the expense line itself (`LedgerEntry.Request`; a report on its date, a purchase on the approval day), sharing the receipt file (`dropReceipt` keeps files a request shows).
- An approved purchase gets "Add receipt" (final amount + day + receipt update the line, `BoughtSpendRequest`); an approved report gets "Paid back" (officers).
- Senders withdraw while waiting (Undo).
- Home (`attentionFor`) and a badge on Requests show what waits for the logged-in admin; the treasurer also sees reports to pay back.

