# Rides and the calendar

Detailed notes moved from CLAUDE.md. Read the section for the feature you are changing; keep it current when behaviour changes.

### Join form answers (`riding.go`)

- each answer but I race shows the calendar level it matches with that level's pace from `rideLevels` (`answerLevel`, labels built in `init`), so the join form and ride tags can't disagree; `rideLevelsFor` picks the suggested rides (it must include that level, `TestJoinAnswersMatchLevels`).
- The Tuesday groups' own paces live in the ride advice and content/rides.md.

### Rides

- weekly rides, one-offs, event types, levels (Social/Intermediate/Elite), pace groups with leaders.

#### Events (meeting, social or party, clinic, other: `CalRide.Kind`)

- have a host instead of pace groups
- members can add them on `/calendar/new`, Strava imports guess the kind from the title (`guessKind`, new events only), and an issue's "Event from the calendar" block (or the event's admin page → Add to newsletter) shows one live from the calendar
- it then drops out of the rides block.
- "Add to my calendar" (`rideICS`) and the search-engine data last `RideOcc.Length` (`ridelength.go`): 18 mph + 30 min per 20 miles from the Strava route or "40 miles" in the name/details, rounded up to 15 min; unknown distance or an event = 2 h.
- The Strava sync never cancels today's rides (Strava drops started events from "upcoming").

#### Virtual rides

- (no waiver asks: `AsksWaiver` is false for events, virtual and community rides, so no First club ride tick, Waiver code button or Sign the ride waiver; `Virtual`: "yes"/"no" from the box, empty = automatic via `guessVirtual`: Zwift, virtual, trainer ride in the name, place or description) get a Zwift badge on the calendar,
  - or a plain "Virtual" label when `ZwiftLogo` is "no" (box, or automatic via `guessZwift` when another app like Rouvy or Zoom is named)
- the forms' hidden `virtual_was` keeps automatic unless the box is changed.

#### Community rides (`CalRide.Unofficial`/`RideSeries.Unofficial`)

- `/calendar/new` asks "Is this a PaxVelo event?" (required, `official=yes|no`)
- No (or the admin forms' "Community (not a PaxVelo event)" box, or the API's read-only `community`) shows a green "Community" tag on the calendar, next rides and admin lists, its chip on the ride page (no notice box), a line in the feed,
  - never asks for a leader and its page has no Ride leaders list (only "Leading this ride?" for status/cancel),
  - but a club member can lead it (Karl 2026-12-16): an empty spot shows a quiet I'll lead (`CanLead`, no "No leader yet") to a paid-up member signed in, or with name + a Club PIN box (`LeadPIN`) when the PIN is on; `leadRide` checks the PIN for anyone not signed in and paid up, and they can then cancel it like any leader (`Status` "community", `LeaderSummary` = its leaders or blank, left off Needs you; the admin ride list and the club inbox's "Leaders now" lines leave out its empty leader spots),
  - and drops loaner bikes (`loanerOpen`), the Waiver code button and the First club ride tick.

#### Hosted by someone else

- (`hostedby.go`: `CalRide.HostedBy` / `RideSeries.HostedBy`, ≤80 chars, and `EventURL`, the event's own website, sign-up or registration page): optional "Hosted by" and "Event website" boxes on `/calendar/new` and the admin ride and weekly forms, beside (not instead of) any Strava event link
- `eventLink` adds https:// when typed without it and refuses anything but an http(s) page address.
- Independent of Community (a co-hosted club ride can have both).
- Shown on the ride page's Details ("Hosted by …", "Event website · site.com"), the calendar hover card, the feed's description and the API (`hosted_by`, `event_url`, read-only); a weekly ride's dates follow them.
- No rider sign-in.
- New rides without the PIN wait for approval.

#### The `/calendar/new` form (`ride-new.html`)

- kind and "PaxVelo event?" are pill radios; Virtual sits right under them.
- Both creation forms (`/calendar/new` and `/admin/rides/new`) use `rideOptions` in `ridestarts.js`. Matching `data-more` and `data-more-for` controls reveal optional fields. Values restored after a validation error or a trip to My routes open relevant fields. Without scripts the fields stay accessible. Editing existing rides keeps its original controls.
- An in-person group ride starts with Route, Pace groups, Bike and Pace or distance options. Admins also have Level, Description and Strava event. Choosing a route, returning with a GPX route, or entering a supported link or ID enables Start location and admin Ride leaders. No external lookup is needed. Removing the route hides those fields and excludes them from submission. Virtual rides can have leaders without a route.
- Meetings and socials offer Location and Description, plus Host for admins. Clinics and Other events also allow a route. Changing between rides and events keeps separate location and leader/host drafts. Virtual events omit physical details and Zwift controls.
- No Strava event link (Karl, 2026-12-11: asking for one made leaders post on Strava first; the hourly import links a matching Strava event to the website ride by itself, see Strava import's No doubles, and admins or a leader's panel can still set one).
- Hosted by and Event website (box and button, `.community-only`) show only once No is picked, and `addRide` drops them for a PaxVelo event;
- ticking Virtual hides Start and Route (`.in-person`) and `addRide` drops both.
- Event wording follows only the kind radios (`input[name=kind]`), not the Yes/No.
- The form (`data-draft`) keeps what was typed in `sessionStorage` (this tab, not the PIN) when its My routes or Sign in link (`data-keep-draft`, also Connect Ride with GPS) is followed and puts it back on the next fresh form.
- Ride emails go to `RIDES_EMAIL` (default PaxVeloClub@gmail.com): cancelled or moved rides and anything for today or tomorrow at once, the rest in the Morning summary (`notifyRide(…, urgent)`, `clubNotice`, summary.go; see docs/email.md).

#### Starting values (`ridestarts.go`, `web/static/ridestarts.js`)

- joined to photos.js so the public pages get it in site.js and the admin inline.
- The Add a ride forms (`/admin/rides/new`, `/calendar/new`) carry `data-starts` and `data-fresh` on a new form (not after a problem).
- `data-starts` (`rideStarts`): per weekday the start time, place, pace menu value and level of the weekly ride on that weekday (group rides only, not ended), else of the latest one-off group ride on that weekday on or before today, else the soonest after; groups the menu can't show are left out.
- Picking a date fills only fields that are empty or still hold the form's own value (its 8:00, or what it filled before);
- a weekday with nothing puts filled fields back as they started; typed fields are never touched.
- The form's `change` events still fire, so leader rows follow the pace menu.

#### Public API

- `GET /api/rides?from=&to=`; `PUT/DELETE /api/rides/<id>` and `POST /api/strava/sync` need `Authorization: Bearer $CALENDAR_API_KEY`.

### Calendar subscription (`calfeed.go`)

- `/calendar/feed.ics` is the whole calendar for phone calendars to subscribe to (14 days back to a year ahead, one event per ride with the same UID as its "Add to my calendar" file, both from `rideEvent`; no waiting rides; a cancelled ride stays as "Cancelled: …" with no `STATUS:CANCELLED`, since Google drops those).
- Nothing is kept about who subscribes.
- `/calendar/subscribe` (noindex) has the buttons: Apple (`webcal://`), Google (`render?cid=webcal…`), Outlook, the visitor's own first (`appleDevice`), plus the address to copy.
- Linked from the calendar page, My Membership and `{calendar_link}` in emails (email apps don't open `webcal://`); the default welcome email has it (`welcomeCalendar`; `staleWelcome` upgrades an unchanged older default).
- Phones re-read on their own schedule (Google up to a day), so it isn't a same-morning cancellation notice.

### My rides (`myfeed.go`, Karl 2026-12-12)

- A separate subscription, on top of the club feed (which, with its Subscribe page and `{calendar_link}`, is unchanged): `GET /calendar/my/<member>.<sig>.ics` lists only the rides a member is on signed in (`RideRider.Member`, Join ride; `Leader.Member`, a leader spot taken signed in, `leadsRide`) and the calendar events whose invitation they answered yes (`RSVPReply.Member`, `rsvpYes`; maybe and no don't count), 14 days back to a year ahead (`joinedRides`, same window and `rideEvent` as the club feed, so a cancelled one stays "Cancelled: …").
- Built on every read, so Join ride adds a ride and Can't make it takes it off at the calendar app's next refresh (Apple's own schedule, usually 15 min to an hour). A ride joined signed out (device code only) isn't tied to the member, so it isn't in it.
- Named "PaxVelo: <first name>’s rides" (`myFeedName`). `Cache-Control: private, no-store`, `X-Robots-Tag: noindex`; nothing is kept about who reads it.
- The code is the member id and an HMAC of id + `Member.FeedGen` (`myFeedKey`, from the store secret; not the sign-in or link token). A wrong or old code is a 404.
- `/my-calendar`, **My Calendar** (signed in, else to `/signin?next=/my-calendar`; noindex), has under **My rides** the Apple/Google/Outlook buttons (Apple first on Apple devices) and the address, and **New link** (on their own card only, not the plan holder's) (`POST /my-calendar/new-link`, signed in + `sameOrigin`), which bumps `FeedGen` so the old address stops working everywhere.
- Beside New link, **Share link** (`.my-feed-share`, site.js; hidden without script): the phone's share sheet with their address (titled `myFeedName`), else copied, else a prompt. For anyone without a sign-in, a spouse on an Individual plan say (Karl 2026-12-12); the address works for whoever has it.
- An adult on a Family plan (`FamilyOf`) also sees "<plan holder>’s rides" there: the plan holder's own address, to subscribe to the same calendar.
- Last, **Club calendar**: the club feed's buttons and address from `subscribeView` (no New link).
- Linked from My Membership's Club tiles (one **My Calendar** tile; the old Calendar tile to `/calendar/subscribe?from=membership` is gone, `FromMy` is kept for old links), and from a family rider's My Waiver page (the same tile, above Sign out).

### Ride status (`ridestatus.go`)

- a leader (signed in, see members.md Member sign-in, or name + club PIN, Leading this ride? → Ride is on / Cancel this ride / Put it back, optional note ≤120 chars) or an admin (ride admin page, same `/cancel` route with `status=on|cancel|open`; the older `cancel=1|0` still works) sets `CalRide.On`/`Cancelled` with `StatusNote`, `StatusBy`, `StatusAt`.
- Shown as a green/red banner on the ride page, an "On" chip or "Cancelled · note" in the next rides (home, `upcomingTpl`), the calendar (`cal-lead`, hover card) and the admin list, and in the feed's description.
- `IsOn` ends with the ride's day.
- A ride cancelled for today or tomorrow stays in the next rides, struck through (`upcomingRides`).
- Cancelling emails the club with the note (once, not on a second cancel).
- Putting it back clears note and On.
- The Strava import never touches `Cancelled` (Strava events aren't marked cancelled, so it used to undo website cancellations hourly); the calendar API still sets it.

### Leader's club email (`ridemail.go`, `CalRide.ClubMail` = `RideMail`)

- in Leading this ride? a coming club ride (`canMail`: not community, cancelled, waiting or past) has Message to the club (≤600), Replies to (optional) and **Email the club** (name + PIN, `/calendar/ride/{key}/mail`, 10/hour/IP), with how many members it goes to (`EmailableFor(topicEvents)`).
- It waits `rideMailDelay` (10 min); the admins get a **Rides** alert with Don't send.
- The browser that pressed it gets an HttpOnly `pv_mail` cookie (path = the ride, 2 h; only its hash is kept in `RideMail.Code`),
  - and only that browser sees the waiting box at the top of the ride page (`club-mail`: countdown from `data-left` in site.js, which checks the updated email status in place when the timer runs out;
    - Message, Replies to, and on a one-off made on the website (`mailEditsRide`) Start time and Start, which change the ride and tell the club inbox;
    - Save, Preview (`/mail/preview`, also for admins), Send now (saves first), Don't send).
- Another browser with the PIN can press Email the club again and takes it over.
- `rideMailLoop` (every 20 s) sends it when due: a Strava ride is read from Strava again first,
  - the email is built from the ride as it is then (`rideMailText`: route map, New ride, name, day and time, start with Directions, level, distance, weather, the leader's message signed "Name, ride leader" with `{` kept as typed, Join ride, N going, Route and details, the ride waiver link when it asks for one)
  - and queued as a campaign (`StartRideCampaign`, topic events, so members' calendar-email choice and Unsubscribe apply)
  - from "Name via PaxVelo" with Reply-To the leader's address when given (not kept after sending).
- Once per ride: afterwards the panel says Club email sent, when, to how many.
- The ride's admin page has a Club email card (`#club-email`): Waiting with Preview / Send now / Don't send (`/admin/rides/{key}/mail/now|stop`), or Sent with when and how many.

### Ride routes (`rideroute.go`)

- `CalRide.RouteID` / `RideSeries.RouteID` (a weekly ride's dates follow it),
  - set from a "Route" box (for events too, not only rides; `parseRoute`: a strava.com/routes link or its number; `<datalist id="club-routes">` offers `ClubRoutes`) on the public add-a-ride form,
  - the leader's panel (`/calendar/ride/{key}/route`, name + PIN) and the admin ride and weekly forms.
- `withRoute` uses it, else the Strava event's route.
- Read from Strava right away when connected (`readRouteSoon`) and hourly (`rideRouteIDs` first).
- Ride page: Distance and Climbing in the numbers row (`RouteStats`, `Route.Miles`/`Feet`), the Route section, or "The route on Strava" before it's read (`RouteOnStrava`); private routes show nothing.
- `Route.Line` keeps the route's `map.summary_polyline` from the same Strava read, for its shape in the ride page banner and My routes; routes read before lines were kept are read again once (`needsLine`).

#### Ride with GPS routes (`rwgps.go`)

- the same box (labelled Route) takes a ridewithgps.com/routes/<n> link, kept as `RouteID` `rwgps-<n>` (`rwgps-<n>-<code>` when the link has an unlisted route's `privacy_code`),
  - or a recorded ride's ridewithgps.com/trips/<n> link (`rwgpstrip-<n>`, read the same way from `/trips/<n>.json`) in the same `Store.Routes`.
- Read without an account or key from the public `/routes/<n>.json` (name, distance, `elevation_gain`,
  - `track_points` thinned to 400 and encoded like Strava's line, for card shapes;
  - `Map` = their own 700×400 map picture `/<routes|trips>/<n>/hover_preview@2x.png` (with the privacy code), the ride page's banner and the leader email's map like Strava's, hotlinked;
  - routes read before it was kept are read again (`needsLine`, `routeKnown`); no riding-time estimate):
  - at once when set (`readRouteSoon`, Strava not needed), by the Strava import's `readRoute` when it comes up, and hourly by `rwgpsLoop` for the calendar's routes not read in a week (not on a local copy, like the forecast).
- Ride with GPS answers the club server 418 on those public pages,
  - so with an API key + auth token it reads `/api/v1/<routes|trips>/<n>.json` instead (`{"route"|"trip": …}`, same fields; 403 there = private). 404 = missing
  - The key and token: from the API client's page on ridewithgps.com/api/api_clients, opened by the card's API clients button: its "API key", not the "API secret" (OAuth only), and a token from its "Create new Auth Token" button, which works for accounts that sign in with Google (no password, so `/api/v1/auth_tokens.json` can't be used).
  - Typed by the president in the Ride with GPS card on Security → Connections (`rwgpsadmin.go`: tried on `/api/v1/users/current.json` first, 418 = "turning the server away", never shown back).
  - Saved ones replace the conf's `RWGPS_API_KEY` + `RWGPS_AUTH_TOKEN` (`rwgpsCreds`); saving reads the calendar's Ride with GPS routes again.
- on the public pages 401/403 with their JSON "private" error = private (nothing shown, `rwgpsSaysPrivate`)
- any other refusal (a block page, a rate limit, a fault) keeps what was known, or keeps just the map picture, which `RideOcc.RouteMap` shows on the ride page (the visitor's browser loads it from Ride with GPS) with the "on Ride with GPS" link, asked again a day later
- either is asked again whenever a form saves the ride and hourly (`routeKnown`, `needsLine`), so a trip or route made public later shows without waiting a week.
- Links say "on Ride with GPS" (`Route.Site`, `RideOcc.RouteSite`).

#### GPX (`routegpx.go`)

- the Route section's GPX button (`RideOcc.RouteGPX`, only for a shown route) downloads `/calendar/route/{id}/gpx`,
  - which the server gets from Ride with GPS's API (`/api/v1/<routes|trips>/<n>.gpx` with the Connections keys) or Strava's (`/routes/<id>/export_gpx` with the connected account), so riders need no account
- only routes the site shows (`Store.route` + `Shown`), kept a day in memory (100 at most), checked to be GPX
- without the keys or connection it redirects to the route's page.

#### Route library (`rwgpslibrary.go`)

- with the Connections keys, the account's public, unarchived routes (`/api/v1/routes.json?visibility=public`, up to 1,000) are read daily by `rwgpsLoop` and when the keys are saved or removed, kept as `RWGPSLibrary`,
  - and added to `ClubRoutes` (the Route box's list, now by name; not a route the site found private)
- no keys empties it.
- A route that can't show (private or not found, either site) shows nothing publicly; the admin ride form says why under the Route box (`RouteProblem`).

### My routes

- (`myroutes.go`, `myroutes.html`, `/my-routes`, signed-in members only (members.md Member sign-in), else to `/signin?next=/my-routes`; footer Rides column and the signed-in page link it)

- a member's shelf (`Store.SavedRoutes`: member, route ID, `Added`, `Used`; up to 200, least recently used dropped).
- Opened from the picker's My routes link (`?back=` the form or ride page, `safeNext`), it has a back link at the top ("← Add to the Calendar" or "Back to the ride", `BackName`), kept through Remove and signing in,
  - and **Add route** goes straight back there with `?route=` the new route: `/calendar/new` puts it in the Route box (`newRidePage`), the ride page's leader panel by site.js (opening the panel).
- **Add route** takes the same links as the Route box (`parseRoute`), reads it at once (`readRouteNow`, 20 s; Strava needs the connection) and refuses a private or missing one
- **Upload GPX file** (`routefile.go`, `POST /my-routes/gpx`, a `data-autosave` form: picking the file sends it; an Upload button without scripts) takes a route file from any app (Garmin Connect's course export: Garmin's API can't read courses back), up to 10 MB and 64 XML levels. Non-finite elevations are ignored. Uploads are on the same per-member hourly limit as Add route.
  - The site keeps a clean copy, points, heights and the name only (no times, heart rate, device or waypoints; over 20,000 points thinned), in `data/routes/<id>.gpx` (not in the nightly backup, like uploads), and the route in `Store.Routes`: ID `gpx-` + 16 hex of a SHA-256 scoped to the uploader and clean copy (repeat uploads keep the edited name), name from the file (metadata, else track or route, else the file name), distance (haversine), climbing (rises past 3 m over the last low).
  - Its link is its download, `/calendar/route/<id>/gpx` (`routeURL`; `parseRoute` takes it back, with or without the site's address, so the picker and ride forms work), its site "GPX"; nothing reads it again (`routeKnown`, `staleRoutes`, `readRoute` skip it), and `fetchGPX` serves the copy, so the ride page's GPX button and Send to Garmin work.
  - From a ride form (`back`), it goes straight back there with the route, like Add route.
- **Rename** (the pencil on an uploaded GPX row, `POST /my-routes/rename`, `routefile.go`): the member's name for it (`renameGPX`: uploader with the route on their shelf, or sole shelf for older files), tidied like any name (≤100 letters). The ID stays, so links on rides and in Route boxes keep working; the kept copy is rewritten with the name (points as they are) and its cached download dropped, so the file, its download's name and Send to Garmin say the new name, while rides, rows and the picker show it too. Anything else — a Strava or Ride with GPS route, one not on their shelf, no name — is refused.
- any route a signed-in member puts on a ride (Add to the Calendar, or Save route as its leader: `useRoute`) is saved too, as just used.
- With scripts Add route, Upload GPX file, Remove and Rename save in place (site.js: the form posts, the page's routes area swaps and toasts the server's message); GPX upload and rename request only the route list (`X-Route-List`). From a ride draft, Use route returns with `?route=` after an upload. Adding by link returns immediately. Without scripts every one posts and redirects as before.
- Rows: shape (`routeChoice.Shape`, same drawing as ride cards), name (else "Strava route 123" until read),
  - miles · feet · site (Ride with GPS with their logo, `rwgps-logo` in layout.html: their cyclist mark from ridewithgps.com/images/logos/cyclist-logo-small.svg, colour #F96400 as provided, per their API docs' Logos page; also on Connect/Reconnect and in picker rows, which clone it from a `<template>`),
  - link to it there, ✎ Rename (uploaded GPX routes only), × Remove (rides keep it).
- Saved routes are read again with the calendar's (`rideRouteIDs`).
- **Picker** (`route-picker` in layout.html, site.js): under the Route box on Add to the Calendar and the leader's panel,
  - Pick a route opens a search box and the list from `/my-routes/pick` (JSON: `mine`, the member's own routes, most recently used or added first; empty when not signed in. The club's routes were dropped from it on 2026-12-05, Karl's choice: far too many, most never ridden. `ClubRoutes` stays only in the type-ahead datalist), each a row like My routes
- picking fills the box and shows the route above the button (also on load when the box has one).
- The panel's foot: not signed in, "Sign in for my routes" (`/signin?next=` this page, `calView.Here`)
- signed in, **Connect Ride with GPS** when the club's app is set and they aren't connected or it's broken (`RWGPSConnect`; a `formaction` button posting to `/my-routes/rwgps?return=` this page, `formnovalidate`), and a My routes link (`/my-routes?back=` this page).
- My Membership has a My routes button too.
- Without the script the club datalist still works.
- The admin forms keep the datalist.

### Connect Ride with GPS (`rwgpsconnect.go`)

- OAuth for members' own accounts (ridewithgps.com/api/v1/doc/authentication).
- The president saves the API client's Client ID and Client Secret under Ride with GPS → Members' accounts on Security → Connections (`Store.RWGPSApp`, `POST /admin/rwgps/app`, blank secret keeps it) and adds the Redirect URI shown there (`SITE_URL/my-routes/rwgps/back`) to the client's Redirect URIs.
- Then My routes has **Connect Ride with GPS** (`POST /my-routes/rwgps`: a 10-minute `pv_rwgps` cookie (member ID + random state, path `/my-routes/rwgps`), then `/oauth/authorize?client_id&redirect_uri&response_type=code&state`).
- The cookie also keeps `return` (`safeNext`, base64), and success goes back there with `?ok=rwgps` (the ride form says "Ride with GPS connected"), else to My routes.
- The callback requires the cookie, the same signed-in member and a matching `state` from Ride with GPS. A missing state stops the connection.
  - The site exchanges the code at `POST /oauth/token.json` (JSON: `grant_type`, `code`, `client_id`, `client_secret`, `redirect_uri`; answer `access_token`, `user_id`; no expiry or refresh) and keeps `RWGPSMember` (token, user, `Read`, `Routes`, `Broken`).
- Reading (`syncRWGPSMember`: right after connecting, when My routes opens over an hour after the last read, and daily in `rwgpsLoop`): `GET /api/v1/routes.json?visibility=public&archived=false` with `Authorization: Bearer` (+ the club's `x-rwgps-api-key` when set), up to 5 pages
- public routes only (ride pages show only those), the 200 most recently changed, go into `Store.Routes` (name, distance, climbing, map picture) and the shelf as `SavedRoute.From = "rwgps"`, `Added` = their `updated_at`, so newest first
- then each missing shape from `/api/v1/routes/{n}/polyline.json`.
- `ImportRoutes`: new ones join, ones gone from the list leave unless used on a ride, and one the member removes is kept `Hidden` so it stays removed (adding it by hand or using it brings it back).
- A 401 marks it `Broken`: My routes alerts and shows Reconnect.
- **Disconnect** posts `/oauth/revoke.json` and drops the connection and its unused routes (used ones become the member's own).

### Send to Garmin (`garmin.go`; Karl, 2026-12-11: only this, nothing read from Garmin)

- a signed-in member puts a ride's route on their Garmin as a course (Garmin Connect Developer Program, Courses API: `POST /training-api/courses/v1/course`), and Garmin Connect syncs it to their device.
- The button (`form.garmin-send`, icon `send`) is beside GPX in the ride page's Route section (`#route`, `calView.GarminOn`) and in the open card's `.mr-links` (`nextRideView.Garmin`, `.mr-garmin`),
  - only for a route that shows (`RouteGPX`) once the president has saved the app on Security → Connections (Garmin card: Client ID, Client Secret, the Redirect URL to add on Garmin's portal, members connected; `GarminApp`, `POST /admin/garmin/app`). site.js sends it with fetch (`Accept: application/json`) and shows the answer as a toast (`calFlash["garmin"]`, `garmin-*` in `calError`)
- signed out it goes to Sign in, not connected (or `Broken`, or `NoCourses`) it goes to Garmin, and the course goes once they're back
- without the script a redirect to the ride page `#route` with `ok=`/`err=`.
- Connecting is OAuth 2.0 with PKCE (Garmin's "OAuth2.0 PKCE Specification": `connect.garmin.com/oauth2Confirm`, token from `connectapi.garmin.com/di-oauth2-service/oauth/token` with the client secret and code verifier; `garminWaiting`, in memory by state, 10 min, holds member, verifier and the ride to send), back at `GET /my-routes/garmin/back`
  - not a cookie: on a phone the home screen app goes to Garmin Connect, which answers in Safari (cookies apart), so the answer only needs the same member signed in
  - the same answer twice (Garmin's code works once) is a success when the first connected them in the last minute
- then `/wellness-api/rest/user/id` and `/user/permissions` (`COURSE_IMPORT`, else `NoCourses` and "tick Courses").
- `GarminMember` keeps the tokens (access refreshed 10 min before its day runs out; Garmin replaces the refresh token each time; a refused refresh or a 401 marks `Broken`, a 403 on a course `NoCourses`, and the next tap reconnects) and the last 20 sends (`Sent`: ride, route, course ID),
  - so sending a ride again deletes its old course first.
- The course is made from the route's GPX file (`cachedGPX`, the GPX button's cache and `fetchGPX`, so Ride with GPS keys or the Strava connection are needed): track points (route points when there's no track),
  - thinned to one per 15 m (wider until it fits) and filled in so no two are over 100 m apart, at most 10,000 (`coursePoints`; too long = `garmin-long`)
- name "Ride name · Sat Dec 12" (≤100), the ride page as description, `ROAD_CYCLING` / `GRAVEL_CYCLING` / `MOUNTAIN_BIKING` from the ride's bike, distance and climbing (the route site's own climbing when known), `WGS84`.
- My routes lists its connections in one box (`.route-conns`: a row each, name, Ride with GPS's public route count, a muted Disconnect at the end; a Connect or Reconnect button when not connected) above Route link; it has Connect Garmin / Disconnect (which deletes the registration at Garmin, `DELETE /wellness-api/rest/user/registration`, as Garmin requires); deleting a member drops theirs.
- CSP `form-action` allows `https://connect.garmin.com` for the no-script redirect.
- Course endpoint and fields are from Garmin's Courses API as other apps use it; the first real send after Garmin approves the club is the check.
- Tests: `garmin_test.go` (a fake Garmin).

### Start pins (`startpin.go`, `Store.StartPins` by `placeKey`: start name, case and spacing ignored)

- the admin ride and weekly forms have **Map pin** under Start location (a Google Maps link, a maps.app.goo.gl share link, followed by the server through Google Maps hosts only, or "38.28, -76.55"; `resolvePin` takes the place's own `!3d…!4d…` pin before the map's `@…` view).
- Saved for that start name, so every ride from it shares it (Salem lot 1 = Salem Lot 1); an emptied box removes it, a link it can't read saves the ride and says `err=mappin`.
- A link pasted into **Start** itself (a leader's share link after the name) is taken off the name (`splitPlaceLink`; a box holding only a link stays as typed): on the admin forms it fills an empty Map pin box (`placeFromForm`),
  - on the public Add a ride form it pins the start only when the ride isn't held and the place has no pin yet (`pinFromLink`; not Google Maps = dropped).
- `RideOcc.Spot()`: the place's pin, else the Strava event's.
- It drives Directions (exact spot), the forecast and, for a ride with no route picture that isn't virtual, a **start map** across the top of the ride page (`startMapFor`, `ride-banner-map`, linking to Directions, "© OpenStreetMap" credit):
  - the server draws it once per spot from OpenStreetMap tiles (zoom 15, 1200×450, a club-red dot in the middle; `User-Agent` names the site, one map at a time per their tile policy),
  - keeps it as `DATA_DIR/maps/start-<lat>_<lng>-z15.jpg` and serves it at `/calendar/ride/{key}/map`, so visitors' browsers only ask this site.
- It's drawn when a pin is saved, or on the first page view (shown from the next one).
- **Rides & events → Start maps** (`startpinadmin.go`, `/admin/starts`, website admins): every start the in-person rides use over the next year (`startsAhead`, one row per `placeKey`, spelled as the first ride has it), No map pin first, then Pinned (plus saved pins no ride uses now), soonest ride first
- each row has the ride count and next date (linking that ride's admin page), the Map pin box (`savePin`, same rules as the ride forms; emptied = pin removed), and Find (the ride's `Directions`, a Google Maps search for the start's name).

### Bike type (`bikes.go`)

- `CalRide.Bike` / `RideSeries.Bike` (weekly dates follow it): "road", "gravel" or "mtb", set by a **Bike** row of buttons with the drawings (Automatic, Road, Gravel, Mountain bike; `bike-opts`) under Level on the admin ride and weekly forms,
  - and a Bike row of buttons with the drawings on the public Add a ride form (`bike-pick`, in-person rides only; left unpicked it stays automatic)
- cleared for events.
- `RideOcc.BikeType()`: the pick, else a guess from the name and description (`bikeNames`: mtb, mountain bike, singletrack, off-road, MoNR, ThONR → mtb; gravel, dirt road → gravel), else road; nil for events and virtual rides.
- `RideSeries.BikeType()` the same for the weekly list.
- Shown as a chip after Community on the ride page (`ride-chip bike`), in a card's square (`Mark`), and before the time (or after the name in the admin lists) in the calendar's month and day lists,
  - the admin calendar and the admin ride and weekly lists (`bike-badge`, `cal-bike`, like the Zwift logo), with the club's own geometric drawings (big wheels cut where tubes cross them, flat ends, square corners) `bike-road`,
  - `bike-gravel` (dotted ground), `bike-mtb` (flat bar, low top tube and seat stays, knobby tyres, rough ground) in `icons.go`.

### Forecast (`weather.go`)

- api.weather.gov (no key; `User-Agent` names the site) hourly forecast at each ride's start for the next 6 days (`RideOcc.Spot()`: the start's map pin, else the Strava event's, else Leonardtown 38.2912,-76.6355; no time = 9 am; not virtual or cancelled),
  - read every 30 min by `weatherLoop` (points → `forecastHourly`, then `/alerts/active?point=`, cached in memory).
- **Over the ride** (`rideweather.go`, `RideWeather`): the hours from the start to the likely finish (`weatherLength`: the calendar length `o.Length()`, at most 6 h), and warning chips for those hours, most serious first (`weatherFlags`):
  - an NWS alert that overlaps them (severe ones red; marine and beach ones skipped, `skipAlert`), Storms (a thunderstorm hour),
  - Feels N° (wind chill ≤ 32°F, tooltip says watch for ice when the temperature itself is ≤ 32; heat index ≥ 95, red from 105, from `relativeHumidity`), Wind N mph (top of the range ≥ 20).
- The ride page's Details row (`ride-weather-row`) shows the chips, then the hour strip (`wx-hours`: hour, icon, temperature, rain bar and %, an arrow pointing where the wind blows (`WindTo`) and its top speed; each hour's full line in its tooltip).
- The ride email's Weather line is the start hour plus the chips' words.
- Not started when SITE_URL is localhost (`localSite`), so previews don't call it; `-demo` fills the cache with made-up weather instead (`demoForecast`).
- `Forecast.Night` (from `isDaytime`) swaps the sun for a moon on ride cards.
- Each hour in the strip (ride page and My Membership) shows its rain chance with a drop icon (`icon "drop"`) and the wind as an arrow pointing where it blows, the direction it comes from (`WindDir`, "SSE") and the top speed.

### Ride cards (`ridecard.go`, `.ride-card` in site.css)

- Next Rides (`upcomingTpl`, `{upcoming-rides}` on any page; the home page has Coming up instead, `comingUpTpl`, docs/look.md) and calendar Coming up (`{{rideCard .}}`) draw the same card from `upcomingRides` (which adds RSVPs and the forecast),
  - as a row of a ride board (look: docs/look.md, Ride cards look).
- The day (weekday over the date's number) down the left, status pill (On / Cancelled · note; an On note shows under the place), name, place
- top right `Mark`, saying what it is: an event's icon, else the Zwift logo, else the ride's bike (`rc-mark-bike`), else nothing (no route shape: the ride page shows the route).
- Row Start · Distance (`Miles`, rides only) · Weather (icon + temp at the start hour; the ride's most serious warning chip other than wind (`CardFlag`), else its highest rain chance over the ride from 30%, else the wind; full forecast in the tooltip; the icon moves a little (sun turns, clouds drift, rain bobs, storms flicker), still under `prefers-reduced-motion`)
- a cell with nothing is left out.
- Foot: the pace bar (`Pace`: the levels lit on a three-part bar with their name; speeds in its tooltip) and `GoingCount` (RSVP head count, else `AllGoing`: Join ride plus Strava, each person once).
- The card is a `div`
- its name is the link (`rc-link`, stretched over the card by `::after`), so the foot's **Join ride** button (`a.rc-in`, `href=/calendar/ride/KEY#going`, `data-key`) is a sibling link, never nested
- parts with a `title` sit above the stretch (site.js forwards their taps to the name link).
- See Join ride on cards below.
- Card icons are Phosphor duotone (`cardicons.go`, MIT); button icons stay Lucide (`icons.go`).
- **An open leader spot is passive in public** (Karl's choice, 2026-12-06): nothing a visitor or member sees asks for a leader.
- The calendar (`cal-lead`, pop-up card) and the newsletter's rides block show only who's leading (`RideOcc.LedBy`, "Led by …", or nothing)
- ride cards have no leader pill
- the ride page lists each group's spot as "No leader yet" (muted, not amber) with I'll lead
- the newsletter's page, its email and the issue announcement don't list rides needing leaders
- new-ride emails don't add "still needs leaders".
- The admin side still flags it: the attention list's "needs a leader" line for rides in the next 6 days, `LeaderSummary` ("Needs a leader", "Needs 2 leaders") and the open/partial colours on the admin calendar, home and app, the newsletter editor's count, and the club inbox's "Leaders now" lines.
- On phones the current month's day list (`cal-list`) leaves out the rides Coming up already shows (`skipUpcoming`), so it carries on from there.

### Month arrows (`calendar.html` `.cal-nav`, site.js)

- the ‹ › links (and the empty month's "Next month ›", and the ← → keys) fetch `/calendar?m=` and swap only `.cal-main` (month bar, grid, day list), with `pushState` and Back, so the page doesn't jump to the top on a phone; any failure falls back to a normal page load.
- Without the script they are plain links.

### QR codes

- (`qr.go`, own encoder: byte mode, level M, versions 1–10; format/version words checked against the ISO tables, Reed–Solomon by syndromes; `QR_OUT=dir go test -run QRLayout` writes sample SVGs to scan)

- .
- Template func `qr path label` (SITE_URL + path).
- `/qr/{join|ride-waiver|calendar}` fills a phone screen (ride pages' **Waiver code** button links `/qr/ride-waiver`; on a computer, i.e. `hover:hover` + `pointer:fine` + 768px wide, the ride page's Share, Ride alerts and Waiver code, and the calendar page's Ride alerts and Subscribe (`cal-sub-btn`), are hidden by site.css, leaving Add to calendar and Directions, and Add a ride or event)
- Rides & events → **Signs to print** (`/admin/signs`, every admin) prints one sign per sheet (`qrSigns` in signs.go).

### Join ride (`imin.go`; meant to replace Strava RSVPs)

- every calendar item's page, rides and events alike (Karl's choice 2026-12-10: meetings, parties, clinics and community events get the ride layout and Join ride), not past,
  - cancelled or waiting (`canJoin`, which never takes the store's lock, so it's safe inside `UpdateRide`), has a Who's going section
- an event tied to an invitation (rsvpcal.go) has the RSVP instead (`takesImIn` = `canJoin` and no invitation: the ride page, the next ride card and the `/in` handler, which answers `err=noride`).
- An event never asks for the waiver (`AsksWaiver` is false for it, so no First club ride tick, `First` dropped server side, no Sign the ride waiver, no first-ride inbox email) and has no pace groups.
- The section: name, pace group (when several: radio pills, `.in-groups`, "Not sure" ticked), optional email "for changes", First club ride tick
- signed in (members.md Member sign-in) no name or email boxes: the member's name and member email, `RideRider.Member` set, so any of their signed-in devices shows them in and can say they're out (`isMe`: only this member for signed-in entries, only the original guest browser for anonymous entries; a guest who signs in on that browser and taps I'm in turns their guest entry into the member's, no second entry) (honeypot + form token, 20/hour/IP, 100 per ride).

#### Phones and tablets (under 1100px)

- a bar along the bottom (`.in-dock`: "N going" + up to 4 `Initials`, or the date and time, and Join ride;
  - once in, green "You're in · group" (or Sign the ride waiver for a first ride) + Join ride pressed)
  - whose Join ride (`data-sheet`, a link to `#going` without JavaScript) opens the form as a bottom sheet (`#in-form` with `.in-head`, `sheet-open` on `<html>`, `.in-scrim`; Esc, the scrim or × closes it).
- site.js sends `.in-form` and `.out-form` with fetch,
  - swaps `.going-act`, `.in-dock` and `.ride-going` for the ones in the returned ride page and shows its message as a `.toast`
- an error stays in the form (`.in-err`), anything unexpected sends the form normally.
- Computers keep the form in the right column.
- A new rider (not an update from the same browser) sends the admins' **Riders joining rides** alert (`alertRiderIn`; docs/website.md, Admin alerts), once per person per ride,
  - **30 seconds later** (`tellJoined`, `joinAlertWait`; Karl, 2026-12-10: a tap taken back at once tells no one): `time.AfterFunc` reads the ride again then and sends only if they're still on it, with their entry's name and First as they stand
- gone by then, their `Told` keys are dropped so joining later alerts (a restart inside the 30 s loses that alert; tests leave `App.joinWait` at 0, at once).
- The same wait covers the club inbox's First ride email.
- `CalRide.Told` keeps the device hash (and `m<id>` when signed in) of everyone announced, so Join ride, Can't make it, Join ride again puts them back on the list without a second alert or First ride email; cleared with the device codes 30 days after the ride.
- `CalRide.Riders` (`RideRider`: ID, Name, Email, Group, First, Device, Member, Added).
- The browser gets an HttpOnly `pv_rider` cookie (random, path `/calendar`, 400 days)
- the data keeps only `deviceHash` (secret-salted), which shows Join ride pressed (`in-toggle` in ride.html: green "You’re in" with a tick, `aria-pressed`, tooltip Can't make it; tapping it posts `/out`, in the bar and in Who's going) and fills the name next time (`RiderByDevice`).
- Public: `ShortName` chips and the count.
- The count everywhere (ride page headline, phone bar, `GoingCount` on cards, `Meta` in lists) is `AllGoing`: Join ride riders plus who joined the Strava event,
  - someone who did both counted once (`sameRider`: first name and last initial against `StravaInfo.Names`, the short names the hourly sync keeps from `readGoing` only for this and never shows; first name alone when that's all either has).
- With no Join ride yet, lists say "N going on Strava"; the ride page's Strava row always says it.
- Never emails.
- A first ride ("You're in" with First club ride) shows a Join PaxVelo button, like a visitor's public RSVP thanks.
- A first ride tells the club inbox ("First ride: …", in the Morning summary unless the ride is today or tomorrow) and shows **Sign the ride waiver**.
- `applyStatus` → `mailRiders`: cancelled / back on emails to riders with an email (kind "Ride change", `SendDirect`; "Find another ride/event" by `Noun`).
- Admin ride page lists riders with emails, Remove (`/admin/rides/{key}/riders/{id}/remove`).
- `tidyRiders` at startup drops emails, device codes and `Told` 30 days after the ride.
- A signed-in viewer sees members' photos in place of their initials, on the ride page and the calendar's cards (members.md, Member photos).

### Join ride on ride cards (`cardin.go`, Karl 2026-12-10)

- Next Rides, Coming up and the calendar's pop-up card (`cal-pop-foot`) draw `a.rc-in` on rides that take Join ride (`RideOcc.Joinable` = `canJoin` and no RSVP invitation, like `takesImIn`, set by `withJoin` after `withRSVPs` in `upcomingRides` and `withJoinMonth` on the calendar page; rides and events, never past, cancelled, held or an RSVP event).
- Those pages are the same HTML for everyone, so the button is neutral; on a joinable card without an RSVP the going count is always drawn (`rc-going[data-in]`, `hidden` at 0) so site.js can change it.
- `GET /calendar/mine` (`no-store`, JSON): `in` = keys of rides in the next 120 days (`mineDays`) that `takesImIn` and this device's `pv_rider` hash for guests or the signed-in member is on (`riderOf`)
- signed in also `ft` (a form token), `signed: true` and `waiver` = keys of rides that `AsksWaiver` when `waiverCounts` is false for that year.
- Nothing else about the person.
- Signed in, site.js turns the button into a toggle (`role=button`, `aria-pressed`, `is-in` green "You’re in", tooltip Can't make it) that posts `/calendar/ride/KEY/in` or `/out` with `ft` and an empty `website` (no group: "Not sure"; no `from`, so not counted as `CardIns`),
  - checks the landing URL for `ok=in`/`ok=out`, flips every button with that key, ±1 on the card's count and shows the toast
- any failure opens the ride page.
- A `waiver` key, a signed-out device (pressed if the cookie is on it, but taps open the form) or a tap before the answer follows the link.

### Next ride card

- , now the **My Membership card** (`nextride.go`; templates `mm-card`, `mm`, `mm-ride` in `membership.html`, which `nextRide` executes; `nextride.html` is only a pointer; site.js side and look: docs/website.md and docs/look.md, My Membership card; the page itself: docs/members.md, Member page):
  - `GET /calendar/next` (always `Cache-Control: no-store`) answers a signed-in member (`signedIn`) with an `aside.mm` fragment (their `membershipView` with `Card`, plus `Next` from `nextRideOf`), else 204: signed out, the switch leaves them out,
  - or no ride and nothing to do (no ride but something to do = the strip alone).

#### Picker (`pickNextRide`)

- the soonest ride in the next 7 days (`nextRideDays`, today through today+7) that `takesImIn` (Community rides and events too, Karl's choices 2026-12-10; neither ever asks for the waiver), and hasn't rolled out (`rolledOut`)
- one the member is on (`riderOf` by this device or member ID) stays on the card, green with You're in, so a later ride never takes its place (Karl, 2026-12-11)
- several that day → the one they're on, else the first whose `Levels()` suit their join answer (`rideLevelsFor`, `suits`), else the earliest.
- Pace group (`pickGroup`, rides with 2+ groups): `groupLevel` A = elite, B = intermediate, C = social, the first of their answer's levels (gentlest first) the ride has, else none.
- Pace (`.mr-pace`, tooltip `Level`): the group’s "B · 18–20 mph", else the ride’s only level, else its level that suits them; `PaceName` beside a three-part bar (`paceParts`: the group’s level lit, else each of the ride’s levels; none for an event).
- `?after=<key>` (site.js, right after the card's Join ride or a comment) draws that ride if still `takesImIn`,
  - `.mm-ride.is-in` with a green "You’re in · group" (`.mr-going`, a button in `.mr-out` posting to `/calendar/ride/KEY/out`: tapping it takes them off the ride without leaving the card, tooltip Can’t make it) when they're on it.

#### Waiver

- a ride that `AsksWaiver` and a member without a waiver for the ride's year (`waiverCounts`: `SignedWaivers` (a Family plan's counts) or a ride waiver tied to them that year) gets **Sign waiver** (`/ride-waiver`, tooltip Sign the ride waiver) instead of Join ride.
- Join ride (`.mr-join`) posts `/calendar/ride/KEY/in` with `ft`, the picked `group`, `from=card` and the honeypot; faces (`.mr-faces`, 3 and "+N" for the rest) are like the ride page’s (photos, the viewer being signed in: `ridersWithPhotos`), `.mr-count` = `AllGoing` (left out at 0).

#### Token age

- Join ride takes a signed-in member's genuine form token at any age (`riderToken`; the card is often tapped within 2 s); signed out still needs `validFormToken`'s 2 s.

#### Switch

- (`Store.NextRideCard`: `""` Off (default) / `board` / `all`; Rides & events → My Membership card, `POST /admin/rides/next-ride`, every admin): Board only = the member's email is an admin login whose level is board or president (`levelOf`).
- A card Join ride that adds a rider bumps the week's `CardIns` in stats.json (a count only; docs/website.md, Stats).
- `-demo` sets Everyone.
- The ride part starts with a red label, `.mr-label`: "Community ride" / "Community event" for a Community one, else "Next ride" / "Next event" (`Noun`), and shows "8:30 am, Place" (`When`).
- Open (and on the page) it adds `.mr-more`: the start map (`Map`: the drawn `/calendar/ride/KEY/map` whenever the start has a pin, route or not) with Directions, or a Directions pill; the weather hours; the last 3 comments (`Recent`) and the comment form (`CanComment`).

#### Weather (Karl, 2026-12-10)

- with a forecast (`forecastFor`, `nextRideView.Weather`) the foot has the Weather pill `.mr-wbtn` (the start’s icon and temperature, `Line` as tooltip; a tap opens the card at the hours) and `.mr-more` has `#mr-weather` with the ride page's warning chips and hours (`wx-flags`, `wx-hours`, copied from ride.html: keep the two alike)
- none without a forecast (virtual, cancelled, over six days).

### Ride comments

- (`ridecomments.go`, `CalRide.Comments` = `RideComment`: ID, Member, Name (short name then), Text, Added; a weekly ride's date stores them like its riders, `UpdateRide` on the occurrence key)

#### anyone reads, only a signed-in member (`signedIn`) writes

- .
- Ride page: `section.ride-comments#comments` at the foot of the main column (after Route): Comments + count (`rc-n`),
  - oldest first (`ol.rc-list > li.rc-item#c-ID`: `rc-face` (photo for a signed-in viewer, `memberPhotos`, else initials), `div.rc-meta` (name, `<time>` "Dec 10, 3:04 PM" with the full date as tooltip, Delete for its author), `p.rc-text` escaped with `<br>`s, no links made)
- signed in a `form.rc-form` (textarea ≤500, `ft`, honeypot, Post), signed out **Sign in to comment** (`/signin?next=/calendar/ride/KEY%23comments`).
- Its ok/err (`commented`, `uncommented`, `comment…`) shows in the section, not the top.
- Comments open (`commentsOpen`): not held, up to 30 days after the ride (cancelled too; "thanks all").
- Comment forms accept `application/json` for in-place updates. Likes return the confirmed state and count. Posting and deleting return the visible count and rendered list, limited to the latest three on the card. Plain forms redirect.
- `POST /calendar/ride/{key}/comment`: same origin, honeypot, `riderToken` (any age, signed in), text trimmed, line breaks kept, a run of blank lines → one (3 at most), cut to 500 letters (`cleanComment`); 20/hour/IP and 10/hour/member; 200 per ride; back to `#comments` (also with `from=card`).
- `POST …/comment/{id}/like` sets or clears the signed-in member's like (`on=1` or `0`) on a visible, open comment. Same-origin, form token and honeypot checks apply. Limits are 120 requests per member and 360 per IP per hour. Member IDs stay in the comment's optional `likes` array. Views expose only the total and the viewer's own state. Likes expire with their comment and never trigger comment mail.
- `POST …/comment/{id}/delete`: its author only (the admin session's cookie isn't sent on public pages); admins remove any on the ride's admin page (Comments card, `POST /admin/rides/{key}/comments/{id}/remove`, every admin).
- The page is `no-store` and `X-Signed-In` pages aren't kept by sw.js, so one member's Delete buttons aren't cached.

#### Shadowban (`Member.CommentsHidden`, `RideComment.Hidden`)

- The ride's admin Comments card has **Shadowban** / **Unban** by each member's comment (`POST /admin/members/{id}/shadowban`, `on=1|0`, `ride=` sends it back to the ride; president and the setup password only, `a.president`, so other admins see neither button); the member page shows a Shadowbanned tag and Unban.
- `SetCommentsHidden` sets the member flag and `Hidden` on their comments on every ride; new comments take `Hidden` from the flag when posted, so Unban shows them all again.
- A hidden comment shows only to its author, signed in (`commentViews`); posting looks the same to them ("Comment posted.").
- `CommentCount` (ride cards, home) leaves hidden ones out; the author's own My Membership card counts theirs, so nothing looks off to them.
- Comment emails leave them out (`mailRideComments`); admins see them on the ride's admin page with a Hidden tag.
- Ride cards add `rc-count` (message icon + N, tooltip "N comments") to the foot; the home page's next rides redraw within a minute like `GoingCount` (`upcomingLoop`).
- The My Membership card has the Comments pill `.mr-cbtn` (with the count) and, open, the last 3 comments and `form.mr-cform` (`from=card`), in every state (Join ride, waiver, You're in).

#### Emails (kind "Ride comment", `SendDirect`, like `mailRiders`)

- to the ride's leaders who took the spot signed in (`Leader.Member` → member email; Strava or typed-in leaders have none) and the riders going with an email (a signed-in rider's is their member email), each address once
- a reader's own comments are left out of their copy (by member, or the author's member email), and none goes when nothing is left.

#### Batching (`CommentsDue`, `mailComments` in `rideMailLoop`, every 20 s)

- a ride's comments newer than `CommentsMailed` go once the newest is 5 minutes old (`commentMailWait`), one email per address listing each ("**Karl K.**: text"; subject "Comment on / Comments on name, date"),
  - See the ride button (`#comments`) and **Stop emails about this ride** (`/calendar/ride/{key}/comments/stop?t=`, a per-ride code of the address, `commentStopCode`; opening it only shows Stop them, the POST adds the code to `CommentStops`).
- Held while `EMAIL_DAILY_LIMIT` is used up; test mode logs them.
- Each comment bumps the week's `Comments` in stats.json (a count only).
- `tidyRiders` (startup) and the loop (daily, `TidyComments`) drop comments, `CommentStops` and `CommentsMailed` 30 days after the ride.
- `-demo` adds comments to Point Lookout Century and Early Coffee Spin (already emailed) and 6 weeks of counts.

### Ride alerts (`push.go`, `pushcrypto.go`; web push with stdlib crypto only)

- the bell **Ride alerts** button (`push-btn` template, on the calendar and ride pages):
  - site.js shows it on every browser and a tap opens the `push-panel`: **Notify this phone** where `PushManager` exists and notifications aren't denied (on an iPhone only once the site is on the home screen),
  - then once on ("Alerts on") the **Ride changes** and **Club news** switches and Turn off alerts;
  - and everywhere a **Cancellations by email** box, see Ride alert emails;
  - plain inputs, no `<form>`, since the panel sits inside a `<p>`.
- It subscribes with the site's VAPID key (`Store.PushKey`, P-256, made once; `/push/key`) and posts the subscription to `/push/subscribe`:
  - same origin, 30/hour/IP;
  - only `fcm.googleapis.com`, `android.googleapis.com`, `*.push.apple.com`, `*.push.services.mozilla.com`, `*.notify.windows.com` over https, so the site never posts to an address a visitor picked; cap 5000.
- Nothing ties a phone to a member (`Store.PushSubs`: endpoint + keys + added + `NoChanges`/`NoNews`); the backup download leaves key and phones out.

#### Topics (`topicChanges`, `topicNews`; `PushSub.Wants`)

- both on by default, stored as what was turned off so phones from before topics get both
- the switches post `{endpoint, topics}` to `/push/topics` (same origin, 60/hour/IP; `{endpoint}` alone reads them; an endpoint the site doesn't have is a 404 and site.js turns alerts off on that phone)
- re-subscribing keeps the choice, and sw.js's `pushsubscriptionchange` sends `old` so it moves to the new address.
- `applyStatus` → `alertRide`: a cancellation ("Cancelled: name", day, time · note) or a put-back ("Back on: name") of a ride today or later, not held,
  - goes to every phone with Ride changes on (`pushAll(m, ttl, topic, done)`, background, 4 at a time; `Topic` = ride key so a newer alert replaces an older one; TTL until the ride starts, 1–48 h)
- 404/410 answers forget the phone.
- Encryption is RFC 8291 aes128gcm (checked against the RFC's worked example in pushcrypto_test.go), signing RFC 8292 ES256 with `sub` = SITE_URL. sw.js shows it (`badge.png` = white PV for Android's status bar) and opens the ride on tap; `pushsubscriptionchange` re-subscribes.

#### Send an alert

- (`pushalerts.go`, Communications → **Phone alert**, `/admin/email/alerts`, board only): title ≤60, message ≤180, Opens = home, the calendar, a ride/event of the next 5 weeks,
  - or another page (`alertLink`: a `/path` on this site, a full SITE_URL address becomes its path, anything else refused)
- a live notification preview

#### Send to N phones

- goes to phones with Club news on (TTL 24 h, tag `news-<id>`).
- At most 5 a day (club time, `alertsPerDay`), counted in `AddPushAlert` before sending; none sent and none counted when no phone has Club news on.
- `Store.PushAlerts` keeps the last 50 (when, who, title, message, link, phones, reached once done), listed on the page.
- Listed on Communications → Automations as "Ride alerts" with the phone count per topic.
- The in-app browser pane can't test it (no push in private windows): test on a phone.

### Ride alert emails (`alertmail.go`, `Store.AlertEmails`, `alerts.html`)

- the panel's email box posts JSON to `/alerts/subscribe` (same origin, honeypot `website`, 5/hour/IP, 3/hour/address, cap 3000; same answer for any address) and emails a Confirm link (`/alerts/email?t=`; GET only shows the button, POST confirms; unconfirmed ones are dropped after 7 days).
- A new guest address on Join ride or a loaner request gets a confirmation link for that entry alone. Only the button (POST) enables changes and comments or releases the latest loaner answer. Changing the address requires a new check. I'm in again with the same unconfirmed address sends a new link (within the mail guard's daily limit; a held resend keeps the earlier link working). It never adds the guest to all ride alerts.
- `applyStatus` → `mailAlerts`: the same cancellations and put-backs as the phones go to confirmed addresses, one at a time with `SEND_DELAY` (kind "Ride alert"), skipping riders on that ride with the same address (they get `mailRiders`).
- Each has a Stop link as its Unsubscribe (`SendAlert`; `/alerts/email?t=&stop=1`, Gmail's one-click posts to it).
- Nothing ties an address to a member; counted on the Automations "Ride alerts" row.
- The calendar API's `cancelled` sends neither phones nor emails.

### Ride waivers (`ridewaivers.go`, `ride-waiver.html`)

- `/ride-waiver` (noindex; linked from the footer, Our Rides' questions and the free First Ride box in `{membership-plans}` on Home; `/loaner` opens it with the club bike picked) is for first-time riders: name, email, Club loaner bike or My own bike,
  - agree, signature (drawn or typed, `signature-pad`), parent or guardian for a rider under 18.
- No explanatory text on the page (Karl's rule).
- Own bike signs the League waiver; loaner signs `waiver-loaner.html` then the League waiver (`forRide`; the loaner text shows by CSS `:has()` once picked); a minor adds the guardian release.
- Kept as `Store.RideWaivers` (texts in `waiver_texts`), one per signer+rider+bike per club day; honeypot + form token + 10/hour/IP.
- `MemberID` ties one to the member with that email (at signing, and `linkRideWaivers` on every new member, delete and startup).
- Admin: Waivers → First rides (per year, CSV), signed copy `/admin/ride-waivers/<id>` (board; Delete), and the member's page lists theirs.
- A new one (also a loaner request's) sends the board's **Waivers signed** alert (`alertRideWaiver`).

### Loaner bikes (`loaners.go`, `Store.Loaners`; Rides & events → Loaner bikes, every admin)

- the fleet (`LoanerBike`: size, rider heights, bike, `Ready` = the Status select Available/Not available, saved on change;
  - marking a reserved bike off warns `bike-held-off`;
  - with none available the public pages stop offering loaners: `loanersReady` template func (`Site.loaners`, set in `routes()`), the ride waiver's bike choice and Home's First Ride box, redrawn by `loanersChanged`;
  - seeded once with XS 2017 Trek Domane 47 cm and XL 2018 Cannondale Synapse 61 cm ready, M and L empty).
- Every group ride on the road (not events, virtual, cancelled or waiting rides) shows the ready bikes on its page until 8 pm the day before (`loanerOpen`); taken ones say Reserved.
- `/calendar/ride/<key>/loaner` is the ride-waiver template in loaner mode: bike, name, email, loaner waiver signed with it (`rideWaiverForm`), 5/hour/IP.
- A waiting or confirmed request holds that bike for that ride (`bikeHeld`)
- the club inbox hears of it (`clubNotice`: in the Morning summary unless the ride is today or tomorrow), admins with alerts on get a Confirm / Look first alert, and Home shows it
- admins Confirm / Decline (optional reason) / Cancel, and the rider gets a `mailLoaner` email each time.
- A bike held for a ride coming up can't be removed.

### Strava import

- Security → Connections → Connect Strava (needs a Strava API app, its Client ID/Secret in paxvelo.conf or typed on Connections: callback domain = site host, one athlete, paid subscription on the owning account).
- Hourly sync of club events (reads them like Strava's apps do, not a documented API), daily past-events import.
- **No doubles** (`upsertExternal`): an event on a weekly ride's day with its name or start time links to that date
- one matching a one-off made on the website (`sameOneOff`: same day, and the same name, or an event of the kind its name sounds like by `guessKind` (a meeting posted under another name or at the wrong hour), or a ride at the same start time) is merged into it and marks it `Linked`:
  - it keeps its own name, time, place, details, key and RSVP, gets the Strava link and details, and when the Strava event goes it just loses the link.
- A Strava-made copy already on the calendar is folded into a matching website one made later (and removed) unless non-Strava leaders signed up on it or it has comments
- its riders move over (`takeRiders`: each once by device or member, a pace group the website ride lacks becomes Not sure, `Told` merged; Karl, 2026-12-11, after a leader re-added a Strava SaMR someone had joined) (admin Ride history, and how often each route is ridden: `ClubRoutes` fills the ride forms' Route box).
- The public Club Routes page was removed (2026-11).
- Private Strava events are shown in full (notes, start address): the club makes them private only to keep bots out.
- Private Strava routes stay hidden.

### Ride page layout (`ride.html`, laid out like an event page on Strava, in the club's colours)

- the route across the top (`ride-banner`: Strava's map picture `Route.Map` when it sent one, else the route's line drawn wide, `Route.Banner` / `shapeFit`; without a shown route, the start map when the start has a pin (Start pins), else nothing)
- status chips above the title (Cancelled / Ride is on / Community; the full `ride-status` box only when there's a leader's note, )
- the title
- `ride-when`: a date badge (`RideOcc.Badge`: DEC / 5 / Sat), the date and time, "N people are going" with initials, and Share (phones only; Join ride is the Who's going form beside it on computers, the bottom dock on phones)
- a numbers row (`ride-stats-row`: What for events, Level or Levels as a pace bar (`Pace`) with the speed range under it (`PaceMPH`: "16–20 mph", "18+ mph"), Distance, Climbing; three across on phones)
- phones show the date short (`d-short`: "Sun, Dec 6 · 9:00 AM", in the top and the Details row, so Add to calendar stays on its line) and Share as an icon beside the date
- **Details** (`ride-details`: date with Add to calendar, start with Directions, Virtual line, forecast, a ride's Hosted by (an event's is in its Hosted by card), the Strava event), then the phone-only Ride alerts / Waiver code row
- **About** (description, Strava notes)
- **Route**.
- On computers the side column runs from the top of the page, beside the map and title (docs/look.md).
- The side column has Who's going (or the RSVP) and **Hosted by** (`ride-host` template: PaxVelo, then each pace group's leader as "Ride leader" or Needs a leader with I'll lead, plus Leading this ride?; an event's is `event-host`: PaxVelo for a club event, its `HostedBy`, and `Leaders[0]` with its `HostLabel` (Host, Instructor) under the name, no I'll lead or Leading this ride?)
- a page with no side column shows Hosted by under the loaner bikes.
- Events get the same page as rides (Karl, 2026-12-10): side column, Who's going, the phone bar and the top's "N going" with faces; only the What row, the missing pace groups, levels and waiver asks, and the Ride alerts / Waiver code row (rides only) differ.

