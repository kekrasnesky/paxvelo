# Site redesign: handoff for the build

Karl approved the home page mock-up on 2026-12-10 and asked for the whole site to be redesigned to match, built with parallel agents. This folder is the reference only. **Delete `redesign/` before anything goes to `main`.**

- `mockup/index.html`: the approved mock-up (standalone page; assets in `mockup/a/`). Open it with a static server, e.g. `python3 -m http.server` in `mockup/`. Hash switches: `#signed` shows the member card, `#signed,now` skips the 600 ms arrival delay, `#signed,now,mmopen` opens it, `#todo` shows the to-do state, `#dark` shows the dark look. Combine them, e.g. `index.html#signed,now,mmopen,dark`.
- `shots/`: screenshots of the approved state (computer, phone, member card closed/open/to-do, dark).

The mock-up's CSS is a sketch. Some old rules (`.next-ride`, mhome) are left in it but hidden. Rebuild cleanly with the repo's tokens and building blocks, not by pasting the mock-up's CSS.

## Decisions Karl made (do not reopen them)

1. **Hero, concept D**: photo first, no big PAXVELO wordmark (the header already has the logo; keep an `h1` for screen readers only), and the tagline low on the photo on one line on computers: "Southern Maryland’s Premier Cycling Club", Est. 1997. Under it: Find a ride / Join the club, plus the social icons. The hero has no next-ride bar.
2. **Home page is the same for everyone.** It is not personalized when signed in: "the homepage is for people to find out about our club".
3. **Home page order**: hero → All riders welcome (pace bar, not level chips) → Ride with us / Giving back → **Coming up** (two upcoming rides + Full calendar) → Become a member → footer. Remove `{upcoming-rides}` / "Next Rides" from `content/home.md`. Coming up sits just above Become a member.
4. **Header**: plain black bar. **Footer**: the dark grey Maryland flag (`mockup/a/md-flag.svg`) behind a dark gradient, in the footer only (not the header).
5. **"I'm in" becomes "Join ride"** everywhere on the site: buttons, emails, admin wording, docs. Keep the routes and data names unless renaming is trivial.
6. **Member card → My Membership** (Karl's idea). It replaces the current floating next-ride card for signed-in members:
   - Closed, it is a card at the bottom of the screen. It is the top of the My Membership page: a strip with initials, the title "My Membership" + an up arrow, then "✓ All set" or "1 to do", and ×. Below the strip is their next ride: day, Next ride + pace, name, time and start, faces/going count, weather pill, comments pill, Join ride.
   - Tapped, it grows into the full My Membership page: on phones it fills the screen; on computers it is a right-hand panel about 34rem wide, with a scrim. Opening it shows the start map + Directions, weather and comments in more detail, then To do, Club tiles, Membership, Account and Sign out. When open, it shows the plan line ("Karl K., Family plan") and a down arrow.
   - In the build, opening it should change the URL to `/membership` (history.pushState); `/membership` on its own is the same page full size. Keep what the current card does: nextride.go's picking, the waiver ask, Join ride, weather, comments, the CardIns stat.
7. **Wording**: no false claims (e.g. nothing like "every week since 1997"). Karl's no-explaining rule applies on every page (CLAUDE.md).
8. Keep the current logo colours, the Barlow / Barlow Semi Condensed fonts, the red, and the light + dark looks. Karl hated the flag "facets" treatment; don't bring it back.

## Later (after the redesign, not now)

Karl: waiver signing and the other "to do" items (pay dues, add details, surveys, household waivers) must be **as easy and seamless as possible** for the member. Design the redesign so these can become one-tap / inline later. Don't build that flow now unless it falls out naturally.

## To do (Karl, 2026-12-10, for later tasks)

Move this list somewhere that stays (an issue, or docs/) before `redesign/` is deleted.

- **Admin portal redesign** (its own task): layout and look to match the new site. Already done here: tokens (colours) and the Barlow font. Still old: the admin app's top bar and dark home screen use `img/tarmac.jpg`; admin page titles are red.
- **Email banner** `web/static/img/email-header.png` was drawn with Poppins; redraw with Barlow (Semi Condensed) to match.
- **Header names**: Home / Info today; the mock-up had Rides / Club (Karl to decide).
- **Home photos tab**: the home mosaic shows only the first three; drop the tab to 3, change its "Photo row" preview to the mosaic shapes, and put shop-ride first on the live site?
- **Waivers and to-dos one-tap** (see Later): the My Membership To do rows carry `data-todo` for it.
- **Push alert to admins** still reads "Name is in: Ride".
- **Red links on grey fills** (`--tint-2`, `--band`) are a little under 4.5:1 contrast.
- **`tools/runoff.js`** takes over 15 minutes in headless Chrome; a faster runner would help.

## Already on this branch

Commit 27563f9: Join ride / I'm in alerts to admins wait 30 seconds (`tellJoined`, `joinAlertWait` in imin.go; docs/rides.md), so an accidental tap taken back sends nothing. Karl asked for it; tests pass. It is not on `main` yet. It ships with the redesign unless Karl says to push it sooner.

## Suggested build order

1. **Foundation (one agent, first)**: tokens.css (light + dark), fonts, base type scale, buttons, header (black bar, `.me` icon), footer with the flag, page widths, and docs/look.md. Everything else builds on this, so finish it before fanning out.
2. **In parallel once the foundation is in**, each part in its own files where possible:
   - Home page (hero D, sections, Coming up, content/home.md).
   - Member card ↔ My Membership sheet (nextride.go/nextride.html, membership.html, site.js, sw.js cache list if needed).
   - Rides pages: calendar, ride page, ride cards, Join ride wording site-wide incl. emails (ridecard.go, ridemail.go, imin.go text).
   - Forms: join/membership forms, waivers' page chrome (never the waiver legal text), RSVP, surveys, subscribe, loaners.
   - Club content pages (`content/*.md` rendering), gallery, minutes, kit, 404/errors.
   - Admin look only if it shares tokens; the admin layout redesign is not in scope unless Karl asks.
3. Integrate, then run the full checks.

## Checks for every part

- `go test ./...` and `gofmt -l .` (CI runs these).
- Preview only with `go run . -demo` on a scratch conf (empty `DATA_DIR`, `LISTEN=127.0.0.1:<port>`, empty `SMTP_HOST`). Never use real member data.
- `tools/runoff.js`: nothing wider than a 320/375 px phone, on every public and admin page.
- Screenshots at 390 px and 1280 px, light and dark, compared with `shots/`.
- Tokens only, no typed-out colours. Admin grids use `minmax(0,…)`. Follow every CLAUDE.md rule. Read the docs/ section before changing a feature and update it after.
- Nothing goes to `main` without Karl's explicit OK.
