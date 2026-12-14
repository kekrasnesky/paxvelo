# Email

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Email

- Brevo SMTP from `news@paxvelo.cc` (add DKIM/DMARC in Cloudflare DNS; SMTP login looks like `abc@smtp-brevo.com`).
- Bulk sends pause after 3 straight failures and resume with **Resume**.
- Failures: `journalctl -u paxvelo | grep failed`.
- The email banner is one picture (`email-header.png`: logo + PAXVELO on the dark band, made from logo.png and Poppins 500 at 2x) over a dark tile background (`email-band.png`), since Gmail's dark mode inverts colours but not images; `color-scheme: light only` keeps Apple Mail from darkening it.
- Every email has `Reply-To: PaxVeloClub@gmail.com` (`REPLY_TO`), since `news@` takes no mail, except a ride leader's club email (`Campaign.FromName` "Name via PaxVelo", `Campaign.ReplyTo` the leader's address when they gave one; `memberLinks.FromName/ReplyTo` in `build`; docs/rides.md)
- Cloudflare Email Routing could forward it too.

### Writing a club update

- **Email club** on a ride opens `/admin/email?ride=<key>` with the Rides and events topic. If the shared draft is empty, the form starts with the ride name, date, time and public link. An existing draft stays intact. Opening the form never saves or sends.
- Recipient and topic choices stay selected when the test or validation response draws the form again. The live preview sits next to the editor on desktop and opens from Preview on phones.

### Emailing an issue (`newsletteremail.go`)

- issue page → Email this issue: preview, Send a test, Send to members (published issues only).
- `issueEmail` writes the whole issue in email marks (emailfmt.go adds `*italics*`, `^^ kicker`, `---`) and sends it as a campaign tied to the issue (`Campaign.Issue`), leaving the Email members draft alone.

### Automations (`automations.go`, `web/templates/admin-email.html`)

- Communications → Automations lists every email the site sends by itself as rows that open to details and a preview (fetched into `srcdoc`: the CSP blocks framing our own pages).
  - Left edge green = on, red = off, yellow = sent by hand.
  - A switch turns each on or off in place, on the list and on its editor (`auto-switch` template; `autoTrigger.Who` says who gets each, subjects show filled in for Pat).
  - The site-move row has Send to members, a member list inside the row.
- Built in: RSVP reminder (see RSVPs), **Morning summary**, below.

#### Morning summary (`summary.go`)

- Switch = `ClubSummary.Off`, no editor, not deletable; preview shows what's waiting or two samples.
- Club inbox notices that can wait (`clubNotice(subject, body, urgent)` → `KeepNotice`, at most 300) go together from 9 am club time in one email to `RIDES_EMAIL`.
- "Since yesterday: N notices", each as a `##` heading + its text, oldest first.
- `runMorningSummary` in `automationLoop`, marked by day before sending, `Last`; sent-log kind "Morning summary".
- Straight away: a ride cancelled, or its date/start time/start changed; first-timers, held rides, loaner requests and new rides for today or tomorrow (`soon`); everything while it's off.
- In the summary: those for later days.
- Push alerts to admins still go at once.
- The New member alert to each admin is unchanged.

#### Confirm your email

- Confirm your email (switch off = `ConfirmOff`: new joiners start confirmed; `Store.ConfirmText`, pieces `{confirm_button}` `{pay_line}` filled by `fillConfirm`; renew/rejoin/newsletter-only variants stay in code).
- `{rides_for_you}` (the next 3 rides at levels suiting their join answer, `rideLevelsFor`) is a member piece any email can use, filled in `personalize`, Welcome (pausable), Site-move.

#### Admins' own automations

- Admins add their own (`Automation`: trigger from `autoTriggers` + days before/after)
- `automationLoop` runs every 15 min from 9 am club time, sends to `Emailable()` members once per occurrence (`Sent[memberID]` = the day it follows), only for days on/after it was made and within 7 days (`autoCatchUp`).
- Remove has Undo (`RemovedAuto`).

#### Renewal reminder

- an ordinary `Automation` (`expiring`, 30 days; `defaultRenewalBody`: `{dues_expire}`, Renew now button to `{pay_link}`, `{my_link}`) added once by `seedRenewal` (`RenewalSeeded`, so a deleted one stays gone)
- `expiring`/`expired` skip family riders (`FamilyOf`), so only the plan holder hears about dues.

#### Pay reminder

- the same kind of seeded automation (`unpaid`, 5 days; `payNudgeBody`: Pay my dues button to `{pay_link}`, `{rides_for_you}`, calendar link) added once by `seedPayNudge` (`PayNudgeSeeded`)
- it skips anyone marked paid and anyone who didn't fill in the join form (`TermsAgreed`), and, like every automation, joiners from before it existed.

#### Kit order emails (`seedKitAutos`, `KitAutosSeeded`)

- Kit order closing (`kit_closing`, 3 days before) and Kit for new members (`kit_joined`, 1 day after)
- Kit not paid yet (`kit_unpaid`, 3 days before closing, members whose order isn't paid; `seedKitUnpaidAuto`, `KitUnpaidSeeded`, added once)
- `kitTrigger` ones skip while the kit order is closed (docs/members.md, Club kit).

#### Membership emails (`seedMemberAutos`, `MemberAutosSeeded`, ordinary automations)

- **Thanks for renewing** (`renewed`: the day someone who'd paid a year before is marked paid or pays by card; not a first payment, a Family rider or a site-move payment; `{dues_expire}`),
- **Finish paying** (`checkout`: a day after leaving Stripe's page unpaid, `Store.Unfinished`; skipped once paid by any means; Pay my dues button to `{pay_link}`),
- **Membership ran out** (`expired`, 7 days; Renew button, `{rides_for_you}`).

#### Email editor

- Every email box uses `mailCards()` (easy editor: cards for paragraph, heading, button, photo, list, line, club pieces; "Edit as text" remembered as `mail-editor`).
- Round-trip check: `f=document.querySelector('form.mail-form').cards; f.text(f.parse(src))===src`.

### Scheduled emails (`Store.ScheduleCampaign`, `StartDue`, `scheduleAll`)

- Communications → Write email has Send at (a `datetime-local`, read as club time = `TIMEZONE`, Eastern by default) + Schedule; a published issue's Email this issue has the same (`when=later` on `email-send`).
- The campaign waits with `Status: "scheduled"` and `SendAt` (UTC)
- `Mailer.run` calls `StartDue` each pass and every 30 s while idle, which works out who is in the group *then* (members who join or leave before it goes count; nobody left = stopped with a note) and turns it into a normal "sending" campaign.
- Cancel = Stop (`StopCampaign`).
- Times must be at least a minute ahead and within a year.
- A restart loses nothing: it is in the data file.
- It shows on Write under the form (with Cancel) and on Overview until it goes.

### Email area tabs (`adminGroups` in attention.go)

- Overview · Write · Automations · Newsletter · RSVPs.
- Every admin has Overview; website admins see its counts but not who emails went to (no sent log, no names or addresses on failures, no links to the board-only Automations; `emailOverview.Board`).
- Write (`/admin/email`, template `email`) is the email, test and send, with an **Email | Phone alert** switch for the board (`write-mode`; Phone alert is `/admin/email/alerts`, docs/rides.md); under the form only emails still sending or paused (`adminView.Busy`) with Stop/Resume.

### Overview

- (`emailoverview.go`, template `email-overview` in admin-mail.html, `/admin/email/overview`; `/admin/email/log` opens the same page, board only)
- a card per question, like Stats.
- **Emails to members**: opened and clicked as % of sent for the last 4 finished ones, a badge in points against the 4 before (`pointsChange`), members each
- then up to 20 rows (5 shown, Show all) with sent, opened/clicked bars (`em-pct`, `st-track`), links clicked, and Use again / Stop / Resume (Stop and Resume post `from=overview` to come back here, `emailReturn`).
- Counts only, from the email's random per-copy codes (stats.go), never whose.
- All live sends share one `SEND_DELAY` interval and the daily allowance. A positive limit stops live sends at the cap until midnight UTC. Campaigns wait at the current recipient. Individual sends are logged as held and need a new request.
- **Today**: left of `EMAIL_DAILY_LIMIT` and sent today on the provider's day (midnight UTC, emailcount.go), a meter, and a column per day for 28 days from the sent log (sent or test mode, not failed)
- the dashed limit line shows once a day reached half the limit, else the chart's top is the busiest day.
- **Failed**: last 7 days, the newest 5 with the reason, a link to the log filtered.
- **Automations**: every row of Communications → Automations (same left-edge colours) with what it sent in 4 weeks from the sent log (built-ins by kind; admins' own by `sentEmail.Campaign` = the automation's ID, logged since Dec 2026, so older sends count 0).
- **Sent log** card at the foot.
- `-demo` adds seven emails with opens and clicks and two months of log with two failures (`seedDemoEmail`).

### Use again

- each finished row in Communications → Overview's emails to members copies that email's subject and text into the draft (`reuseCampaign`); refuses (`err=reuse-draft`) when an unsent draft is there.

### Spam-bot limits (`mailguard.go`, checked in `Mailer.send`, so every form is covered)

- bots type strangers' addresses into public forms to make the site email them (Dec 2026: 48 newsletter signups named Test, 83 confirm emails).
- Confirm emails (`unverifiedKinds`: kinds Email check, Waiver link and Ride alert confirm) go at most 2 a day and 3 in 30 days to one inbox (`gmailKey`: Gmail's dots, +tags and googlemail.com are one inbox) and 30 a day for the whole site; counts come from the sent log at the first send after a restart.
- Emails asked for to a member's own address (`askedKinds`: Sign-in link, Membership link, RSVP link) go at most 10 a day to one inbox.
- Past either, the email isn't sent and the sent log shows result **held**; the form answers as usual.
- Newsletter-only signups still unconfirmed after 14 days are dropped at startup (`tidyUnconfirmedNews`; not if unsubscribed, paid or with family).
- `Limiter` drops keys idle a day before ever starting over (past 50,000), so a flood of addresses can't reset the sign-in limits.
- The join and newsletter forms also turn most bots away before anything is saved (docs/members.md, Signup bot checks).

### Sent log (`emaillog.go`)

- every send (`Mailer.send`) is appended to `data/email-log.jsonl` with kind, recipient, subject and result (never the body); halves itself past 4 MB.
- Kind "Ride comment" is a ride's new comments to its leaders and riders, batched 5 minutes, with its own per-ride Stop link (docs/rides.md, Ride comments).
- Shown at the foot of Communications → Overview (`sentLog`: search, kind, failed only; newest 10, Show more up to 300); Home warns about failures in the last 7 days and links to the log filtered.

