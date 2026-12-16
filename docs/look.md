# Look and layout (public site and admin)

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Look (site.css top)

#### Fonts and type

- the club jersey (redesign, Dec 2026): black trim, white on an oyster page, the jersey red, the logo's gold.
- Body Barlow 500, 1.125rem/1.6 (400/500/600; `--font`), headings (`h1`–`h3`) Barlow Semi Condensed 700, line-height 1.05 (`--display`; 600/700), all self-hosted woff2 (OFL.txt), barlow-500 and semi-condensed-700 preloaded (layout.html)
- the admin (admin.css) uses Barlow too
- emails (email.html) and the newsletter keep Poppins.
- Type scale (site.css `:root`): `--fs-display` (section headings, home band h2s, clamp 2.1–3.2rem), `--fs-h1` (page titles, `.page h1`), `--fs-h3` (`.section h2`, sub headings); page titles are `--ink`, not red.
- Keyboard focus: a 3px `--gold` outline with a 2px `--ink` edge for links and buttons (zero-weight `:where`, so fields and components keep their own; none on the header).
- Spacing steps `--space-xs`…`--space-3xl`.

#### Tokens (`web/static/tokens.css`)

- Colour, corner, shadow and ring tokens live once in `web/static/tokens.css`, which site.go puts in front of both site.css and admin.css (site.css keeps only layout tokens: `--max`, `--pad`, `--side`, fonts, `--fs-*`, `--label`, spacing).
- With the **dark look**: `:root.dark`, screen only, charcoal, re-sets only tokens the light look has (`TestDarkTokens`); members.md, Dark mode.
- `--page` is the page background (oyster `#f3f3f1`; `#242424` dark).
- `--bar` the header, menus, dark bands and calendar heading (`#161616` in both looks, with `--paper` light text on it; on it use `--bar-muted` text, `--bar-line` dividers, `--bar-hover` fills).
- `--foot` the footer under the flag.
- `--red-fill` the red behind light text (buttons, badges; jersey red `#d42a20` in both looks) while `--red` is links and outlines (the same red, `#ff6b5e` in the dark look).
- `--gold` focus and stripes, `--dawn-1|2|3` the logo's red/gold/white stripes, `--lv-social|int|elite` level chips (`.lvl-*`) and pace bars, `--wx` weather icons, `--scrim` behind sheets.
- site.css surfaces are `var(--card)`, never `#fff`, except print, signature pad, kit photos and switch knob.
- The newsletter `.nl` re-sets the light tokens so it stays a printed page and keeps everything it had before the redesign:
  - its colours (a `.nl` block in tokens.css after the shared one), 16px text, its fields,
  - and its fonts (Charter serif, self-hosted since 2026-12-10 so it looks the same on every device: `charter-*.woff2`, CHARTER.txt, Apple's own Charter first via `local()`; Poppins 300/500 for its labels: `poppins-*.woff2`, also email.html),
  - never the site's Barlow or `.prose`.
- admin.css re-sets only the few shades it always drew its own way (`adminOwnTokens`), and `TestTokensShared` fails if either file sets any other shared token.
- Tokens, not hex: `--muted`, `--field` (input edges), `--edge` (card outlines on the public site; `--line` for the dividers inside them).
- Every card on the page background, `.ride-card .cal-act .ig .status .confirm-box`, has `--edge` and `--shadow-1`, boxes inside a card neither: `TestCardsLookAlike`.
- `--tint`/`--tint-2`/`--band`/`--ph`, status `--ok|err|warn` with `-bg`/`-ink`, corners `--r-sm` 6 / `--r-md` 8 / `--radius` 10 / `--pill` (never `--r`: focus.go uses it), `--shadow-1|2|pop`, `--ring`.

#### Fields, buttons, messages

- Every field gets one zero-weight rule (`:where(main) :where(input…,select,textarea)`: corners `--r-md`, 2px focus ring, disabled, `:user-invalid`);
- checkboxes/radios are `--red-fill`;
- `.pick` options are rounded tiles, the picked one outlined and tinted red.
- Buttons (all pills): `.btn` (red, `--red-fill`, `--red-dark` on hover), `.btn-quiet` (outlined on the page), `.btn-line` (light outline on the bar, dark bands and photos), `.btn-sm`, `.link-button`.
- Primary and secondary buttons in main content press to 98.5% and show a moving highlight on the submitting button during in-place saves. Both respect reduced motion.
- At 768px and up with hover, forms use tighter field padding and row gaps. Touch layouts give ride choices, form buttons, comment hearts and route actions 44px targets.
- iPhones show `:active` only on a page with a touch listener, so site.js (and admin.html's top-bar script) adds an empty passive `touchstart`.
- Messages (rounded tinted boxes, no side stripe): `.cal-msg` (green, check), `.cal-err` (red, !), `.cal-note` (amber); `.empty`, `.muted`, `.tag`.

#### Home hero

- Home (redesign, Dec 2026; the same for everyone, signed in or not): **hero** (home.html, content.go) is the photo first with no headline: the `#` title is an `h1` for screen readers only (the header has the logo)
- low on the photo the logo's dawn stripes (`.stripes`, `--dawn-1|2|3`), the tagline (the paragraph under the title, `.lead`; one line from 768px), Est. 1997 (`.hero-est`, in home.html, put under the tagline with `order`),
- then the intro's line of links as buttons (`.hero-acts`: content.go makes the first `.btn`, the rest `.btn-line`, and a `/join` link `.join-link`, hidden when signed in) and the social icons behind a divider (on their own row up to 520px)
- no dimming over the photo itself: a gradient behind the words only (`.hero-in::before`, `--bar` mixed, clear at its top to 75% at the bottom; on `.hero-in` so it rises with the words over the My Membership card)
- it fills the screen under the header on phones, 88svh (460–860px) from 768px, 62svh (440–600px) from 1100px
- no next-ride card.

#### Bands

- (`.band`, one per `##`, padding `--band-pad` (3.5rem from 1100px, tighter gaps under headings), `--fs-display` headings; what a band holds sets its look, by `:has`):
- All riders welcome (`{home-photos}` → `.mosaic`: one big photo and two stacked, 7:5 (2:1 from 1100px, words 5fr : mosaic 8fr), `--r-sm` corners) is white (`--card`) with a big heading, words left and the mosaic right from 820px
- its `###` stories (Ride with us / Giving back) sit under a line on the page colour edge to edge (`box-shadow` spread + `clip-path`), each a photo (3:2) beside its words from 820px, words centred on the photo's height (a 1fr row above and below, `::before`/`::after`), sides alternating
- from 1100px the two sit side by side as equal columns, photo on top (16:10) then heading, words, links
- Coming up (`{coming-up}`, calendar.go `comingUpTpl`) has Full calendar beside the heading and the next two rides as board rows under a 2px `--ink` rule
  - (`.coming`, `.cu-*`: day, name + start (+ On/Cancelled, the leader's On note), time, weather (temperature + `wxWord`, the full forecast as tooltip; Zwift for a virtual ride), pace bar (`.cu-bar`, three segments in `--lv-*`, "All levels" for all three; an event shows its kind))
- one row each from 901px, stacked under the name on phones
- Become a member (`{membership-plans}` → `.dues`) is a `--bar` band: words left, three price columns (Individual, Family, First ride Free / Sign the waiver `.btn-line`) with `--bar-line` dividers from 621px, beside the words from 901px
- on phones one short row each (name over its note, price, Join), First ride's button on its own line
- the Join buttons are `.join-link` and First ride's Sign the waiver `.waiver-link` (both hidden signed in: members sign it from the My Membership card, Karl 2026-12-11)
- no Instagram, Next Rides or photo row on the home page (those pieces still work on any page)
- photos are rounded (`--r-sm`)
- only the hero and the full-screen photo viewer stay square.

#### Page widths

- Pages are a centered `.page` column (840px; `.page-wide` 1100px);
- form pages (join, membership, ride waiver/loaner, calendar/new, share photos, unsubscribe, RSVP) add `.page-narrow` (36rem) so title, notes and form share both edges; don't cap boxes narrower inside a page.

#### Computer layouts (site.css end, phones keep one column in the same order)

- ride pages (`ride-page`) from 1100px are the header's width (`--max`) in two columns (`.ride-cols` grid):
- the main column is `ride-a` in the template's order (back link, map at the column's width, title and date, the numbers row (Level as a pace bar, Distance, Climbing: uppercase labels, `--display` numbers), Details with the weather hours across the row, About, Route and Comments, each under a 2px `--ink` rule, `--fs-h3` headings)
- beside it a 23rem rail (`.ride-rail`, `display:contents` under 1100px so phones and tablets keep one column and the Join ride bar) of Who's going / RSVP (Join ride down the card: name, email, button), Hosted by and loaner bikes (`ride-side`/`ride-b` are `display:contents` inside it; card headings `--ink`)
- the rail is sticky under the header, at most the window's height (it scrolls inside, padding keeps the shadows), and scrolls with the page when a leader's `details` is open or the window is under 44rem tall
- with nothing for the rail the page is the old 880px column
- the date beside the title is the board's day (`.ride-when .date-badge`: month red, day 2.6rem, no box)
- phones keep the template's order
- on a computer (`hover:hover`, 768px+) the map is at most 25svh tall
- a `fold: yes` page with 3+ sections gets a contents list on the left from 1100px (`Page.Sections`, `.toc`, current section marked by site.js)
- the calendar is 1440px from 1280px with one top row (title, month, and a big Add a ride or event (`cal-new`) over a 20rem right column) and Coming up in that column (`cal-top` and `cal-main` are `display:contents` so their parts sit in the page grid), ←/→ change month
- on a computer from 1280px the page is the window's height (min 40rem): the weeks share it evenly (`--weeks` on `.cal-grid`, td height a bit under each week's share, table 100% spreads the rest) and Coming up's board rows scroll inside the column with a fade
- each ride is its name (`cal-title`, two lines; one on a day with 2+ rides or under 820px tall, where a busy day drops its dots and leaders) and a line of level dots (the `.lvl` text at size 0, read by screen readers) beside its leaders
- the hover card has the rest
- Join puts title and perks left, form right from 1100px (`join-page`)
- gallery and albums 1400px (`page-gallery`).

#### Header (`.hdr`, layout.html)

- a plain `--bar` bar, 4rem (3.5rem on phones), no texture
- `.logo` = logo-light.svg 30px tall + `.wordmark` PAXVELO (`--display` 700, uppercase; hidden 768–1000px)
- `.nav` (margin-left auto) links in `--bar-muted`, white on hover/current, current underlined in red
- order Rides (`/rides`), Calendar, Club (the `.dd` dropdown: `infoLinks` without Our Rides), Photos, Newsletter, My Membership, Join
- no Home link (the logo goes home)
- Join is `.nav-join` (red pill)
- under 768px a `.burger` opens the menu full screen (black, links settling in)
- slides away on scroll down (`hdr-hidden`, site.js).

#### Footer (`.ftr`)

- a dark gradient over the dark grey Maryland flag (`img/md-flag.svg`, footer only, never the header) on `--foot`
- `ftr-links` columns (Rides, Club = the Club menu's `infoLinks`, Members; `.ftr-head`) left, `.sponsors` (white logos) right
- `.ftr-end` bottom line: "PaxVelo, a 501(c)(3) nonprofit" with the club's mailing address and email under it (`address`; the email on its own line on phones), the social icons, and the small Admin link (`.ftr-admin`, only here, never the top bar)
- phones: links in two columns, sponsors under them.
- Desktop sponsor logos scale with their footer column from 42px to 60px high. Columns up to 278px wide use two pairs. Phones keep 42px logos.

#### Smaller rules

- Ride cards (board rows) tint on hover.
- Signed in, the header shows nothing extra (no initials circle: Karl, 2026-12-10, the home page's My Membership card shows it); the Join buttons (`.join-link`) hide then (`html.signed-in`).
- A `^^ Label` line right above a `##`/`###` heading renders `<p class="label">` over it (content.go).
- The hero video pauses when under 15% of it is on screen (site.js).

### Templates and static files

- `web/templates/*.html`:
  - admin: `admin.html` holds only the frame: `head`, `foot` and the shared scripts; every screen lives in its area's `admin-<area>.html` (app, access, home, members, mail, email, newsletter, rsvp, rides, pages, gallery, website, kit, treasurer),
  - and site.go loads all `admin*.html` as one set, so a new area file needs no Go change;
  - admin pages allow inline scripts, so moving one changes no CSP hash.
- `web/static/site.css` (colors at top), `site.js` (also the stats beacon), `web/static/img/` (logo, favicon, og).

#### Browser caching (`staticFiles`, site.go)

- a year (`immutable`) for versioned addresses (`?v=`), the home video and the write-once folders (`/media/`, `/files/`, `/instagram/`: every file gets a new random or post name, never written over);
- a week for the site's own files without a version;
- a missing file is the 404 page with no cache time.
- Pages are `no-cache` with an ETag.

#### Waiver files

- `web/waiver.html` and `web/waiver-guardian.html` are legal text copied from the League of American Bicyclists: change only for a new League version;
- `web/waiver-loaner.html` is the club's own loaner bike agreement (insurer or lawyer approves changes);
- signed waivers keep their original text (`waiver_texts`).

### Ride cards look (`.ride-card` in site.css, redesign Dec 2026)

- rows of a ride board like the home page's Coming up, not boxes: `.ride-cards` has a 2px `--ink` rule on top and an `--line` hairline under each row; rows tint `--card` under the pointer (no lift, no `--edge`/shadow; `TestCardsLookAlike` checks they stay boxless).
- A 4-column grid: `.rc-day` (red weekday over the day number in `--display`, `aria-hidden`; the full date is an `.sr` span in `.rc-when`, which shows only the On / Cancelled pills) down the left,
  - `.rc-head` (name `--display` 700, place muted) beside `.rc-mark` (2.6rem tinted square, 2.15rem on desktop),
  - `.rc-nums` one wrapping line of numbers (`.rc-k` labels are screen-reader only),
  - then `.rc-foot` (the pace bar, going, comments) with `.rc-in` in its own cell bottom right, so the name keeps the row's width.
- **Pace bar** (`RideOcc.Pace`, `paceBar` in ridecard.go): `.pace` = `.pace-bar` (three `i` segments, `.lvl-social|intermediate|elite`, lit ones `.on` in `--lc`, the rest `--line`; `aria-hidden`) + `.pace-name` (Social, Intermediate–Elite, All levels; speeds in the tooltip)
- in a card foot and the calendar's day list it is short (2.4rem) with the name beside it
- on the ride page and pop-up it is wider with `PaceMPH` under or beside it.
- Level chips (`.lvl`) stay only in the month grid's dots, the level key (drawn as bar swatches) and content pages.

### Ride card Join ride (site.css, after `.rc-count`)

- `.rc-in` is a pill (min 2rem, `--pill`, a 1.5px `--red` inset outline and red text; `--red-fill` with `--paper` text on hover/press; a larger invisible tap area via `::before`), pressed `.is-in` = solid `--ok` with `--paper` text and the tick (hidden until then), "You’re in"
- `aria-busy` dims it while sending
- no transition under reduced motion.
- The card's link is `.rc-link::after` over the whole card (`.ride-card` is `position:relative`; keyboard focus rings the card via `:has(.rc-link:focus-visible)`); `[title]` parts and `.rc-in` are `z-index:1` above it.
- The calendar pop-up's `.cal-pop-foot` puts it beside the View ride link.

### My Membership card

- (`.mm` in site.css "My Membership" section, markup `membership.html` templates `mm-card`/`mm`/`mm-ride`, added by site.js; PLAN decision 6)

- the top of My Membership as a card along the bottom.
- Phones (to 767px): floating .75rem above the bottom (plus `env(safe-area-inset-bottom)`) and sides, 30px corners (runs alongside an iPhone's screen corners), `--line` hairline, `--shadow-pop`, z-index 40,
  - height `--mm-h` (site.js measures `.mm-bar` + `.mm-ride` and sets it on `<html>`; `body:has(>.mm)` gets that much bottom padding and lifts `.hero-in`)
  - once a scroll stops (150 ms), the lifted `.hero-in` glides down by as much as the page moved (`--hero-drop` = scroll, up to the lift; site.js `heroDrop`, a .6s ease-out `translate`), so the words settle just above the card until they reach the photo's foot and no dark gap stays under them
- from 768px a 24rem card bottom-right, 22px corners.
- Closed: `.mm-bar` over `.mm-ride`.
  - `.mm-bar`: grab bar, `.mm-face` initials or photo, `button.mm-tap` "My Membership" + up arrow, `.mm-ok` green "All set" or `.mm-due` red "N to do" pill, `.mm-x` round tinted ×.
  - `.mm-ride`: `.mr-day` weekday over day, `.mr-label` red "Next ride" + `.mr-pace` three-part pace bar (`--lv-*`, lit parts) and level, `.mr-name` and `.mr-when` one line with ellipsis.
  - `.mr-foot` one row: `.mr-faces` (3 + a black "+N"), `.mr-count`, the `.mr-pill` Comments, then `.mr-join` Join ride / `.mr-waiver` / green `.mr-going` pushed right.
  - Comments (`.mr-cbtn`, 1.4rem icon) is on the closed card only: open and on `/membership` the comments are right under it.
  - No Weather pill (Karl, 2026-12-11): the forecast shows once the card opens.
  - Faces and count at their size, Comments taking the rest of the row, `flex:1 1 0` but never narrower than its content, so it fills it with or without faces; every button 2.5rem tall.
  - Open (and on `/membership`), with Weather and Comments hidden, the row wraps: faces (2.25rem) and "4 going" (as on the ride page’s Join bar) on one line, then the action across the box, 3rem tall.
  - `.mr-links` pills share the box (about halves, each on one line).
  - Under 430px no count, under 360px no faces.
- Open (`:root.mm-open`, `.mm.is-open`): phones fill the screen below a 2.75rem strip (top corners 28px), computers a 34rem panel 1.5rem from the right/bottom, both over `.mm-scrim` (`--scrim`) with the page behind inert and not scrolling
- the bar goes sticky with a bigger face, the plan line (`.mm-plan`) and `.mm-down`
- the ride becomes a 20px-corner box with `.mr-more` (`.mr-map` start map with a Directions chip, else a Directions pill; weather `.wx-hours`; the last 3 comments `.mr-comments` and `.mr-cform`).
- The expanded look is shared with `/membership` (`.mm-page`, selectors `:is(.mm-page,.mm-open .mm)`).
- From 1100px `/membership` is the header's width in two columns: the top across, the next ride and To do (and any confirm box) on the left, `.mm-side` (Club tiles, 4 across from 1280px; Membership; Account with the `.mm-form` forms and the sign-out links) on the right
- `.mm-more` is `display:contents` there and the last 1fr row takes the right column's extra height
- `.mm-side` is `display:contents` everywhere else, so the card (34rem panel) and phones keep one column.
- Motion: slides up .6s after the page with a small settle (`.mm-show`; leaving the plain .3s), Join ride rings twice (`mm-pulse`), open/close animates height/width/corners .45s; reduced motion: none of it.
- Hidden under `.menu-open`/`.sheet-open` and in print.
- Open, the ride part starts with a `.mr-links` row: Full calendar (`/calendar`) and, when there is no start map, Directions, then, for a route once Garmin is set up, Send to Garmin across the box (`.mr-garmin` in a `form.garmin-send`, docs/rides.md).

#### Comments opens just the ride

- (`.mm-ride-only`, site.js `mmOpen("#mr-comments")`):
- the rest of My Membership (`.mm-more`) hidden, the sheet as tall as the ride plus a round `.mm-rest` More button (`--mm-peek`, measured by `mmPeek` on open, after the .45s grow, on resize and after a comment redraws the ride; capped at the full open height, where it scrolls),
- and once grown the comments scroll into view and get a faint gold wash that fades over 1.8s, no outline (`.mr-flash`, `mmFlash`; Karl, 2026-12-11: the gold ring felt glaring)
- More, a tap on the title, pulling up 40px more once the ride's end is in view, or a wheel scrolling on past it shows the rest (`mmAll`, which scrolls toward it).
- A tap anywhere else on the card still opens the whole of it.

### Ride comments look

- (site.css, after `.host-club`; ride-page rules scoped under `.ride-comments` because `.ride-card` already owns many `.rc-*` names)

- a section like `.ride-sec` (h2 with a `.rc-n` count pill; `order:2` with About/Route on computers),
  - `.rc-item` rows of a 2rem round `.rc-face`, a `.rc-meta` line (name `--ink`, time muted, `.rc-del` Delete pushed right, red on hover)
  - and the text below, with `--line` dividers and reactions aligned right. A `:target` comment uses `--warn-bg`.
- Both comment forms have one rounded border and an inset Post button. The heart stays alongside the message on ride pages. On the membership card it wraps below up to 420px. The count updates immediately. Only a new like animates when motion is enabled.
- Membership settings use full-width label rows with right-aligned switches and a save indicator per group.
- Ride cards: `.ride-card .rc-count` (muted icon + number, like `.rc-going`).
- My Membership card: the Comments `.mr-pill.mr-cbtn` (round 2.25rem, a pill with the count) opens the card at `#mr-comments`: the last 3 comments (`.mr-comments`, small faces) over `.mr-cform`, a one-row textarea + Post.

### Typed text never widens a page

- a start or name can hold an unbreakable string (a pasted link), so the places that show it break anywhere (`.rc-name`, `.rc-place`, `.cal-place`, `.cal-pop-where`, `.ride-details li>span`; `.mr-when` cuts off with …),
- and `.ride-details` is `minmax(0,1fr)` so one long row can't push Add to calendar and the weather hours off a phone (Dec 2026).

### Club pages look

- (site.css "Club pages" section after the board rules; gallery, minutes and kit in their own sections)

- content pages (`page.html`), the kit storefront (`/kit`; its piece, cart and checkout pages are shop pages without `.prose`, like a Shopify store: square product cards, a cart drawer from the right, a two-column checkout), minutes, the newsletter page's title/sign-up states, 404 and offline
  - carry `.prose` on the article,
  - which reads like the home page's stories: a 44rem column (`.page-wide` 1100px, `.page-narrow` 36rem), title `--fs-display`, a bigger lead, `##` sections ~3–4.5rem apart with `--fs-h1` headings, text ≤40rem, `^^` labels red
- fact tables are a white card (`--card`, `--shadow-1`, `--line` rows, links red)
- numbered lists (`.rules`) are rows with a big red display number
- `###` cards stack one under another at text width (side by side when they have photos)
- a photo alone on a line is rounded and, from 900px, floats beside the section's words, alternating sides (`:nth-of-type(even)` right)
- Executive board people are white cards (round photo, name `--fs-h3`, role muted; two a row under 480px).
- `fold: yes` on phones: each section is a white card with its heading as the button.
- 404/offline (`.page-gone`) center the title and button.
- Gallery/album/photo: display title with Share your photos beside it, album covers fill columns from the left (two a row on phones), `--r-md` photo tiles from 700px, red back link; the full-screen viewer and the survey's are `--foot` black with `--bar-*` tokens in both looks.
- Minutes are white cards (`:target` ringed red).
- Kit: the order sits under a rule (no panel), status pill (`Open now` green), pieces and notes white cards; from 1100px 72rem wide, notes/order 46rem, pieces about four a row, and the `##` sections after the order two a row (2:1; the steps 2×2, Finding your size beside them).
- **Computers** (from 1100px, page.html's `.page-content`): 60rem column (76rem with the contents list, 13rem + 3.5rem gap), less top/bottom padding and 3rem between sections, text ≤46rem
- a section with a fact table and words is two columns (heading, `^^` label and levels across; words left, the card right, top-aligned; a 1fr last row takes the card's extra height)
- Questions cards 2 a row from 768px, 3 from 1100px
- numbered rules 2 a row
- Executive board 2rem top padding.
- The newsletter itself (`.nl`) is untouched: a light printed page.

### Admin look (`web/static/admin.css` top, `foot` script in admin.html)

- At 1080px and above the fixed rail holds the main groups and shortcuts. Below 1080px the sticky phone bar accounts for the top safe area. The bottom dock reserves room for fixed actions and editor save bars through `--dock`.
- The frame sets `--bar-top` to the visible header height. Form toolbars stick below it.
- tokens on `:root` (`--radius` = `--r-sm`, `--r-md`, `--radius-lg`, `--pill`, `--field` (input border), `--card`, `--tint`/`--tint-2` beige fills, `--ok`/`--err`/`--warn` with `-bg` and `-ink`, `--ring`, `--shadow-1`, `--shadow-2` (hover), `--shadow-pop`; names match site.css, no `--r` token (`--r` is the framing clip radius)): use them, not typed-out colours.
- The section row and membership filters scroll horizontally on small screens. The current tab is centered on load. The Tools popover links directly to every permitted section.
- Three button kinds: primary (`button`/`.btn`, solid red), secondary (`.ghost`), list actions (`.link`, `.link.danger`); all lift on hover, shrink a little when pressed (`.link` too), show `--ring` on keyboard focus, fade when disabled.
- Buttons drawn as something else (`.auto-open`, `.framer-open`, `.switch`, sort headings…) are listed in one `:is(...)` rule that keeps them flat.
- Feedback: any form send marks its button `.is-busy` (spinner, double sends ignored, reset on back/after 15 s) unless the form's own script stopped the send
- the green "Saved" toast closes on click/Escape
- errors (`.flash.err`, shake) and warnings (`.flash.warn`) have icons
- `:target` rows glow (Undo links use `#id`).
- `[hidden]` always hides.

#### Building blocks (admin.css, after `.card`; use them before writing a one-off)

- `.card` (box of fields),
- `.box` (flat card for read-only blocks: waiver copy, saved-meeting note),
- `.field` (small label over its field) in a `.field-row` (auto-fit columns, `min(100%,11rem)`, gallery tools, photo review),
- `.facts` (`dl` label/value list, pairs may be wrapped in a `div`; stacks under 480px: member details, waiver, automations),
- `.rows` (list whose `li` ends in an `.act-row` of buttons that drops under the words under 600px),
- `.wrap-row` (a line that wraps, was `.send-row`; a direct `input` grows, at least `min(100%,13rem)`).
- A row with its own class sits on the block (`wrap-row money-top`, `act-row album-acts`) and its rule keeps only what differs (margin, `justify-content`, a border), never `display:flex;flex-wrap:wrap` or the gap again.
- Don't reuse `.acts`: it is the table action column.
- `TestAdminRetiredClasses` fails if a replaced one-off (`send-row`, `todo-acts`, `when-row`, `auto-facts`…) comes back.

#### Phones (admin.css end)

- fields are 16px on touch screens (iPhones zoom into smaller ones)
- list tables with `class="stack"` read as one block per row on phones (`td.lead` first, `td.acts-cell` last), tables with `cards` keep a label column
- every grid column is `minmax(0,…fr)` and every fixed minimum `minmax(min(100%,…),…)` (`.card` included), since a plain `1fr` grows to its widest content (a long email, a file picker, a select's longest option) and `.wrap`'s `overflow-x:clip` then cuts it off
- `TestAdminGridsShrink` fails on a plain one.
- Date and time fields drop their native look (`appearance:none`, in admin.css and site.css): iPhones otherwise draw them wider than `width:100%` allows, which Chrome never shows (the ride editor's Date and Start time ran off the screen); `TestDateFieldsShrink` keeps the rule.
- Under 480px `cards` tables put each label over its value.

#### Run-off check (`tools/runoff.js`, no installs)

- on a `-demo` preview, sign in, open any `/admin` page and paste the file into the browser console (or run it with the preview's JavaScript tool)
- it follows links from Home, the app Home, the public home page and the calendar (one page per kind, GET only; public pages are measured once),
  - loads each as a 320px and 375px frame in the normal admin and the app frame (it switches `pv_app` with `?app=0|1` and puts back the one you were in),
  - and prints a table of every element past the screen's edge that isn't inside a sideways scroller
- the scan tracks redirected destinations and skips the intentionally hidden spam traps and the cropped image inside a photo frame. The frame itself must fit. Check iPhone-specific fields on a real phone.
- Run it after any layout change, admin or public.

#### No explanatory text

- on admin screens (Karl's rule): only labels, data, tooltips (`title`), short empty states ("No albums yet.") and real alerts (test mode, errors, things needing attention); the How the site works page is where explanations live.

### Drag bars (`foot` template in admin.html)

- every preview window (email, automation list, newsletter email, page editor) and anything with `data-resize="name"` gets a `.drag-bar` under it: drag or arrow keys resize, double-click resets; height kept per kind in localStorage (`h:<kind>`).
- A hand-set height stops `initMail` from fitting the frame to the email.

### CSP hashes (`csp.go`)

- are taken with line breaks as `\n`, like browsers, so a Windows checkout (CRLF) runs the site's scripts too.

