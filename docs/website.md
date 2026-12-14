# Website: pages, photos, video, apps

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Content pages

- `content/<page>.md` = pages (add a file = add a page; `##` headings get anchors; `fold: yes` makes each `##` section tap-to-open on phones, used by Our Rides; look: docs/look.md, Club pages look).
- Admin edits override the GitHub version (revert per page).
- Formatting: `content/README.md`.
- Placeholders: `{strava}`, `{kit}`, `{pay_link}`.

### Card editor (the page editor's default, "Easy editor")

- `cardEditor()` in the `page-edit` template parses the Markdown into cards (settings, title, paragraph, section heading, columns from `###` runs, photos, buttons, lists, ride details, notes, club pieces like `{membership-plans}`) and writes it back into the same textarea, so saving/preview/GitHub are unchanged.
- Cards keep their original lines until edited (untouched pages save byte-for-byte); anything it can't represent becomes a raw "Text" card.
- Paste keeps only bold/italic/links.
- Round-trip check in the browser console on an edit page: `f=document.getElementById('page-form').cards; f.text(f.parse(src))===src`, and `f.rewrite(f.parse(src))` should preview the same.
- "Edit as text" switches to the old editor (remembered per browser).

### Page editor (Website → Pages, "Edit as text")

- toolbar types the Markdown marks (Bold, headings, lists, link box, Insert… for columns/fact tables/placeholders), Ctrl+B/I/K/S, unsaved-changes warning.
- Live preview posts the text to `/admin/pages/<file>/preview`, which draws the page with the real templates minus scripts and animations into a sandboxed frame; nothing is saved.

### Uploads

- JPG/PNG resized to ≤2000px, EXIF stripped, saved as JPG (PNG with alpha stays PNG); WebP/GIF kept.
- Max 20 MB; every upload box shrinks photos in the browser first (`web/static/photos.js`, inlined into site.js's page script and the admin pages), so big iPhone photos go up as ~2000px JPEGs.
- JPEG and PNG uploads over 60 megapixels are rejected before decoding. The same ceiling applies to phone crops and gallery copies made from older files.
- Server keeps ≤2000px at quality 86 (steps down to 1800/1600 past 800 KB).
- Gallery adds 1440/960/480 copies (missing ones made at startup, `sizeOldPhotos`).
- Every handler that takes files calls `allowSlowUpload(w)` (main.go) before reading the form: the server's 30 s request / 60 s answer limits otherwise cut off a batch of photos sent on a phone signal (10 minutes instead; the video upload sets its own hour).
- Names typed on public forms go into admin and club-inbox emails through `mailLiteral` (emailfmt.go), so they never become links.

### Newsletter editor preview (issue page, screens 1100px and wider)

- a sticky pane beside the form (`.issue-split`, `.issue-live`) shows the issue as the form has it, unsaved:
  - half a second after any change the whole form posts to `/admin/newsletter/<id>/live`
    - (`liveIssue`: `issueFromForm` without saving uploads, `newsView.Beside` drops the "Back to editing" line, `livePreview` in pages.go strips scripts and animations, as the page editor does)
    - into a sandboxed `srcdoc` frame drawn at 1280px (Computer) or 390px (Phone) and scaled to fit.
- Clicking into a block scrolls the preview to it (`s-<id>`) and keeps it there through redraws until the preview is scrolled by hand; links don't go anywhere (In this issue links scroll).
- "Preview beside" turns it off, remembered as `issuePreview` in localStorage; the page widens while it shows.
- Save and preview still opens the full page.

### Photo framing (`focus.go`)

- cropped photos store `"x% y%"` or `"x% y% zoom"` (zoom 1–4); `focusStyle` draws it (object-position, plus scale + clip-path when zoomed; rounded boxes set `--r` in site.css).
- One admin tool everywhere: `openFraming` in admin.html (drag, zoom, live previews of each shape in `FRAME_SHAPES`; `framingStyle` mirrors `focusStyle`).
- Used by home photos, board, newsletter photos/strips, gallery photos (`focus-<id>`, autosaved), and page photos (`![alt](photos/x.webp#focus=40,30,1.5)`).
- **Newsletter story photos** (big story, story, banner) also have Shape / Size / Place menus under the caption (`Story.PhotoShape/PhotoSize/PhotoSide`, cleaned by `photoLayout`; "" = the usual): Shape Standard (3:2 / 4:3), Wide 16:9, Square, Tall 4:5,
  - Whole photo (uncropped, framing ignored and the framing button off), and for big stories and banners As tall as the text (`fill`: stretches beside a long story on screens over 1000px, 4:3 below).
- Size Small/Medium/Large: in big stories and banners the photo's share of the width (medium usual); in stories 45%/70%/100% above the text (large usual) or 30%/40%/55% beside it.
- Place: big stories and banners Right (usual) or Left
- stories Above the text (usual), Left or Right (floated, text wraps; full width under 480px). site.css: `.shape-*` on `.nl-media`, `.ph-*` on the section (`nl-ph` template)
- the framing tool previews each shape (`story-<shape>` in `FRAME_SHAPES`, `storyForm.Shapes`).
- The email version always shows the whole photo.

### Home video

- Home video (`herovideo.go`, `Store.HeroVideo`; Website → Home photos → Top video, board): two finished uploads made in an editor, **Computer video** (wide, best 1920×1080) and **Phone video** (tall, best 1080×1920), AV1 only, about 3,000 kb/s (`heroKinds`, `bestVideoRate`).
- **Never re-encoded:** `uploadHeroVideo` streams the upload to `data/video-uploads` (not served: camera files carry GPS), checks it with ffprobe (`probeClip`: must be AV1, `err=video-codec`; computer wider than tall, phone taller than wide),
  - then copies only the picture into an MP4 with `-c copy` (no sound/subtitles/data tracks/chapters/metadata, `+faststart`), takes a `.jpg` still of the first frame,
  - and puts it live at once (`computer-<stamp>.mp4`, `phone-<stamp>.mp4` in `data/media/video`).
- `HeroFile.Type` carries the exact codec (`av1Type`: `av01.profile.levelM.depth`); `videoWarnings` (bigger/smaller than best, over 4,500 kb/s, over 60 s, HDR) show on the admin page but never stop an upload.
- Home page: `<source media>` picks phone (≤767px) or computer; no phone video = phones play the computer one cut to fit, no computer video = computers show the top photo.
- Browsers that can't play AV1 (older iPhones/Macs), data saver, and a computer with only a phone video keep the still under it (site.js removes the `<video>` when no source `canPlayType`); reduced motion gets the top photo.
- Off = the top photo.
- `cleanVideoFiles` at startup deletes every file in the video folder no video uses (older versions' clips and loops) and the uploads folder. ffmpeg/ffprobe: `FFMPEG` env names ffmpeg if it isn't on PATH; deploy/setup.sh installs it; the page warns when it's missing.

### Home photos

- Photos: `content/photos/hero.webp` (1500px, plus square `hero-phone.webp`), `ride.webp`, `giving.webp` (~1000–1200px).
- **Home photos** (`homephotos.go`, Website → Home photos, up to 15 saved): `{home-photos}` (beside All riders welcome) is a mosaic of the first `mosaicPhotos` (3): one big, two stacked beside it (`.mosaic`; 1 or 2 photos fill it);
  - the rest are kept but not shown (the 2026 redesign dropped the swiping row, its arrows, dots and slideshow).
- A new store starts with `shop-ride`, `ice-cream` (zoomed), `club-kit` (`defaultHomePhotos`; seeded once, `HomeSeeded`, so the live site keeps its saved list: reorder it there).
- Admins can replace the home page's top photo on Website → Home photos → Top photo (`hero.go`, `Store.Hero`; one upload with one framing for every screen;
  - phones get `Hero.Phone`, an 800px square cut at the framing by `heroPhoneCrop`, remade on each save and at startup if missing; empty = the built-in hero files).

### Right-sized page photos (`photosizes.go`)

- uploads (`/media/`) and Instagram covers on content pages get the gallery's smaller JPEG copies beside them (`abc-480.jpg`, `-960`, `-1440`, narrower than the photo only; `copyQuality`) and a `srcset` listing them plus the original,
  - so each browser picks by shown width × screen scaling and nothing is softer than before.
- Each spot says its shown width with `sizes` (never under the layout's: home photos `mosaicSizes(i, n)`, page photo rows `photoRowSizes(n)`, a photo on its own line `photoSizesLone`, Instagram `photoSizesInsta`, the top photo `100vw` in home.html; a zoomed framing multiplies them, `scaleSizes`)
- `renderContent` → `addSrcsets` adds the srcset only to tags with `sizes`, making missing copies on the spot (`srcsetFor`; widths cached in `Site.copies`, a photo that can't have copies is remembered).
- Copies are a cache of the original: deleted ones come back at the next build; Instagram's clean-up keeps them.
- WebP uploads (Go can't read them), see-through PNGs, photos 480px or narrower and the embedded `/photos/` keep one file.
- A different copy format later = change `copySrc`'s extension and the encoder; the new names rebuild themselves.

### Member photos (`/share-photos`)

- spam checks (honeypot + form token), 5 sends/hour/IP, queue cap 300, stored in `data/submitted`, reviewed at Website → Photos to review (one card per sender, all ticked; Approve/Reject in place with Undo; rejected kept 30 days, purged when the page opens).
- **Sharing into an album:** each album page links to `/share-photos?album=<id>` (the gallery list has one Share your photos button at the top, not one per album; phones show two albums a row; an album shows `galleryPage` photos a page, and up to `galleryTail` left over join the page before, `albumPageOf`)
- for a visible album the share page then shows the album's name under the title and sends it in a hidden `album` field instead of the picker (a hidden or unknown album falls back to the picker).
- Same spam checks, limit, review queue and PIN rules; the review card has that album picked, and Approve puts them there.
- **Removing photos** (album admin page, `galleryremove.go`): each photo has a round trash button (`.photo-x`, `do=remove:<id>`, POST)
- with JavaScript the photo goes in place and a dark toast (`.ed-toast`) offers Undo for 12 s, covering every photo removed since it appeared (`do=restore:<ids>`)
- without, the page comes back with `?removed=<ids>` and an Undo flash.
- Ticked photos can be removed together the same way.
- A removed photo moves to `RemovedGallery` (with its place in the album) and its files to `data/removed`, so it's off the website at once; Undo puts it back in its place; it's deleted 30 days later when Gallery or an album opens (`purgeRemoved`).
- Removing a member's shared photo marks it Rejected on Photos to review (so it doesn't come back as waiting); Undo clears that.
- Undoing an approval on Photos to review still takes the gallery copy out for good.
- **The gallery is the photo library:** the newsletter editor's,
  - Board page's and Home photos' (top photo and photo row) "Choose from the gallery" (`/admin/gallery/pick`, `/admin/newsletter/from-gallery`) and an album's "Add to newsletter" copy photos into an issue (own copy, so removing from the gallery never breaks a sent issue).
- Public wording is always "Share your photos".
- **Albums** (Website → Gallery): dragged into order, one can be featured (`Album.Featured`, shown first and big on `/gallery`), and hidden ones (`Album.Hidden`) are off `/gallery`, their pages, the sitemap and the share page's album list but stay in the newsletter's picker.
- List toggles answer in JSON with the list re-rendered (`album-list` template) and an Undo; an album's captions and order save as they change.
- **Club PIN** (Security → Club PIN & access) skips review for photos and ride submissions; 10 tries/hour/IP; also lets ride leaders step down/cancel.

### Minutes

- uploaded on admin Minutes; listed at `/minutes` (unlinked, noindex: open to anyone with the link, `/minutes#m<id>` per meeting, Copy link in admin).
- Word uploads become PDFs via headless LibreOffice when installed (`docpdf.go`; profile in `data/office-profile`); the .docx is kept as `original`; Word files from before are converted at startup.

### Instagram

- via Behold JSON feed (Meta's API route was abandoned).
- Security → Connections → Instagram → paste feed URL → Connect (the Instagram tab keeps the picked posts and the latest-posts list).
- Polled every 3 h (free plan: 6 posts, 1,200 reads/month).
- Falls back to Instagram embeds for posts outside the feed.
- The home page no longer shows the posts (2026 redesign); they show on any page with `{instagram}` (the page editor's Instagram posts piece) and in newsletters.

### Home screen app (`app.go`, `web/static/sw.js`)

- `/manifest.webmanifest` (standalone, icons `app-192.png`/`app-512.png` used as any and maskable; `apple-touch-icon.png` 180px; a close-up of logo-light.svg on tarmac.jpg, the stripes running off both edges, drawn with headless Edge; shortcuts Calendar, My Membership, Ride Waiver).
- The service worker is `/sw.js` (no-cache; `__V__` = site version, a new version empties its caches), registered by site.js: pages come from the network first and a copy is kept (newest 40) only for public pages with no query but `?m=`,
  - never a survey, a response marked `no-store` or `private`, or one with `X-Signed-In` (a signed-in member's view, which may show member photos)
  - the calendar and ride pages send `no-cache` (keepable) only to a visitor with none of `personalCookies` (sign-in, rider, ride email, member, admin) and, for a ride, no RSVP; anyone else gets `no-store`
- `PRIVATE` in sw.js lists what's never kept (admin, membership, RSVP, kit, forms, token links).
- With no signal: the kept copy, else `/offline` (saved at install).
- Versioned `/static/` files are kept too.
- `/calendar/next` and `/calendar/mine` (any query) are network only (`no-store`, in `PRIVATE` too): offline it just fails, no offline page.
- It's the base for push notifications.

### My Membership card (formerly Next ride card; site.js, home page only, look in look.md)

- with the `pv_in` cookie and no `.in-dock`, site.js fetches `/calendar/next` (same-origin, `no-store`; 204/error = nothing) and appends its `aside.mm` (and a `.mm-scrim`) to `<body>`
- when localStorage `pv_nr_closed` equals its `data-key` ("rideKey|todoCount") it comes as just its strip (`.mm-min`: photo, title, to-do count; no ×), so a new ride or to-do brings the whole card back
- × or Esc shrinks it to the strip and sets the key (Esc that shuts the menu or Club menu doesn't).
- The strip still opens My Membership.
- A tap on the strip or the card (not its links/buttons), or on Weather/Comments (which then scroll to `#mr-weather`/`#mr-comments`), opens it: `:root.mm-open` + `.mm.is-open`, `role=dialog`, header/main/footer inert, focus on the down arrow,
  - `history.pushState` to `/membership` and the title "My Membership — PaxVelo".
- Back, Esc, the down arrow, the strip again or the scrim shrink it (after a push it goes `history.back()` and `popstate` shrinks it; Forward opens it again).
- A reload at `/membership` gets the full page.
- The card's To do / Add an adult / rider / details links go to `/membership#id` as a real page load (the URL is put back to where the card was opened first, so Back returns there).
- Its photo form gets the same crop (`myPhoto`); the email and Dark mode switches autosave by a delegated `change` listener: it posts in the background with `X-Autosave: 1` and the server answers 204 (`autosaved()` in look.go; no redirect, so the card and page stay put, `TestSwitchesSaveInTheBackground`); anything else, or a form with a file input (My routes' GPX), submits the old way.
- Join ride (`.mr-join`), You’re in (`.mr-out`, off the ride, "Got it. You’re off the list." toast) and comments (`.mr-cform`) on the ride part, on the card and on `/membership`,
  - post by fetch and never leave for the ride's page (Karl, 2026-12-10: it's all on the card): a `.cal-err` answer (full, closed) or a failure shows as a red toast (`toast(text, true)`, `.toast.bad`) and the button works again
- after a good post the `.mm-ride` is swapped for the one in `/calendar/next?after=<key>` (green "You’re in", or the new comment, "Comment posted" toast), and if that fails the page reloads (no second post).
- No focus moved on load.
- Dragging works too (touch): up on the closed card grows it with the finger (`.mm-drag` shows the rest meanwhile) and opens the sheet past 70px, else it settles back
- dragged all the way up (within 24px of its tallest) or flicked (over 0.9px/ms, 40px+) it fills the screen (`.mm-go`, .26s) and opens the `/membership` page itself (`mmToPage`; Back brings the home page and the card back)
- on phones, down on the open sheet's top bar (or its content scrolled to the top) shrinks it past 100px or a flick
- a drag swallows the tap after it.

### Join ride on ride cards, browser side (site.js; server side docs/rides.md)

- on a page with `.rc-in`, a device with `pv_in` or localStorage `pv_rode` (set when a ride page shows `.out-form` or `/calendar/mine` lists a ride, cleared when it lists none: `pv_rider` is HttpOnly) fetches `/calendar/mine` once and paints the buttons (`rcPaint`, again after the calendar swaps in a month)
- signed in, taps post by fetch.
- The script's strings use `\u2019` escapes because site.js is inlined into every page and tests look for “You’re in” on ride pages. sw.js treats `/calendar/mine` like `/calendar/next`: in `PRIVATE` and network only.

### Ride comments, browser side (site.js)

- `.nr-cbtn` toggles the card's `.nr-cform` (`aria-expanded`, focuses the textarea; Esc in it shuts only the form, stopping the card's Esc).
- Posting it is by fetch like `.nr-form` (`.cal-err` or failure: normal submit; then `/calendar/next?after=<key>` is swapped in, focus goes to the new button and the shared `toast()` says Comment posted; if the swap fails it goes to where the post landed).
- While the form is open, `visualViewport` resize/scroll set `--nr-kb` (keyboard height) and `--nr-vh` on the card so it stays above an iPhone keyboard.
- The ride page's `.rc-form` posts normally (sent once, reset on `pageshow`); Ctrl/Cmd+Enter posts either form.

### Admin app (`adminapp.go`, `admin-app` template, `.app-*` in admin.css)

- admin pages link `/admin-app.webmanifest` (outside `/admin`: browsers fetch manifests without cookies; scope `/admin`, start `/admin/app?app=1` (shortcuts carry `?app=1` too; `id` stays `/admin/app`), "PV Admin", black-P icons `admin-192/512.png`, `admin-touch-icon.png`, drawn like the public icon but logo.svg on white),
  - so adding an admin page to the home screen gives a separate app.
- Both Home screens use `homeView` and the `overview` template. Desktop shows the next seven days alongside Needs attention, with counts for departures, attendance, members, leader slots and approvals. On phones the schedule comes first and expands from three rows to the whole week.
- `weekRides` omits past departures and keeps cancellations separate. `adminSchedule` attaches calendar RSVPs so `GoingCount` includes guests or combines website and Strava riders. The total counts attendance per event. Only club rides count toward leader coverage.
- Search is available on both homes and in the desktop toolbar. After two characters, `/admin/app/search?q=` returns up to eight hits per group. It matches members by name or email, rides by name, place or kind, and RSVP invitations by title or place. Search falls back to `/admin/app?q=` without JavaScript.
- Both frames use the same directory in `attention.go`. The sidebar, section tabs and Tools menu follow the login's permissions. RSVPs are under Rides & events, Club kit is under Members and Phone alert is under Communications. The home menu shows counts for held rides, loaners, unpaid orders, pending waivers and submitted photos.
- The short task pages in `appjobs.go` use the same handlers as the full tools. Buttons return to their own list via `listReturns` and `homeReturn`.
  - **Rides today** (`/admin/app/today`) includes today and tomorrow, cancellations, rider lists, directions, status notes and club email shortcuts. Its badge counts today's remaining departures.
  - **Approvals** (`/admin/app/approvals`) includes only items with actions for the current admin.
  - **Mark paid** (`/admin/app/paid`) is a board tool. Pending signups appear before lapsed members. Card-only clubs keep manual payment controls on member records and omit this shortcut.

#### App frame (`appframe.go`)

- the server, not CSS, picks the frame.
- `?app=1` on any `/admin` URL sets the `pv_app` cookie (`1`, path `/admin`, HttpOnly, SameSite=Lax, Secure on https, 400 days, no identity: functional, admins only, so no banner) even when logged out; `?app=0` clears it.
- Either way (GET only) it then redirects to the same page without `app=`, so reloads and copied links don't carry it.
- `inApp(r)` selects the Home link back to `/admin/app` and the phone header with the back arrow. The desktop sidebar and mobile dock work with either cookie setting.
- `GET /admin` redirects to `/admin/app` with the query intact when the switch is on.
- **Full menu** in Tools opens `/admin?app=0`. **Admin app** opens `/admin/app?app=1`.

- No `display-mode` rules or JS redirect.
- Downloads: every admin link to a file (spreadsheets, CSVs, Markdown report, backup, photo Download) has `download`; in the iPhone home screen app (`navigator.standalone`) admin.html's foot turns those into `target=_blank`, since iOS shows a file in place of the page with no way back; the sheet has Done (`TestAdminDownloadsOpenInASheet`).
- `TestAdminAppFrame` and `TestDemoClubAdminPages` (every page again with the cookie) cover it.

#### Admin alerts (`adminpush.go`, `Store.AdminPush`)

- The bell on the app home links to **Alerts on this phone** below the dashboard.
  - Turn on alerts registers `/admin/sw.js` (the same script as `/sw.js`, scope `/admin/`, so the admin app has its own subscription apart from the club app's ride alerts) and posts to `/admin/push/subscribe`,
  - tying the phone to the logged-in admin (`AdminPushSub.Admin`; the setup password gets no Alerts section, 403)
- switches per kind (`adminAlertKinds`: requests, rides (held rides + loaner requests), photos, members (board only, `boardOnlyKinds`), riders ("Join ride"), waivers (board only); `Off` = turned off; riders and waivers are `optInKinds`: they start off and `On` lists them once turned on) post to `/admin/push/kinds`
- only the owner can read/change/forget a phone.
- Sent by `alertAdmins(kind, m, ttl, who)` through `pushSend` with `Icon` admin-192: `alertHeldRide` (calendar.go), `alertLoaner`, `alertPhotos` (only photos going to review), `alertRequestSent` (only `wantsAnswer` admins),
  - `alertRequestSettled` (the sender, from `mailRequestSettled`), `alertSignup` (public.go), `alertRiderIn` (imin.go: a new rider; one alert per ride, `Tag` in-<key>, body says how many are going),
  - `alertRideWaiver` (ride and loaner waivers) and `alertMemberWaiver` (membership-page waivers, adult or under 18, and the join form's, in one alert; only new ones, not a repeat the store returns).

#### Alert buttons (`pushMsg.Actions`, `alertActions`)

- held rides (Approve), loaner requests (Confirm) and spending requests (Approve) carry that button plus Look first. sw.js keeps them in the notification's data
- a press posts `return=/admin/app` to the same route as the Needs you button (`/admin/rides/{key}/approve`, `/admin/loaners/{id}/confirm`, `/admin/treasurer/requests/{id}/approve`; only `/admin/…` paths) with the admin's login cookie and `X-Alert-Action: 1`,
  - so `auth`/`boardOnly`/`wantsAnswer` apply as usual and `back()` answers `{"to": …}` instead of redirecting: `ok=` → a "Done" notification (`Done`, e.g. "Approved: Hilly Loop")
- anything else (logged out 401, `err=`, no signal) opens the page.
- A plain tap (iPhones show no buttons) opens `URL`: the ride's admin page, `/admin/loaners#q<id>`, `/admin/treasurer/requests#r<id>`.
- `pushsubscriptionchange` posts to `/push/subscribe` with `old`; an admin phone is moved there (`MoveAdminPush`) instead of becoming a ride-alert phone.
- `DeleteAdmin` forgets their phones; backups leave them out.
- The browser pane can't test push: test on a phone.

### Stats

- counts only by design; no per-member tracking.
- Personal dues links bypass click tracking. Older tracking links still redirect without recording the payment address.
- Weekly visitor codes are salted hashes kept until week end; emails use random per-copy tracking codes not tied to members.
- The screen (`statsView`/`statsLong`, `stats.go`; templates `stats`, `stats-long`, `stats-pages` in admin-home.html) has two views, **Week** and **Last 12 months** (`?view=long`).
- **Week** shows one *finished* week (default last week; ‹ › step through `?week=<Monday>`, never the unfinished week, whose visitors are only a number),
  - each count with a change badge against the week before (a % from 20 up, else the difference; tooltip gives the old count): **Visitors** (visitors, page views, % on a phone),
  - **Joining** (visitors to `/join` → members whose `TermsAgreed` falls in the week, riders on a Family plan left out → of those, any paid year; the week before in one line),
  - **Join ride** (riders whose `Added` falls in the week, first club rides,
    - and "from the card": `weekStats.CardIns`, bumped by an Join ride from the home page's next ride card that added a rider (docs/rides.md), a plain count in stats.json, also added up in Last 12 months;
    - and comments: `weekStats.Comments`, bumped by each ride comment (docs/rides.md, Ride comments), never whose or which ride, also in Last 12 months),
  - **Rides** dated in the week or the one after, with their page's visitors (every week added up), ride joins and first rides, and the week's pages and Came from.
- **Last 12 months** has month column charts of visitors (each week's visitors added up, a week counting in the month it starts in) and ride joins on round-number lines (`statsChart.scale`), totals incl. joined and paid,
  - a By month table (looked at Join, filled in, paid, ride joins, first rides), the 12 months' pages and Came from, and Newsletter issues (all time).
- Ride pages count one by one (`/calendar/ride/<key>`, the ride's own sub-pages such as loaner count as the ride; weeks before 2026-12 counted them all as `/calendar/ride`) and are one "Ride pages" line in page lists.
- Joins and ride joins come from the club data, never matched to a visit.
- Email opens and clicks moved to Communications → Overview (docs/email.md).
- `-demo` makes up 26 weeks of counts (`seedDemoStats`), web joins in the last two months, ride joins on the weekly rides of the last 12 weeks and card ride joins in the last 12, comments in the last 6.

### Needs you buttons (`attentionAct` in attention.go, `needs-acts` template)

- Both Home screens (a ride or loaner request whose ride has already left, `rolledOut`, drops off: no leader alert for this morning's ride; a ride with no time lasts the day) list each waiting thing on its own line with buttons that do it in place:
  - a held ride → Approve, a waiting loaner request → Confirm / Decline, a spending request this admin answers → Approve (Reject needs a reason, so it stays on Requests),
  - The Members panel lists unpaid website signups separately for board admins.
- Each posts `return=` the list it is on (`withReturn`; `/admin`, `/admin/app` or a Jobs screen, `listReturns` in appjobs.go) and the handler goes back there with its usual `ok=`/`err=` (`homeReturn`; any other `return` is ignored).
- No Undo: each sends its email at once.
- Board-only buttons are dropped for website admins in `attentionFor`.
- Rides this week with an open leader spot are listed too, except events, cancelled rides and community rides (not the club's to lead).

