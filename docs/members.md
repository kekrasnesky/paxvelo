# Admins, members and dues

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Connections (`connections.go`, Security → Connections, `/admin/connections`)

- every outside service in one place, the president's only (`presidentTabs` hides it from the board's menu; the page and every save, connect and disconnect are `president`; Import now and Check now keep their levels), each form coming back here:
  - Strava (the app's Client ID/Secret, saved ones replacing the conf's via `stravaApp`, the callback domain to give Strava; Connect/Import now/Disconnect), Ride with GPS (`rwgpsadmin.go`), Instagram's Behold feed, Card and PayPal,
  - and read-only Email (Brevo, `SMTP_*` stay in paxvelo.conf: a typo would stop the emails that let admins back in) and the calendar API key.

### Admins

- email + password (PBKDF2). The server checks the reset token again when saving the password. Only one submission can consume the link.
- Setup password `ADMIN_PASSWORD` works by name until the first admin sets a password; afterwards it is only an emergency key (logged as `admin login with the setup password as …`).
- **Levels** (`permissions.go`): website admin (rides/calendar incl. the Rides screen's My Membership card switch, ride-and-event emails only: `sendAll` forces `topic=events`, photo review/gallery, minutes view, read-only member lookup incl. emergency contact, own spending requests and receipts),
  - board (everything else: routes wrapped in `a.boardOnly`, incl. deleting members/waivers, automations, club PIN) and president (`a.president`: Board page save, add/remove admins, send admin links, backup).
- Template flags `IsBoard`/`IsPresident` are set in `renderAdmin`; the menu drops `boardTabs` for website admins.
- `TestAdminRoutesHaveALevel` fails if a new `/admin` route uses plain `a.auth` without being listed in `websiteAdminRoutes`.
- `TestDemoClubAdminPages` opens every admin screen with the demo club as a website admin, a board member (Secretary) and the president: board-only screens must send a website admin Home with `err=board-only`,
  - and no screen may show a link or form whose route (read from main.go) refuses that login, e.g. Mark paid, Upload minutes, links to Board/Automations/Security,
  - or the Board page's form for anyone but the president (others get it read-only, in a disabled fieldset).
- It also checks `boardHref` agrees with main.go.
- Templates hide such controls with `.IsBoard` / `.IsPresident`.

#### Board roles

- **Board roles** (`boardroles.go`) come from Website → Board:
  - each `BoardMember` can be tied to a member record (`Member` id, picked in a "Member" select that marks admins with a gold crown (`crown` in icons.go; the select uses `appearance:base-select` where supported, else a plain ♛); the name shown on the page stays separate, e.g. "Gabe" for Gabriel).
- A linked seat requires a matching login email. Only the president or setup can change that member’s email, including on a family plan. Untied seats use the Board page name. `linkBoard` tied same-name people once (`BoardLinked`).
- Anyone on the board, the president or the setup password sees the Treasurer tab (`canSeeMoney`; routes use `a.boardOnly`, others go Home with `err=board-only`); a role containing "Treasurer" or the president removes its lines and saved reports (`canRemoveMoney`, `a.treasurerOnly`).
- The Admins page shows each admin's roles as tags.
- The president's own powers stay with Make president. For the first appointment a signed-in admin must supply the setup password unless already in setup. Once appointed, the president hands over the role.
- Sessions last 30 days; removing an admin or changing a password logs them out.

### Member page (`/membership?t=`)

- My Membership is in the main menu and the footer.
- Opening a member's link sets an HttpOnly `pv_member` cookie (path `/membership`, 400 days, holds their token), so plain `/membership` opens their page on that device; a signed-in device opens their page too (`signedIn` wins over the cookie; `/kit` the same, `kitToken`). Signed in, the store sets no `pv_kit`, even on their own `?t=` link, and its links leave `?t=` out (`kitViewFor`, `SignedIn`), so nothing in the browser or its history opens their cart after they sign out; a member's kit page is `Cache-Control: no-store`.
- "Sign out of this device" (`POST /membership/forget`) clears it. All three sign-out forms, including the admin form, reject cross-site submissions.
- without either, `/membership` is a Sign in form (**Email me a sign-in link**, `POST /membership/link`; honeypot + form token (`membershipData.FT`, `unsubData.FT`; the join result's copy uses the join form's) + 5/hour/IP, also on the unsubscribe page and the join result):
  - a member who can sign in gets the usual sign-in email (`mailSigninLink`, next `/membership`), so there is one way in
- someone unconfirmed gets the confirm email, an adult on a Family plan their family link, a newsletter-only record the old My membership link email.
- The page (`membership.html` template `mm`, `.mm-*` in site.css; the home page's **My Membership card** is the same template, docs/rides.md Next ride card) is the photo (or initials, a tap changes it) beside My Membership and the plan line ("Karl K., Family plan", `PlanLine`),
  - then for a signed-in member viewing their own page their next ride under a **Next ride** (or Next event) heading (`.mr-h`; hidden on the closed card, where the ride's own red label says it; on the page and the open card that label shows only for a Community ride, `.mr-kind.same` hidden)
    - (`Next`, `nextRideOf`, the card's ride part open: start map, weather, comments, Join ride; not on a link opened without signing in, nor with the card switch off),
  - then sections, each a heading over a box: **To do** (only what's left, each with its one button: Pay, Sign (the waiver), Add (details), each open survey's Answer, an unsigned Family adult's Email their link once dues are paid;
    - `TodoCount` on the heading and as "N to do" on the card; each row has `data-todo` = dues/waiver/details/survey/household, for a later one-tap flow),
  - or "All set for <year>" when none, **Club** (tiles: Club kit with `KitStatus` (their order, open until, closed), Surveys (N open / All answered, to the first unanswered), My routes, My Calendar (`/my-calendar`: My rides and the club calendar, docs/rides.md)),
  - **Membership** (Dues with the date an admin marked them paid, `Member.PaidOn`, and Turn off auto-renew; Waiver; Other adults; Riders under 18)
  - **My details** (`#account`: Photo, Email, Phone, Emergency, Riding with Update my details)
  - and **Settings** (`#settings`: the email switches, Dark mode; Unsubscribe from everything and Sign out under it).
  - With scripts, profile edits, photo changes, household actions, email choices and turning off auto-renew update the relevant section in place. Sign out and waiver forms still navigate.
- The long forms (waiver, details, Add an adult, Sign for a rider under 18) are folded `details.mm-form` under their box,
  - hidden while closed (`.js .mm-form:not([open])`; without scripts their line shows and opens them) and opened only by the link in their row (Waiver's Sign the waiver, Riding's Update my details, Other adults' Add an adult, Riders under 18's Sign for a rider under 18) or their To do button
- open, their line is the form's title and closes it (the card leaves them out and the messages too: its links open `/membership#id`), opened by their To do button or link (`a[data-open]` in site.js, or the page opened at their `#id`),
  - and open by themselves after a mistake, the page going to its message once loaded (`toMistake` in site.js; the message is under the form, below a phone's screen).
- Saving details goes back to the page at "Your details are saved" (`saved=1#saved`), like the other forms; a signed waiver's thanks carries `id="waiver"`, so `signed=1#waiver` lands on it.
- Its link is in every club email and gets forwarded, so it shows the phone and emergency contact only in part (last 4 digits, first name and initial); boxes left blank keep what's on file.
- Test emails use the token `test` (`testToken`), whose My membership and Unsubscribe links open a "That was a test email" page.

#### Email check

- a website joiner, or someone renewing on `/join` after unsubscribing, is `Unconfirmed` and gets a "Confirm your email" email (`sendConfirm`: Confirm button to their page, PayPal link, the next on-the-road rides for their join-form answer).
- Club emails skip them (`Emailable`) until they confirm: the email's button opens `/membership?t=…&confirm=1`, whose script presses Confirm (`POST /membership/confirm`, redirects back to the page) for them.
- Loading the link alone never confirms, since email scanners open links.
- Each confirm email ends with a no-action-needed line for anyone not expecting it, which also turns emails back on for a returning member; so does Turn club emails back on (the link proves the inbox).
- Paying and Mark paid never wait for it; an admin adding the address confirms it.
- Confirm and My-link emails go through `SendMine` (My membership link at the foot, no Unsubscribe).

### Member photos (`memberphoto.go`)

- Photo on My Membership's Account card (or a tap on the circle by the title) picks one; site.js opens a round crop (drag, Zoom slider, Save) and sends a 480px square JPG to `POST /membership/photo` (the page's `t`, like the details form; sameOrigin, 30/hour/IP); without scripts the file goes as is.
- The server always reads it again (`squarePhoto`: JPG, PNG or GIF, upright, middle square, `memberPhotoSide` 320px, new JPG, so no camera details) and saves it as a new random name in `data/member-photos` (`Member.Photo`)
- Remove (`do=remove`) takes it off, and `dropUnusedMemberPhotos` deletes files nobody has (after a change, Remove and member deletes).
- **Members only:** `GET /membership/photo/{name}` serves it to a signed-in member, or to its owner's device by the `pv_member` cookie (path `/membership`, which is why the address is under it), `Cache-Control: private`; anyone else gets 404.
- `pv_in` still carries it (`|ph=<name>`, before `|dark`).
- On the ride calendar, `ridersWithPhotos` adds `RideRider.Photo` (not saved) for riders who joined signed in, only when the viewer is signed in: the ride page's faces and Who's going, and the calendar's Coming up cards (`RideOcc.Faces`, once one has a photo).
- Signed out, and on the home page (cached for everyone), it's initials and the icon as before.

### Member sign-in (`signin.go`, `signin.html`)

- `/signin` takes a member's email (honeypot, form token, 5/hour/IP, 3/hour/address; same answer for any address; not newsletter-only records, `canSignIn`) and emails a "Sign-in link" (`SendMine`, kind `mailSignIn`) to `/signin/link?c=…`,
  - good once for 30 minutes (`Store.SignInLinks`, sha256 only, `next` = a page on this site, `safeNext`).
- Opening it only shows **Sign in on this device** (scanners open links; `Referrer-Policy: same-origin`, since no-referrer posts `Origin: null` and `sameOrigin` refuses it)
- pressing it sets `pv_signin` (path `/`, HttpOnly, 400 days; `Store.Sessions` keeps the hash, `Seen` updated daily, 10 devices per member, oldest dropped) and `pv_member`, and goes to `next`.
- The same email has a 6-digit code (`sixDigits`; `SignInLink.Digits` = sha256 of the link hash + digits) for a device the link doesn't open in (an iPhone home-screen app keeps its own cookies; links open in Safari):
  - Check your email has a code box (`POST /signin/code`, `autocomplete=one-time-code`, 10/hour/IP; needs the same email; spaces ignored) that signs in like the button.
- The code is also in the subject ("PaxVelo sign-in code: …"; My Membership's form sends this same email, next `/membership`, with the same box on its Check your email page) so the phone's notification shows it
- a member who can sign in but gets another email from `/membership/link` (an adult on a Family plan, once the plan's dues are paid, gets the family waiver link) also gets the sign-in email, next `/membership` (not before the dues, and not with a confirm email)
- `hideSigninCode` blanks it in the sent log and server log.
- The box (`code-box` in layout.html) is one input, so the phone can fill it (iPhones only offer codes from Messages and Apple Mail, never Gmail), drawn by site.js as six digit boxes
- the sixth digit sends the form, once (a tap on Sign in just after is ignored; `pageshow` from the back button lets it send again).
- For 2 minutes a repeat submission with the original live session cookie returns to the same page (`signinCodeGrace`). A used code cannot start another session: typed again (a second tap, another device) it goes to the page it was for with no cookie (`errCodeUsed`), not counted as a wrong guess.
- Using a code disables its email link. Five wrong guesses (`signinCodeTries`) disable codes for all pending links for that member. The unused links themselves still work.
- Signed in, the header shows nothing extra (its initials circle went, Karl 2026-12-10: the home page's My Membership card shows it)
- the pages are the same for everyone, so signing in also sets `pv_in` (`signedInMark`: `signedInMarkValue`, `initials` (first letters of the first and last names), `|`, then the first name, URL-escaped; not HttpOnly, path `/`, same 400 days) and site.js fills the circle from it (the home page stays the same for everyone: no greeting).
- A device with an older cookie gets the new one on its next page.
- The same cookie hides the Join buttons for a signed-in member: layout.html's first script adds `signed-in` to `<html>` when `pv_in` is set (before the page draws, so Join never flashes),
  - and site.css hides every `.join-link` (the top bar's Join, the footer's Join, Join PaxVelo after Join ride or an RSVP, Join the club by the newsletter signup).
- `markSignedIn` (wrapped round every route) keeps it in step on each GET with `pv_signin`: sets it for a device signed in before it existed, clears both when the session is gone; signing out clears it.
- The day's first page with a session (`sessionSeen`: `Seen` moved on) also re-sends `pv_signin` and `pv_in` with another 400 days, so a device in use never signs out; one unused for 400 days does (browsers cap cookies at 400 days).
- Signing in and each day's first page also set `Member.LastSeen` (kept after signing out); the admin member page's line under the name shows "last on the site <date>" or "never signed in" (`Store.LastSeen`: that, or a device's `Seen` from before it was kept).
- Karl chose this per-member date (Dec 2026), admins only, on the member page only (not the Members list).
- `/signin` signed in shows who, My Membership, My routes and Club calendar, and **Sign out of this device** (`POST /signout`, ends the session); the member page's sign-out does both.
- Both (`forgetSignin`) also expire `pv_kit` always (it's on `/kit`, so the browser never sends it to the sign-out, and only an unconditional expiry reaches it) and send `Clear-Site-Data: "cache"`; signed-in requests carry `X-Signed-In: 1` (`secureHeaders`) so sw.js keeps no offline copy that could show member photos.
- The My membership link in club emails never signs in (it gets forwarded).
- Signed in (`calBase`: `SignedName`, `Trusted` = dues paid): I'll lead and Add to the Calendar use their name (no name box; the spot keeps `Leader.Member`), a paid-up member's ride skips review (no PIN box),
  - and on a ride they lead (`leaderAs`: `Leader.Member` must match; a name typed on the admin ride form (no `Leader.Member`) matches a paid-up member with that name when no other member has it (`onlyMemberNamed`), else the PIN) Leading this ride? opens with "Signed in as …" instead of name + PIN (works with no club PIN set; `leaderPost` takes it before the PIN) and other groups' I'll lead buttons are hidden.
- Not signed in, the name + PIN forms work as before, with a Sign in link by Your name.

### Dark mode (`look.go`)

- a signed-in member's page has Display → Dark mode (a switch, `data-autosave`, in a `.signed-only` block that site.css hides until layout.html's first script marks `<html>` signed in).
- `POST /membership/look` needs the sign-in (not the page's link) and `sameOrigin`, saves `Member.Dark` and re-sets `pv_in`, which then ends `|dark` (`signedInMarkValue`), so every device they're signed in on turns dark on its next page (`markSignedIn`) and signing out puts the light look back
- site.js turns the page at once when the switch changes. layout.html's first script adds `.dark` to `<html>` before the page draws (no flash).
- The admin and emails stay light.

### Family riders (`household.go`)

- each other adult on a Family plan is in `Member.Household` (their waiver link) and also a member record with `FamilyOf` = the plan holder, sharing that link token, so club emails reach them.
- the waiver an adult signs from the plan's link is filed under the plan holder (`Household`, `RiderEmail`) and counts for the adult's own record (`MemberWaiver`, `signedWaivers`): their My Membership card (no Sign waiver to-do), the ride card, the waiver reminders and the Waivers list; also for an adult who was already on the list (`addRider` leaves their record, no `FamilyOf`), matched by email in any case.
- a rider's `/membership` is their My Waiver page (`adultView`) until their waiver is signed, then their full My Membership (`membershipPage`), without Add an adult or a pay button (the plan holder's).
- `save()` copies the plan's `PaidYears`/`PaidOn`/`Plan` onto riders (`syncRiders`); dues income and the unsigned-waiver list skip riders; a rider's waiver is the household waiver (`householdSigned`).
- their own `/membership` is My Waiver (`adultView`): status, the waiver, a My Calendar tile (`/my-calendar`, docs/rides.md) and Sign out.
- Adults listed by a visitor join club email only after they sign their own waiver or sign in. Their invitation waits for paid dues. An admin can vouch for an address when adding it directly.
- Add, edit and remove from the member's admin page (`saveFamily`, board).
- Correcting an email ends the old sessions, drops pending sign-ins and renewals, and replaces personal, family and calendar links.
- Deleting the plan holder deletes riders; deleting a rider takes them off the plan (`expandFamily`).
- `ensureRiders` makes missing riders at startup.

### Newsletter without joining (`newssignup.go`)

- name + email on `/newsletter` (empty page, and a "Get it by email" section above every issue's colophon, not in previews) post to `/newsletter/subscribe` (same origin, honeypot, fresh form token at delivery even on cached issues, 5/hour/IP, 3/hour/address).
- **Signup bot checks** (join and newsletter, the two forms that add to the member list): the token is in `data-ft`, not the field; site.js copies it in on the form's first focusin/pointerdown/keydown/input, so a script that posts the page's fields sends none (`noScript`: Turn on JavaScript…).
- Each rendering gets a new signed timestamp with a random nonce. One signup per token (`spendFormToken`, spent only once the signup is accepted, so a mistake can be fixed and sent again).
- A new address becomes an email-list-only member (no plan, `newsOnly()`), unconfirmed until it presses Confirm in "Confirm your PaxVelo newsletter" (`sendConfirm`, no pay line); an unsubscribed one gets the welcome-back Confirm; one already getting emails gets nothing.
- The page says "Check your email" for every address.
- Confirm emails are capped and unconfirmed signups dropped after 14 days (docs/email.md, Spam-bot limits).

### Email choices (`emailtopics.go`)

- members switch off the Newsletter or Calendar events on their page (`NoNewsletter`, `NoEvents`, autosaved), or Unsubscribe from everything.
- Each email to members has a `Campaign.Topic`: newsletter for an issue, events when the admin picks About → Rides and events on Email members, none for club news (dues, waivers), which only a full unsubscribe stops.
- Unsubscribe links carry `&from=<topic>`: the page offers that kind first, and Gmail's one-click stops just that kind.

### Join form (`join.html`, `joinDetails`)

- plan (two buttons side by side, `.plan-pick`), auto-renew box, name, email, riding answer, emergency contact, other adults (Family), terms, waiver and signature (site.js fills Print your full name from First and Last name until it's changed by hand).
- Bot checks: honeypot, form token (see Signup bot checks below), 5 seconds at least, 20 signups/hour/IP.
- No phone, except "Your phone" inside Signing for riders under 18 (the guardian's, needed then: `joinRiders`); otherwise members add it on My Membership, whose Your details shows it missing.
- **Renewing on `/join`** (`renewal.go`): for an address already on the list nothing typed is used straight away (anyone can type any email).
- It's kept as `Member.PendingJoin` (30 days) and the address gets "Finish renewing" (Confirm it's me); Confirm applies it: waiver, riders under 18, Family adults, blank details filled in.
- The form's answer is the same for every listed address ("This email is already on our list."), no name, dues or PayPal button, so it reveals nothing about the member.
- Admin Members shows "Renewal not confirmed".
- The plan they picked (`PendingJoin.Plan`) applies on Confirm through `planFor`: an email-list-only address takes it
- Individual → Family when their dues are unpaid or run out within 60 days (`planWindow`), so the listed adults are added
- Family never drops to Individual there (an admin does that, since household riders would lose cover).

### Dues

- PayPal payment links (admins press Mark paid), or with `STRIPE_SECRET_KEY` + `STRIPE_WEBHOOK_SECRET` set, card payments through Stripe Checkout that mark members paid themselves (see Stripe below); the site never touches card data.
- A website joiner's welcome email goes once they're both marked paid and confirmed, in either order (`TakeWelcome`, `welcomeIfDue`); its `{ride_tips}` adds the live "Rides coming up that suit you" list (`ridesFor`).
- Waivers are yearly (Jan–Dec), drawn or typed signature (a drawn one is a PNG in `data/signatures`, `waiver-<id>.png` / `ride-<id>.png`, not in the data file; `Drawn` says there is one; `signatures.go` moves any still in the data file out at start, and the president's backup download puts them back in),
  - minors signed by a parent/guardian, Family members' other adults get private `/membership?t=` links.

### Stripe (`stripe.go`, no Stripe library: form posts to the API, HMAC webhook check)

- `payLink` (used for every Pay button, `{pay_link}`, the confirm email's pay line and the join result) is `/pay/<member>.<sig>` (`payCode`, HMAC of the store secret; never expires, only lets someone pay, so it's safe to forward; a Family rider's goes to the plan holder's).

#### Joining

- with Stripe on, the join answer carries `go` and `pay_url` = the pay link + `?from=join`, and site.js goes straight there after showing the result (no new tab; without JS the result's button goes there)
- `from=join` rides through the pay form into Stripe's success/cancel URLs, and coming back paid shows "Welcome to PaxVelo, <first>!" (`payData.Welcome`: plan, Good through, a Confirm your email alert while unconfirmed, `ridesFor` their level, Calendar / Bike Safety 101 / My Membership).
- GET shows "<year> <plan> dues" with Pay $N; while the plan's `PAYPAL_*_URL` is also set it shows "Pay $N by card" and "Pay with PayPal" side by side and waits for a pick (PayPal payments still need Mark paid).

#### Card and PayPal setup

- (`paysettings.go`, the `#stripe` card on Security → Connections (`connections.go`), linked from Payments; `POST /admin/treasurer/payments/setup`, `president` only; nobody else sees it):
  - the two Stripe keys (password fields; blank = keep; shown only as `maskKey`, e.g. `rk_live_…7Q2x`, never sent back; "Remove the Stripe keys" box), the webhook address to give Stripe (read only), and the two PayPal links (https only).
- A new secret key must start `sk_`/`rk_` and is tried on Stripe (`GET /v1/checkout/sessions?limit=1` with it, `stripeAs`) before it's saved; the signing secret must start `whsec_`.
- Saved as `Store.PaySettings` (who, when; logged) with `Set`: from then on `payCfg` uses those four in place of the conf's `STRIPE_*`/`PAYPAL_*_URL` (an empty one stays empty), everywhere the keys or links are read (`payWays`, `stripe()`, the webhook, Payments).
- The keys sit in `paxvelo.json`, so in the backups and the president's backup download, like the password hashes.

#### Card / PayPal / Both

- switch at the top of Treasurer → Payments (`payWays`, `Store.PayWith`: "card", "paypal", "" = both; `POST /admin/treasurer/payments/with`, board): a way not set up in the conf is greyed out, and switching one off only counts while the other is set up.
- PayPal only: `payLink` is the PayPal link again, `/pay/<code>` 303s to it (a return from Stripe with `?session=` is still finished) and POST starts no checkout; the webhook keeps working while the keys are set.
- Card only, the button is pressed for them by site.js (`form[data-auto]`, like Confirm; not after `?back=1` from Stripe's Cancel, not when paid).
- POST (sameOrigin, 20/hour/IP) creates a Checkout session (`mode=payment`, `price_data` at `DUES_*`, `metadata[member|kind=dues|plan]`, `customer_email`) and 303s to `checkout.stripe.com` (public CSP `form-action` allows it)
- each start is kept as a `StripeCheckout` (`Store.Checkouts`, 180 days, `From` join/pay, `Paid` set by `RecordStripe`)
- `Unfinished(m)` = their latest one unpaid with no payment since (Payments, member page, Finish paying email).
- Paid up: the page shows Good through, plus Renew now within 60 days of running out (`renewWindow`).
- Stripe's answer comes two ways, either enough:
  - `POST /stripe/webhook` (`Stripe-Signature` checked against `STRIPE_WEBHOOK_SECRET`, 5 min tolerance; `checkout.session.completed`/`async_payment_succeeded` with `kind=dues` or `kind=kit`, `invoice.paid` (yearly charge), `customer.subscription.deleted`; a failure answers 500 so Stripe retries, including a payment whose save failed)
  - and the return to `/pay/<code>?session=cs_…` (must be that member's session).
- Checkout settlement checks the member, plan and stored amount under the store lock. A mismatched USD payment appears once with a review note and no dues year. One for another plan than the member is on now (changed since checkout, or a yearly charge after an admin changed it) is marked paid with the note "Paid as <plan>" when it covers the current plan's dues (`Config.Dues`), else review. Subscription renewals keep the agreed price. A payment not in dollars (dues, renewal or kit) is kept once at 0 cents with `Currency` and "Paid 35.00 EUR: review in Stripe" in its note, not marked paid or credited, not refundable from the site; the webhook answers 200.
- Both re-read the session from Stripe (`checkSession`, expanding the fee) and `RecordStripe` once per session id
  - (a failed save leaves it in memory marked `Unsaved` and returns the error; the next try saves it and counts it as new, so `afterPaid` runs only once it's on disk)
  - (`Store.Payments`, `StripePayment`: member, year, cents, Stripe's fee or 2.9% + 30¢ when it hasn't said, `Via`, `Mode=test`)
- a new one adds `nextPaidYear` (a year more when paid up) and runs `afterPaid` (welcome email when due, Family waiver links, as Mark paid) and `alertPaid` (admin phones, Members alerts).
- A new payment also runs the automations straight away (Thanks for renewing, from 9 am).

#### Admin

- Treasurer → Payments (`stripeadmin.go`, `money-payments`, board): the year's card payments (count, new vs renewals, Stripe fees, net; table with a Stripe dashboard link per payment, test/renewal/deleted tags, ≈ on worked-out fees), Started,
  - not paid (last 30 days, `unfinishedFor`), Spreadsheet (`payments.csv`), alerts for keys missing or test mode, and the Card / PayPal / Both switch.
- The member page's Dues card lists their card payments and "Started paying …, not finished".
- Undo on the member still removes the year; full card refunds are available to the treasurer and president on Payments (see Refunds below).

#### Yearly auto-renew (`stripesub.go`)

- the join form (while card payments are on) and the pay page have a "Renew automatically each year" box, ticked by default (unticked on the join form → the pay link gets `&auto=0`; the pay page's auto-press keeps the box as it is).
- Ticked, `startPay` makes the Checkout a subscription (`subscriptionForm`: `mode=subscription`, `recurring[interval]=year` at the plan's dues, `subscription_data[metadata]` member/kind/plan, Stripe's own page says "Renews every year at $N. Turn it off any time on My Membership."; no `submit_type`/`payment_intent_data`).
- Its first payment is the session as usual (the fee from `invoice.charge.balance_transaction`) and keeps `Member.StripeSub` (set in `RecordStripe` from `StripePayment.Sub`).
- Starting a checkout first expires the member's unpaid ones from the last day (`expireOpenCheckouts`, `POST /v1/checkout/sessions/…/expire`), so two tabs can't both be paid
- if two yearly ones are paid anyway, the second goes in `Member.ExtraSubs` (its payment noted "second auto-renew" on Payments) and is cancelled at once (`cancelExtraSubs`)
- one Stripe won't cancel stays there, Turn off and delete cancel every one, and an extra takes `StripeSub`'s place when that one goes (`dropSub`).
- Each later year comes only by webhook: `invoice.paid` → `checkInvoice` re-reads the invoice (every invoice event: newer endpoint API versions carry the subscription under `parent.subscription_details`, so the event isn't trusted for it; the API calls are pinned to `2024-06-20`),
  - and a paid `subscription_cycle` one with `kind=dues` metadata is recorded like any payment (`Session` = the invoice id, `Auto`), adding a year and running `afterPaid`.
- The Renewal reminder skips members with `StripeSub`; the pay page shows "Renews: Automatically each year" and no Renew now.

#### Turn off auto-renew (`renewstop.go`, `stopAutoRenew`, one way for every button)

- My Membership's Dues card (`POST /membership/autorenew`, their token), the admin member page (`/admin/members/{id}/autorenew`, board; also its Retry cancellation) and deleting members, one or many (`stopAutoRenews`).
- It finds every dues subscription: `StripeSub`, `ExtraSubs`, every `Sub` on their payments not in `Member.SubsEnded` (older records kept only the latest on the member),
  - their yearly checkouts from the last 4 days not marked paid (`checkoutHeard`; an open one is expired at Stripe, a paid one gives its subscription; `StripeCheckout.Mode` skips one-offs),
  - and every subscription of those Stripe customers (`GET /v1/subscriptions?customer=…&status=all`).
- Whose it is comes only from metadata (`kind=dues`, `member`), never the email; anything else (kit, other subscriptions) is left alone.
- Each is read first (`canceled`/`incomplete_expired` = already stopped, safe to retry), then `DELETE`d, then read again if the answer isn't `canceled`.
- Stripe's HTTP status and error code decide (`stripeError`): 401/403 = key not accepted
- 404 `resource_missing` counts as gone only when the key's mode matches the payment that started it (`Mode`) and that payment's session or invoice is in this account (`goneHere`), otherwise "not in this Stripe account or mode"
- anything else (a 500) = Stripe didn't answer.
- What's left is `Member.RenewStop` (`Done`, `Left` with why, `Reason`), saved before Stripe is asked (`BeginRenewStop`) and after (`SettleRenewStop`, which keeps items a payment added meanwhile), so it shows after a reload or restart
- it's done only when nothing is left and that save worked (Stripe cancelled but the save failed → the next try reads Stripe, sees `canceled`, saves).
- One at a time (`App.renewMu`).
- The member page's Dues card then shows "Cancellation isn’t finished…" or, for a key problem (`KeyProblem`: no key, refused, wrong account/mode), "Cancellation could not be verified.
- This member may still be charged." with each subscription Stopped / Still on, Retry cancellation, and for the president Fix Stripe connection (`/admin/connections?member=<id>#stripe`: a back link, kept through the Stripe form's save),
  - for other board members "Ask the president to restore the Stripe connection."
- done shows "Auto-renew is off.
- Membership is paid through <date>." (`autoRenewOffText`, only while true).
- My Membership shows "Auto-renew isn’t off yet.
- You may still be charged." with Try again, or "Auto-renew is off.".
- Deleting keeps anyone not fully off: one member → their page with `err=autorenew-delete`; many → the list names them (`kept=` ids).
- `Member.RenewOffAt` is when it was turned off: in `RecordStripe` a subscription in `SubsEnded`, or one from a checkout started before then (local `Started`, else Stripe's `created`), is recorded as dues (note "auto-renew was off") but never taken up
- if it isn't stopped yet it goes in `RenewStop.Left` and `recordPayment` cancels it.
- A yearly checkout started after `RenewOffAt` is the member choosing it again.
- What's paid stays paid.
- `customer.subscription.deleted` (cancelled in Stripe's dashboard, or the card kept failing) clears it too (`EndStripeSub`, into `SubsEnded`).
- Treasurer → Payments has the **Yearly auto-renew** On/Off switch (`Store.AutoRenewOff`, board; off = no box, one-off payments; running subscriptions carry on) with the count on it.
- The subscription keeps the price it started at: after a dues change, existing ones need changing in Stripe.
- Enable the webhook events `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `invoice.paid`, `customer.subscription.deleted`, `refund.created`, `refund.updated` and `refund.failed`.
- Apple Pay and Google Pay need no code: Checkout sets no `payment_method_types`, so whatever is on in Stripe's dashboard (Settings → Payment methods) shows.

#### Card only (`cardOnly`: every plan by card, no PayPal)

- Home's signups list is "Signed up, not paid yet" without Mark paid, the dashboard and menu shortcuts to Mark paid go; the member page keeps Mark paid for cash and checks.
- The admins' New member email (`NotifySignup`) says the card payment marks them paid; with PayPal on too it also says to press Mark paid for a PayPal payment, and PayPal only keeps just that (`signupPayNote`).
- Tests: `stripe_test.go` with a fake Stripe server (`STRIPE_API`).
- Try it locally with test keys and `stripe listen --forward-to 127.0.0.1:<port>/stripe/webhook` (its whsec), or without the CLI: the return page alone marks them paid.

### Member standing (`memberstanding.go`)

- admin Members/Home count by dues, not the email list: Current members (dues not expired), Not paid yet (expired, or joined on the website), Email list only (never paid; Squarespace exports include newsletter sign-ups).
- The president can tick and **Delete them** (waivers are kept; `relinkWaivers` gives them back to whoever is added later with the account email, at startup and on every new member; an email change records the new one on their waivers as `Account`, keeping `Email` as signed),
  - and fix years paid, join date and email status in a member's Membership record box (sends nothing).
- Members also has **Not confirmed** (`dues=unconfirmed`, shown while there are any): everyone whose email isn't confirmed.
- Newsletter signups never confirmed (`pendingNews`, often bots) appear only there or in a search, and the other tabs and their counts leave them out until `tidyUnconfirmedNews` drops them after 14 days.

### Site-move email (`moved.go`)

- for members who paid on the old site.
- Members → tick → **Mark paid & send site-move email** (or the member page button) marks them paid if needed and sends it instead of the welcome (`MovedSent` records it).
- Editable on Email.
- `{dues_expire}` = `DuesExpire`: the join day, the year after the last year paid; shown on the member list, member page and /membership ("Good through").
- **Paid follows the expiry** (`dues.go`): `Member.Paid()` is today ≤ `DuesExpire`; `PaidYears` are membership years from the join day.
- Mark paid adds `nextPaidYear` (new member: a year from joining; lapsed: the year ending 6–18 months out); "Renew early" on a member page adds a year; Undo removes the latest year.
- Join days use `TIMEZONE` (`clubTZ`).
- Waivers stay Jan–Dec.

### Club kit

- (`kit.go` store, `kitpage.go` public `/kit` storefront, cart and checkout, `kitadmin.go` + `admin-kit.html` Members → Club kit, board only)

- the yearly Jakroo bulk order.
- `Store.Kit` (`KitShop`): items the board builds:
  - photo, `MemberPrice` = subsidized, `Price` = regular,
  - `Options` = up to 3 choices besides the size, like Gender: Men, Women, Youth and Fit: Standard, Relaxed, Slim (admin types one a line, `parseKitOptions`;
  - `Variants` = every mix, "Men, Slim"; lines keep it as `Opts`; the totals table has a row per mix and the spreadsheet a column per option),
  - `Limit` is how many pieces each member gets at the member price across the whole round. `reservedLimits` counts discounted pieces in their other orders, including shared limits. The shop shows the remaining savings and switches to the regular price once the limit is used. Extra pieces get separate `Full` lines.
  - A discounted line kept in the cart after a piece is hidden or its options change still counts toward the shared limit.
  - **Counts with** (`Shares`, another piece's ID, the edit box's select of pieces that share with none) makes one member-price count between pieces, like a Women's jersey of its own with the Club jersey:
    - `group` follows it (a removed piece ends the chain), `kitLines` (placing or changing an order) uses one count per group in the store's order,
    - `SaveKitItem` keeps one `Limit` across the group (a piece joining takes the group's; otherwise the one saved goes to all),
    - and when a piece's prices, `Limit` or `Shares` change it prices this round's unpaid orders again (`repriceKitOrders`; not paid ones, nor part-paid by card), so carts filled before follow the new rule,
    - and the saving's tooltip says "Counts with <names>" (`SharedWith`, pieces on show),
  - sizes, hidden; unpriced = not shown; seeded jersey + bibs once,
  - order window (`Open` + `Closes`; Taking orders needs a last day that hasn't passed; `Opened` = the day it last opened), **Paying by card** (`kitcard.go`, while Stripe is set up, `kitCardOn` = `payCfg().Stripe()`):
  - Starting card payment checks paid-up membership and the open cart again, even from a previously opened checkout.
  - the checkout shows Card fee and **Pay $N by card** (`POST /kit/pay`, sameOrigin, 20/hour/IP) → a Checkout session with two lines,
  - what's left to pay (`Due` = `Total`, after any survey thank-you, less `CardPaid`) and "Card fee" (`kitCardFee`: grossed up so Stripe's 2.9% + 30¢ leaves the club the total; the member pays it), `metadata[kind]=kit`, `member`, `order`, `credit` (the `Due` it pays)
- back to `/kit/checkout?t=…&order=N&session=cs_…` or the webhook (`checkout.session.completed` with `kind=kit`). Older returns without an order number match the stored card session.
  - → `checkKitSession` (re-reads it from Stripe, must be that member's)
  - → `PayKitOrder` adds it to `KitOrder.Cards` once per session (`KitCard`: cents, Stripe's fee, `Credit`, intent, test mode, a note when something is still to pay or it paid twice)
  - and marks the order paid once `CardPaid` covers the total and sends the **receipt**:
    - `kitmail.go`, `sendKitReceipt`, sent log kind Kit receipt, `SendMine` so it has their My membership link;
    - "Your club kit order #N", each piece with its choice, quantity and price, the survey thank-you, Total, "Paid by card: $N, card fee included", "We’ll email you when it’s ready to pick up." (no place: that waits for Ready) and a See my order button to `/kit/checkout?order=N&t=…`
- Mark paid sends it too
- `KitOrder.Receipt` (the day it went, set by `TakeKitReceipt` before sending) keeps it to one per order, whether the return, the webhook or an undo and Mark paid again hears of it
- the paid page says "Receipt sent to <email>" (an order changed after its checkout started stays open for the rest, the page showing Paid by card and Pay the rest; an order with card payments isn't deleted when emptied).
- A failed save leaves the payment marked `Unsaved` and answers 500; the retry saves it.
- Older data's single `card` moves into `Cards` on load (`moveKitCards`).
- Admin: a Card tag per card payment (amber with a note, and on unpaid orders), "$N by card" in the sums (title: what Stripe kept), Orders sheet columns Paid by card and Stripe fees; the PayPal box is hidden (its link kept) and the kit email says pay by card.
- Not in the treasurer's books (kit never was); full refunds are available beside each card payment (see Refunds below).
- Without Stripe: `PayURL` (a PayPal.me link gets `/<total>USD` added, `PayLink`), `Round` (Start next year's order; old orders kept, `?round=`).
- Members order from a small shop like a Shopify storefront (`kit.html`, one template, `kitView.View` picks the page):
  - **`/kit`** the pieces as a grid of cards (square photo, Save $N badge, member price with the regular price struck through, "✓ N in your cart", `InOrder`) under a bar with the shop's name,
  - Open now/Closed right now and **Cart** with a count (`CartCount`)

#### `/kit/p/<id>`

- one piece (404 for unknown or hidden), the photo (a **Back photo**, `KitItem.Back`, its own upload on the item's edit box with `back`/`back_remove`, shows on store cards under the pointer, `.kit-alt`) beside its options and size as boxes,
  - Find my size → Jakroo's fit and sizing guide (`kitSizeURL`), How many with − and +, **Add to cart** → `POST /kit/add` → back to the piece with `?added=1`,
  - which opens the cart drawer (`#cart`, `.kit-drawer`: slides in from the right; site.js opens it from Cart too and closes it on Esc, ×, or a tap outside; without scripts Cart is a link to the cart page), then Details and More club kit
- visitors get Sign in to order (`SignInURL`, back to the piece), lapsed members Renew to order

#### `/kit/cart`

- Cart actions update the drawer, quantities and totals in place. Changing quantities preserves an unsaved note. Checkout still opens its own page.
- the lines with − and + (`POST /kit/qty`, the buttons' `qty` or the box's `n`; 0 takes it out), Remove (`/kit/remove`, from the drawer with `back` to the page it was on), the note (`/kit/order`) and the order summary with **Check out** (`CanCheckout`)

#### `/kit/checkout` (on phones the order shows first, above Contact)

- Contact, Pickup (`PickupPlace`: the order window's **Pick up at**, `KitShop.Pickup`, `SetKitPickup`, default `kitPickup` Old Line Cycles; also in the kit email, and in the order's status once it's Ready) and Payment (Pay $N by card, the PayPal link, or "We'll email you how to pay") beside the order,
  - once paid the same page shows Thank you and the order (`kit-placed`), with **Order more kit** while the shop is open to the member.
- The default checkout shows the cart or, if there is none, the latest paid order. Receipt links select a specific order from that member's current round. A member with no orders or a lapsed member with an unpaid order goes back to the cart.

#### Paying needs the order open (`CanCheckout`, `kitPay`, `PayLink`)

- once it closes the board orders from Jakroo, so an unpaid order can't be paid and the store and cart say "Not paid before the order closed, so it isn't in this order" (`Missed`)
- a Stripe page opened before closing still records when paid.
- While it's open, My Membership's To do has **Pay for your club kit** (`KitToPay`, `data-todo="kit"`, the amount due and the last day).

#### Pieces the store no longer offers as ordered (item hidden or removed, a size or option changed)

- stay in the member's order when they change something else (`placeKitOrder` keeps those lines, fewer if they lower them), never added to.
- A card payment over the order (pieces taken out while the card page was open, or after paying part) notes "$N more than the order" on the card, for a refund.
- Every link keeps `?t=` (`U`) for members on an emailed link
- all through `ChangeKitOrder`, which prices the whole order again (`{kit_link}` placeholder; **Write the kit email** fills the Email members draft; cookie `pv_kit` on `/kit`;
  - My Membership shows a paid-up member the Club kit tile whenever the shop has items (`KitShow`, `KitStatus`: green, the order's status (`KitPaid`, see Order status below), "In your cart · $N", "Order open until …" or "Closed right now"); while the order is open and theirs isn't paid the tile glows soft red (`.mm-glow`, breathing unless reduced motion)
  - The Membership box lists the cart and each paid order under **Club kit** (`#kit`), with a separate order number, pickup status and receipt link for each purchase.
  - the paid page's My Membership button goes to `/membership#kit`)
- only paid-up members (`Member.Paid`) get the form
- Paying locks that `KitOrder`. Adding another piece starts a fresh cart in the same round. `memberOrders` puts the newest unpaid order first for cart edits, reminders and checkout. The store and cart list the paid orders separately. The board sees each order number, and the spreadsheet and size totals include every order.
- Lines keep `Reg` (regular price then): the club's share (`Subsidy`) shows as "club pays" by the order totals.
- While open, `/kit` shows "N members ordering" once there are 3 distinct members (`kitShowCount`).
- Two seeded automations (`seedKitAutos`, triggers `kit_closing` and `kit_joined`, only sent while it's open, docs/email.md):
  - **Kit order closing** (3 days before the last day, paid-up members without an order) and **Kit for new members** (a day after a first payment made since `Opened`, no order yet).

#### Order status (`KitOrder.Stage`, `kitStages`)

- a paid order is Paid (`""`), then the board moves it to **On order** (`ordered`), **Ready to pick up** (`ready`), **Picked up** (`picked`):
  - each paid order's status box on the Orders table (`POST /admin/kit/orders/{id}/stage`, `SetKitStage`, paid orders only),
  - and **All on order** / **All ready to pick up** (`POST /admin/kit/stage`, `MoveKitStages`: this year's paid orders, only forward, never back from Picked up).
- Members see it on the Club kit tile ("Paid", "On order", "Ready to pick up at <place>", "Picked up"), the Club kit row, the kit store's "Paid" line (in place of "Your order is in.") and the paid page (`StageLine`: the pick-up place shows only once it's Ready).
- Mark not paid clears it; the spreadsheet's Who ordered what sheet has each order's status.
- Setting a status sends no email.

#### Survey thank-you

- (the "Money off for answering a survey" switch, `SurveyOn`, with `SurveyID` + `SurveyOff`, on the order window form; switching it off keeps the survey and amount, and on needs both): while on,
  - members who answer that survey signed in (`AnswerByMember`, so a public survey counts only when signed in) get the amount off their order once (`KitOrder.Off`, capped at the pieces, `Discount`; `Total` = pieces − it; the club pays it, so it counts in `Subsidy`).
- An unpaid order's `Off` is worked out afresh on every read (`kitOff` in `Kit`, `KitOrderFor`, `placeKitOrder`), so answering before or after ordering both count and turning it off takes it back; Mark paid keeps it as it was.
- `/kit` shows "<survey> survey · $10 off for answering" until they've answered, then "✓ Thanks for the survey response, <first name>! $10 off · Discount applied when you check out" (`SurveyApplied`),
  - "Save $10.00 from Survey" under the first piece's saving and "Thanks for the survey response, <first name>!" above the total. The discount applies once per member per round. After a paid order uses it, the store and signed-in survey page stop offering it.
- the survey page shows "$10 off your club kit order" while the kit order is open
- the kit email gets a line with the survey link
- the Orders sheet has a Survey off column.
- Admin: Mark paid, totals by item and size (`Tally`, by item number so a renamed piece stays one item; each cell the paid count, then "+N" not paid yet), each order one piece a line, card notes shown under Paid,
  - and **Spreadsheet** (`kitsheet.go`, `/admin/kit/orders.xlsx`, an Excel workbook from `xlsx.go`: text stays text, money is numbers):
  - **Who ordered what** (first; every order, paid or not, by last name, one row per piece: member, item, options, size, qty, Status (Not paid yet, Paid, On order, Ready to pick up, Picked up), phone, email, order #, their note on the first row; a filter on the heading, so it's also the pickup list),
  - **Jakroo order** (a row per item, each option in its own column (Gender, Fit), size, To order (paid), Not paid yet; then each item's total and All pieces),
  - and **Orders** (one row per order with its money, then All orders and Paid orders totals). kit.md's words wrap the store (Intro above, Body below)
- the store is its own panel (`.kit-shop`) so it reads apart from kit.md's words, which the page editor changes and the store's lines (name, Open now/Closed right now, pieces) it doesn't
- removing kit.md makes `/kit` the team store again.

### Kit 3D view (`kit3d.go`, `web/static/kit3d.js`)

- an item's form takes a **3D model**: the maker's blank `.glb`, e.g. Jakroo's `Forza2.0_Mens.glb` from the 3d_models files their product page loads; checked only as glTF 2.0 binary with a matching length, 16 MB max, `KitItem.Model`.
- and a **Print file**: the flat print they render, every panel laid out, e.g. their `…-output.svg.png`; saved as a 2048 px square JPG on white, stretched not cropped since the model maps the whole picture, `KitItem.Print`; the box is `data-full` so photos.js doesn't shrink it first.
- Remove 3D takes both off.
- With both (`Has3D`) the piece's page has a **3D** button on the photo: the first press makes site.js load `/static/kit3d.js?v=` and the two files (nothing loads before), and it switches between the 3D canvas and the photo. kit3d.js is plain WebGL 1,
  - no library: reads the .glb (node transforms, uint16/32 indices, interleaved buffers), puts the print on parts whose material name has "Design" (else the biggest part's material), the rest in their own colours, lights that sit with the viewer
- drag turns it (side to side only on touch, so the page still scrolls, `touch-action: pan-y`), arrow keys too
- draws only on a change.
- If anything fails the button goes and the photo stays.

### RSVPs

- (`rsvp.go` store, `rsvppage.go` public, `rsvpadmin.go` + `admin-rsvp.html`; Rides & events → RSVPs, every admin)

- invitations members answer (`Store.RSVP`, `RSVPEvent`: title, date, time, place, details, `AskBringing`, `Closes`, `Closed`; `RSVPReply` per member: answer yes/maybe/no, `Guests` + `Who`, `Bringing`, note).
- Each email's `{rsvp_<id>}` (`rsvpLinks` in `personalize`) is the member's `/rsvp/<id>?t=<token>`; open ones are offered in the Send an email editor (`EmailPieces`, `rsvpPieces`).

#### Write the invitation email

- fills the draft (`rsvpInvitation`).

#### Follow-ups (`rsvpmail.go`)

- Send an email's Send to also lists each invitation coming up or in the last 30 days (`rsvpFollowUpDays`, plus the one picked) as groups `rsvp-<id>-yes|going|answered|waiting` ("December Meeting: coming", "coming or maybe", "everyone who answered", "haven’t answered" = current members, only while open)
- worked out when it goes like any group, members only (calendar answers have no email), a removed invitation reaches nobody (`rsvpMatch` nil, never Everyone).
- The RSVP page's **Email them** (coming or maybe; and under who hasn’t answered) opens `/admin/email?to=<group>` with it picked and About = Rides and events.
- The page is noindex, `Referrer-Policy: same-origin` (not no-referrer: that sends `Origin: null` and `sameOrigin` blocks the post), shows place/details only from a member's link,
  - and from one the guest list (`Going`: yes then maybe, name, +guests, who, bringing; off with `HideGuests`, "Members see who’s coming") and Add to my calendar (`/rsvp/<id>/calendar.ics?t=` and `/rsvp/<id>/google?t=`, a redirect to Google Calendar; 2 h, or all day without a time. Calendar descriptions link to the public invitation and omit the member token; also `{rsvp_<id>_calendar}` / `{rsvp_<id>_google}` in emails, written into the invitation),
  - and the Where card's Directions + Add to calendar buttons (`appleDevice` by User-Agent: Apple Maps and the .ics on iPhone/iPad/Mac, else Google Maps and Google Calendar; "Also:" the others plus Waze; maps get `MapAddress`, the place from its first part starting with a number; the email's `{rsvp_<id>_directions}` is `/rsvp/<id>/directions?t=`, which picks the same way),
  - saves nothing from a test email’s `test` token. A preview omits private directions, place, guest names and details
- answers change until `IsOpen` ends (closed, past `Closes`, or after the day).
- Admin: counts (coming incl. guests), who's bringing what, current members who haven't answered, CSV (`csvSafe`), remove answers (a row's Remove, or tick several → the Members-style `bulk-bar` → Remove them; Undo, `RSVPBook.Dropped`),
  - Remove the invitation (in the actions and on each list row; Undo, no confirm, like Treasurer lines; every Undo notice shows only on the page a Remove returns to, `?undo=1`/`justRemoved`, never again later).

#### On the club calendar (`rsvpcal.go`)

- "On the calendar" on the invitation form ties it to a calendar event (`RSVPEvent.Ride`, a RideOcc key; events only, not rides; preselects the only event on its day, `guessRide`; an empty date takes the event's).
- The calendar then shows the head count on the event (`cal-lead`) and in its hover card who's coming with +guests and what they're bringing (`cal-pop-rsvp`, `RideOcc.RSVP`, short names via `shortName`, first 8; a hidden guest list = counts only).
- The event page gets an RSVP section (shared templates in `rsvp-parts.html`: `rsvp-answer`, `rsvp-guests`) with Directions / Add to calendar / Share
- from a member's link (`?t=`) it's their form (posts with `back=<key>` and returns there), full names and the private place
- anyone else gets "Email me my link" (`POST /rsvp/<id>/link`, signed form token and honeypot, delivery only to confirmed active addresses, same answer for any address, 5/hour/IP, 3/hour/address; the email links to the event page).
- The RSVP page links to the event.

#### Anyone can RSVP (`RSVPEvent.Public`, a box on the invitation form)

- the event page shows the answer form to everyone without a member's link (instead of Email me my link), posting to `/calendar/ride/<key>/rsvp` (`rsvpPublicAnswer`: honeypot + form token + 20/hour/IP, up to 300 such answers)
- saved with `Member` below zero (`RSVPReply.Public`, numbered by `RSVPBook.NextGuest`), no email, and the browser's hashed `pv_rider` code (`Device`, imin.go) so the same browser sees and changes its answer (`ReplyByDevice`).
- They count like members' answers, show "From the calendar" on the admin page and get no reminder.

#### Day-before reminder

- (`rsvpreminder.go`, built-in row "RSVP reminder" on Communications → Automations, editable, switch = `RSVPBook.ReminderOff`, deletable like the other built-ins): from 9 am the day before (catching up until the day),
  - each yes/maybe answer gets it once (`RSVPReply.Reminded`, marked first, kept when the answer changes)
- pieces `{event} {when} {your_answer} {place_line} {directions} {rsvp_link}` (`fillRSVPReminder`)
- an invitation skips it with "Remind them the day before" unticked (`NoReminder`)
- the event page shows "Reminder <day>" / "Reminder sent to N".
- The answers table is `tight cards` (cards on phones).

### Surveys

- (`survey.go` store, `surveypage.go` public, `surveyadmin.go` + `admin-surveys.html`; Communications → Surveys, every admin)

- `Store.Surveys` (`SurveyBook`).
- A survey has a title, a line under it (`Details`), a last day (`Closes`), `Closed`, and **Who can answer**: Anyone, name optional (default) or Members only, signed in (`MembersOnly`).
- Questions (`SurveyQuestion`, kinds `one` / `many` / `pictures` / `rating` 1–5 / `short` / `long`, `Required`, up to 40, choices one a line, up to 20) are edited in one form with no scripts: each button (Add a question, move up/down, Remove) saves the whole form first (`do=add|up-i|down-i|del-i`)
- a question keeps its `ID` across edits, so its answers stay with it (a removed question's answers stay in the data, unshown).

#### Pictures (a kit design vote)

- one choice among pictures; `Photos` runs beside `Options`.
- The editor form is multipart: More pictures takes several files at once (`savePhotoFile`, shrunk in the browser first by photos.js; to `data/media`), each a choice named from its file name (`Design_A.png` → Design A), renamed in its box; a picture's Remove is `do=delpic-i-j`.
- The form may only keep pictures the question already had.
- Renaming a picture moves its votes with it (matched by the picture, in `SetSurveyQuestions`); renaming a text choice does not.
- The survey page shows them as tap-to-pick cards with a Full size link; results show each bar with its picture.
- A new survey starts with one blank question; it isn't open until every question has words and choice questions two choices (`Ready`).
- Public page `/survey/<id>` (noindex, unlisted; share the link from its admin page): honeypot + form token + 20/hour/IP; picks not offered by the question are dropped (`cleanPicks`).
- Signed in (`signedIn`), the answer is the member's (`Member`, name from the member list, one per member, changed in place from any device).
- Not signed in on a public survey, the name box is optional and the browser gets `pv_survey` (path `/survey`, HttpOnly, 400 days; stored only hashed, `deviceHash`) so it sees and changes its own answers; up to 1,000 such answers (`maxPublicAnswers`).
- Members only and not signed in: Sign in to answer (`/signin?next=/survey/<id>`) and Join; a post is refused.
- Admin: results per question (bars with counts and %, a rating's average, typed answers with names), answers newest first (Member tag), Remove an answer (Undo, `SurveyBook.Dropped`), spreadsheet (one row a person, one column a question, `csvSafe`), Stop taking answers, Remove the survey (Undo).
- Names typed on a public survey aren't checked: use Members only for anything that counts.

#### On My Membership (`membershipView`, `mySurvey`)

- every open survey, public or members only, newest first, under Open surveys after the status list (not for newsletter-only records): its name, Answered (the member's own answer, any device) or its last day, and Answer / Change my answers to `/survey/<id>`.
- From an emailed My Membership link the member may not be signed in on that device; a members-only survey then asks them to sign in.

#### Results for members (Karl, 2026-12-10)

- a survey that took answers and stopped (`Ended`: ready, not open, at least one answer) shows signed-in members its results on its own page (`MemberResults`: each choice, picture and rating question as bars with %, a rating's average, their own pick marked `.mine`; typed answers stay with the admins)
- not signed in, Sign in to see the results.
- `/surveys` (`surveysPage`, signed in, else `/signin?next=/surveys`) lists Open (Answer / Change) and Results; My Membership's Surveys tile goes there and shows while any survey is open or ended ("N open", "All answered" or "Results").

### Refunds

- The treasurer or president can refund a full Stripe payment under Treasurer → Payments or Members → Club kit.
- Confirm the amount beside the original payment.
- A kit refund includes the fee paid by the buyer.
- The Stripe key needs permission to read and create refunds.
- Enable the three refund events listed above on the endpoint for the corresponding Stripe mode.

- A successful refund removes the membership year credited by that payment or subtracts its kit credit.
- Other payments still count.
- A dues refund leaves future auto-renewals active.
- Turn off auto-renew on the member record separately when needed.
- Original payments and processing fees stay in the payment history.

- The portal saves the request before contacting Stripe.
- Retry refund recovers a lost response.
- Check refund refreshes a pending result, and signed Stripe events update it automatically.
- Failed or canceled refunds require review in Stripe.
- Partial refunds and refunds initiated separately in the Dashboard require manual reconciliation.
