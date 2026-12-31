<p align="center"><img src="docs/logo/strip.png" width="720" alt="The Schuhkarton logo in six of its colours"></p>

# Schuhkarton

The digital shoebox: a fast photo and video gallery for your own folders. One
small binary serves it to the browser on desktop, tablet and phone. Face
recognition is optional and runs in a separate container, on the same machine
or another one.

- **Views:** a timeline (justified rows, square grid or mosaic, grouped by year,
  month or day, with a year scrubber), memories (events and "on this day"), a map, places,
  people, albums (the folder tree), videos and favorites.
- **Search without syntax:** a filter panel with people, places, year, month,
  season, weekday, weekend or workday, time of day, type (photos, videos, Live
  Photos, selfies, screenshots, panoramas, with text, with location,
  favorites), camera and category. Several values of one kind mean "or";
  different kinds mean "and". Plain words work too ("sommer 2019 lübbecke"),
  and they search the **text in the pictures** (`XMP-dc:Description`, e.g.
  OCR text). Text matches are highlighted on the tiles. The filter panel
  also contains the sort options for people, places and search results.
  Type to narrow people or places, or expand the first six rows.
- **Syntax for power users:** `ort:`, `person:`, `jahr:2019`, `monat:juni`,
  `jahreszeit:sommer`, `wochentag:samstag`, `tag:wochenende|werktag`,
  `tageszeit:abends`, `typ:video|live|selfie|screenshot|panorama|text|gesprochen|gps|favorit`,
  `kamera:`, `kategorie:`, `album:`, `text:`, `datum:2018-06`,
  `importiert:heute|gestern|woche|monat|letzter|2026-12-06` (when files came
  into the library); `-` excludes
  (`-typ:screenshot`), quotes group words (`ort:"Porta Westfalica"`).
- **Viewer:** zoom (wheel, pinch, double tap), swipe, slideshow, filmstrip, and
  details with a mini map, camera data, people and the full picture text. Also
  face boxes with naming, Live Photos, favorites, download and printing
  (full resolution, turned like on screen, HEIC and RAW too; `P` or Ctrl+P
  in the viewer). Videos zoom like photos and play in a loop when the loop
  button (`L`) is on. The browser's back button and back gesture close the
  viewer, dialogs, menus, the filter panel and the selection, one at a time.
- **Videos:** animated previews made from short snippets of each video, and
  on-the-fly H.264 for browsers that cannot play HEVC.
- **Descriptions (optional):** an AI model (mittwald AI hosting, vLLM,
  Ollama) describes every photo in German and English and adds tags, so the
  search finds "Hund im Schnee" or "birthday cake".
- **People:** YuNet detection and SFace recognition, clustered into groups. Give
  groups names; equal names merge them. "Nicht diese Person" removes a single
  face from a group. A person is in a picture once: of two faces in one photo
  that look like the same person the more alike one gets that person, the
  other the next best one, unless both are very alike (a collage,
  `faces.same_photo_threshold`). Faces named by hand always keep their name.
  On a person's page, select the portrait to pick another of their faces
  or switch back to automatic selection. This changes the shared portrait
  without changing any face labels.
  The thresholds are under *Einstellungen → Gesichter → Feinabstimmung*. A
  face that was not found can be framed by hand: with the
  face boxes shown, a long press (right click) on the photo opens a menu with
  *Gesicht hinzufügen*; the frame can be moved and resized (− and +, the mouse
  wheel or the keys) before it gets a name. While naming a face (one framed by
  hand or one that was found), the named people it looks like come first in
  the list, marked *Sehr ähnlich*, *Ähnlich* or *Vielleicht* (likeness to the
  person's centroid or to their three most alike faces, measured against
  `faces.named_threshold`); the others follow in the chosen order. A framed
  face is looked at by the face service for this right away, and keeps what
  it found when it is saved.
  Faces can be approved: one by one (*Bestätigen* in a face's menu in the
  details or in its name sheet, or the round tick of a named face beside its
  name on the picture and on its picture in the details) or all faces of a photo at once (*Bestätigen* next to
  *Personen*, also for a photo without faces, or *Alle bestätigen* on the
  picture while its faces are shown; approving the last face not approved
  approves the photo as a whole too). Faces framed by hand and faces
  with a name, hidden or "no face" count as approved already ("not this
  person" does not: who it is stays open). Two jobs below the quick rounds of the people page's lightning button (admins, under *Gesichter*) run in the background over
  what is not approved:
  *Neu zuordnen* matches the name of every face not approved anew,
  against the approved faces of each person only, without looking for faces:
  a face clearly like a named person goes to that person, the others are
  grouped by likeness. *Neu suchen* looks for the faces of all
  photos not approved again, extra faces too (on request also photos whose
  faces are all approved one by one, for faces missed): approved faces stay
  as they are, the others are replaced by what is found now, faces found anew
  are added and named by grouping, and a face not found again is put aside
  as no face. Videos are left out.
  A face found twice in one picture (both searches, or a search and a box
  drawn by hand) is put aside as no face when the faces are grouped: boxes
  mostly inside each other at a similar size, or partly overlapping and
  clearly alike (faces close to each other stay). The one named, approved
  or drawn by hand stays; the change shows in the history and can be undone.
  A person's page filters their photos by approval (*Alle*, *Bestätigt*,
  *Offen*: a face of theirs in the photo is not approved).
  Its menu matches the names of the open ones anew (*Offene neu zuordnen*,
  right away, for everybody with an account).
  *Unbekannt* (a face's menu and name sheet) says a face is none of the
  people named now: it is matched to none of them, and names given later
  are not meant. In *Schnell benennen* it goes to the whole group like a
  name, which is then not asked about again.
  With the face service away, naming, marking a face by hand (also on a
  video stopped at its end) and "no face" still work; the features follow
  in the background. Only the name suggestions are missing: the name sheet
  says so and asks again with *Erneut versuchen*, as does a failed save.
  *Schnell benennen* and *Schnell bestätigen* (behind the lightning button,
  see Quick rounds) are quick rounds of a handful of faces, each zoomed to the face (two fingers, the
  mouse wheel or a double click zoom further; the (+) button then puts it back), chosen for the most
  gain per answer. Naming shows one typical, clear face of each of the
  largest groups without a name; the name goes to that face and, not
  approved, to the rest of its group; with fewer groups than the round is
  long, clear faces alike no other fill it. Approving shows faces with a name that
  are not approved where the recognition is least sure (close to
  `named_threshold`, or another person about as alike), weighed by how many
  similar faces each stands for, people with few approved faces first (they
  are recognised far worse), spread over people and photos. The buttons are
  the name it has (yes), the other person it looks most like (no, that one),
  *Jemand anders …* (no, then the right name) and skip; *Kein Gesicht* and
  *Unbekannt* are in both rounds (naming also has *Ausblenden*); keys J/A/N/S, a
  swipe on a phone, Z to go back. The date and place are on the
  picture; the magnifier (key V) shows the whole photo instead of the face.
  Admins have a turn button next to the back button (key R): it rotates the
  photo clockwise for good (like the viewer, also in *Änderungen*) and turns
  the existing face boxes with it. The round continues without waiting
  for a second face search. The faces job can refine them later.
  A name just given is offered to choose at once, here and in the name
  sheet, also while the grouping that makes a person of it is still behind. Afterwards *Neu zuordnen* matches
  the other faces against the answers.
  To choose which faces to review, open *Alle anzeigen und filtern* under
  *Schnellrunden* or tap either face card in *Aufräumen*. Filter by person
  or unnamed group, detector confidence (*Erkennung*) and similarity
  (*Ähnlichkeit*). Similarity compares a face with approved examples of the
  proposed person or, for unnamed groups, with the group centre. It measures
  resemblance. Both scores use percentages in the filters, lists and wizards.
  A dash means no comparable score is available. *Schritt für Schritt* goes
  through the entire selection. Tap a face to start there and wrap around.
  *Weitere Runde* in a quick review stays within the selection and shows
  up to twelve questions at a time.
  Apply a filter to enable *Alle bestätigen* or *Alle benennen*. The first
  confirms each proposed name. The second gives every selected face the
  same name and suggests it to the other faces of each unnamed group.
  Check the selection in the confirmation dialog. The history lets you
  undo the entire edit at once.
  A named person's page also has a *Spitzname* (nickname) and an *Art*:
  männlich, weiblich, Hund, Katze, Pferd, Vogel or another animal. With
  image descriptions on, the description model guesses the *Art* from the
  name and a few faces ("vermutet") until somebody sets it; both go to the
  descriptions of their photos (see Image descriptions).
- **Quick rounds:** the lightning button on the photos and people pages
  opens a menu of every quick round this account may do; the page
  *Schnellrunden* in the sidebar lists them too, with how many are open.
  The numbers count open questions across all rounds. Naming a group of
  eight photos takes one answer and counts once. Clear ungrouped faces
  each count separately. Approval counts each face that needs its own
  answer. Duplicate review counts one question per group. Skipping leaves
  the question open. Each round offers up to a dozen decisions.
- **Backup:** copies photos, cache and settings to a folder (a USB disk or a
  share) in the background. It only adds and updates; nothing in the backup is
  ever deleted.
- **Accounts:** viewing works without an account (optional). With an account,
  people keep their own favorites and name faces. Anybody can register; an
  admin approves new accounts or creates them. Admins also manage the
  settings and the photos.
- **Duplicates:** finds identical files, the same picture in other copies
  (smaller, recompressed, turned, another format, WhatsApp) and series of
  nearly the same shot, and suggests the best copy. Admins compare side by
  side and clean up with one tap; what the copies knew moves to the one that
  stays.
- **Cleanup (admins):** *Aufräumen* in the sidebar gathers duplicates,
  photos turned the wrong way, very small pictures (likely thumbnails),
  documents among the photos, and approximate places and dates to confirm,
  each with its page, a step by step view and a quick round.
- **Notes and the trash:** people with an account leave notes on photos (for
  everybody, searchable) and delete photos into the trash, from where they
  bring them back.
- German and English (the browser's language, switchable in the sidebar); the
  search syntax works in both (`ort:`/`place:`, `monat:juni`/`month:june`).
- On a touch screen a long press on a button that shows only a symbol says
  what it does.
- Light, dark or system theme. Pinch the grid to resize it, long press to
  select, download a selection as a ZIP.

## Install

Download the archive for your system from the
[releases](https://github.com/dgrieser/schuhkarton/releases): Linux (amd64,
arm64, armv7, e.g. a Raspberry Pi), macOS (Intel, Apple Silicon) or Windows
(amd64, arm64). It contains one binary.

On Linux there are also packages with a system service (see
[Running as a service](#running-as-a-service)):

| Format | Systems | Install |
|---|---|---|
| `.deb` | Debian, Ubuntu, Raspberry Pi OS | `sudo apt install ./schuhkarton_<version>_arm64.deb` |
| `.rpm` | Fedora, RHEL, openSUSE | `sudo dnf install ./schuhkarton-<version>-1.x86_64.rpm` |
| `.pkg.tar.zst` | Arch Linux | `sudo pacman -U schuhkarton-<version>-1-x86_64.pkg.tar.zst` |
| `.apk` | Alpine (OpenRC) | `apk add --allow-untrusted schuhkarton_<version>_x86_64.apk` |

The Linux binary is fully static: it runs on any glibc or musl system, older
ones like Raspberry Pi OS 11 (bullseye) included.

Or build it with Go 1.27 or newer: `make install` installs it into `~/bin`.

Optional tools, found on the `PATH`:

| Tool | For | Install |
|---|---|---|
| `exiftool` | capture date, GPS, camera, picture text | `apt install libimage-exiftool-perl`, `brew install exiftool` |
| `ffmpeg` | video thumbnails, previews, HEVC playback | `apt install ffmpeg`, `brew install ffmpeg` |

Without exiftool, dates come from file and folder names. HEIC and AVIF photos
are decoded by the binary itself; no extra tool is needed:

1. HEIC by a decoder in pure Go ([gen2brain/h265](https://github.com/gen2brain/h265)):
   a few seconds per photo, also on a Raspberry Pi with the 32-bit OS (a 24 MP
   iPhone photo in about 5 s).
2. Photos it cannot read go to `heif-dec` (libheif). The Linux release builds
   carry a static one (libheif 1.23 with libde265, built by `deploy/heif-dec`
   and unpacked into the cache folder); other builds use one installed
   (`libheif-examples`).
3. Last, libheif and libavif compiled to WebAssembly. On 32-bit ARM that is
   interpreted and takes about half an hour per photo, one at a time
   (`media.slow_decodes`); AVIF lands there unless an installed `heif-dec`
   can read AV1. Faces never wait for it: they use the large preview.

A decode is stopped after 5 minutes, on that slow path after 60.

## First start

```sh
schuhkarton                              # http://127.0.0.1:8088
schuhkarton -listen 0.0.0.0:8088         # reachable from the home network (e.g. on a NAS or a Pi)
```

On the first start Schuhkarton prints a one-time setup link (`/setup?token=…`).
The setup page walks through:

1. **Photos:** pick one or more folders. There is a folder browser and quick
   picks like *Pictures*, and every folder is checked and counted.
2. **Storage:** where the cache lives. If an **existing cache** turns up (for
   example from an older version or a backup), you can use it as it is or
   copy it in. Its thumbnails, faces, names and favorites are then there at
   once. Also choose preview options, the rescan interval and the time
   window for background work; this step shows whether exiftool and ffmpeg
   were found.
3. **Faces:** off (the default), or the face recognition container, with the
   `docker run` command to copy, a token and a connection test.
4. **Backup:** the folder, how often, and what to back up.
5. **Access:** this computer only or the whole home network, with an access
   key or without; whether people may look without an account and whether
   they may register; the title, the default theme and the colour of the logo.
6. **Admin:** the first admin account (name and password).
7. **Summary:** saves the settings, signs the admin in and opens the gallery.

Later, the same pages are available to admins under **Einstellungen** in the
sidebar, with a **Benutzer** page instead of the admin step. Saving there
restarts the gallery in place.

## Running as a service

The Linux packages install a systemd system service, a systemd user service
and the user `schuhkarton`. Nothing starts on its own.

**System service** (a Raspberry Pi, a home server): runs as the user
`schuhkarton` with its [data folder](#one-data-folder) in
`/var/lib/schuhkarton` (`config.yaml`, `users.json`, `cache/`).

```sh
sudo systemctl enable --now schuhkarton
journalctl -u schuhkarton                  # the setup link
```

- `/etc/default/schuhkarton` holds environment variables for the service. As
  shipped it sets `SCHUHKARTON_SERVER_LISTEN=0.0.0.0:8088`, so the setup link
  works from another computer in the home network. Settings given there are
  shown as fixed on the settings page. Change them in the file and run
  `sudo systemctl restart schuhkarton`.
- The photo folders must be readable by `schuhkarton`, and writable for admin
  edits, moves and the import folder (group membership or ACLs, e.g.
  `setfacl -R -m u:schuhkarton:rwX /srv/photos`, or `uid=`/`gid=` options for
  an SMB mount). Or run the service as your own user:

  ```sh
  sudo systemctl edit schuhkarton
  # [Service]
  # User=pi
  # Group=pi
  ```

  systemd then gives `/var/lib/schuhkarton` to that user.
- Command line tools with the same data:
  `sudo -u schuhkarton schuhkarton -home /var/lib/schuhkarton user list`.
- Photos on a network share: add the mount to `/etc/fstab` (with
  `_netdev`); the service starts after remote file systems. If a share is
  offline, the gallery keeps its photos (see [Data](#data)).
- Updates through the package restart a running service. Removing the
  package stops it; `/var/lib/schuhkarton` and the user stay.

**User service** (a desktop): runs with your own account and the usual
folders (`~/.config/schuhkarton`, `~/.cache/schuhkarton`).

```sh
systemctl --user enable --now schuhkarton
journalctl --user -u schuhkarton           # the setup link
loginctl enable-linger                     # optional: keep running while logged out
```

Variables for it, such as an API key, go into
`~/.config/schuhkarton/environment` (`KEY=value` lines).

**Alpine** uses an OpenRC service with the same files:
`rc-update add schuhkarton && rc-service schuhkarton start`; the log is
`/var/log/schuhkarton.log`; another user goes into `/etc/conf.d/schuhkarton`
as `command_user="pi:pi"`.

Without a package, the unit files are in the archives under
`deploy/systemd/` (`schuhkarton-user.service` is the user service).

## Accounts

| Who | May |
|---|---|
| Without an account | look at and download photos, when *Ohne Konto ansehen* (`access.anonymous`) is on |
| Account (`user`) | also set their own favorites and name people |
| Admin | also change settings, approve and manage accounts, rescan, back up, and edit photos |

Anybody can create an account on the sign-in page (`/login`) when
`access.register` is on; it stays pending until an admin approves it
(*Einstellungen → Benutzer*, where admins also create accounts, change roles,
lock accounts and set passwords). Everybody with an account changes their own
password in the sidebar.

The access key (`server.token`) only applies to viewers without an account;
signed-in people do not need it. Accounts live in `users.json` next to
`config.yaml` (argon2id password hashes, mode 0600); sessions last 90 days
from the last visit. Repeated wrong passwords from one address are slowed
down (behind a reverse proxy on the same machine, the address it passes on
in `X-Forwarded-For` counts).

Without an account and without an access key, the gallery only answers
under an address that is surely its own: an IP address, `localhost`, a name
without a dot or of a home network (`pi`, `raspberrypi.local`,
`nas.fritz.box`), the machine's own name, or the host of
`server.public_url`. Under any other name (say `fotos.example.org` when
`public_url` is not set) it asks to sign in, and the log says why. This
keeps other websites from reading the gallery through a visitor's browser
(DNS rebinding).

Updating from a version without accounts: the gallery keeps running as
before and prints a one-time link to create the first admin; the favorites
everybody shared so far become that admin's favorites. On the command line:

```sh
schuhkarton user add Anna admin   # asks for the password
schuhkarton user list
schuhkarton user approve Ben
schuhkarton user passwd Anna      # the way back in after a lost password
schuhkarton user role Ben admin | disable Ben | enable Ben | del Ben
```

Folders given on the command line skip the setup:

```sh
schuhkarton ~/Bilder Urlaub=/mnt/nas/Urlaub
schuhkarton index -previews /mnt/nas/Bilder   # build the whole cache once, then exit
```

## Photos, videos and documents

Files below folders named in `library.documents` (Dokumente, Documents,
Scans, Belege) are documents. Galleries show photos and videos; three
switches above every gallery add documents or hide photos or videos, in any
mix, remembered per device. A search that hits hidden documents says so and
offers to show them; `typ:dokument` (`type:document`), `kategorie:` and
`album:Dokumente` always include them. *Alben* shows everything.

*Dokumente* (after *Personen* in the menu) shows only the documents. In
the viewer, admins file a photo as a document with *Als Dokument ablegen*:
it moves into the first documents folder, below the folder it was in, as
*Aufräumen → Dokumente* does. *Neu nach Dokumenten suchen* on the
*Dokumente* page has the picture check look at every photo it checked
before once more (one AI request per photo, in its time window); what it
finds shows under *Aufräumen → Dokumente*. `cleanup.doc_sure` sets how sure
the check must be (0.7 by default).

## Duplicates (admins)

Schuhkarton compares the thumbnails in the background (a few milliseconds
per photo, no container needed): several perceptual hashes for every turn
and mirror image, plus colours and aspect ratio. *Aufräumen → Duplikate*
shows what it found:

- **Identisch:** the same file, byte for byte.
- **Gleich:** the same picture as another copy: smaller, saved again,
  turned or mirrored, in another format, without metadata (WhatsApp).
- **Ähnlich:** a series: nearly the same shot within a few minutes. Two
  photos with camera times seconds apart are never "gleich".

Each group suggests the best copy and says why (resolution, original
format, camera date, position, Live Photo, favorites, named people …).
Compare the copies side by side (differences highlighted), pick what stays,
apply. On a desktop: ←/→ groups, 1–9 pick, Enter apply, I "Keine
Duplikate". Tap a picture for the full screen view: one copy at a time, as
big as it goes; a tap (Space) shows the next copy in the same place, so
differences jump out. The badge at the bottom right says what happens to
the copy: kept alone, kept or deleted. A tap (K) keeps a deleted copy too,
turns a kept one into the only one kept (the others back after delete and
keep again) and deletes the one kept alone;
deleting every copy of a group is allowed. The top line shows resolution,
format, size and whether it has a location; the corner button opens it in
the viewer (to rotate it, say; a turned copy stays in its group). Deciding
there goes on to the next group in full screen; closing it returns to the
comparison of the group it was on. *Schnell prüfen* goes through up to 12
groups that way (another round takes the next ones, the groups put off
come last): "Keine Duplikate", "Später" or delete, and the next group
is there at once; the files move in the background, a failed group comes
back. The back arrow at the top left (← or Z) undoes the last decision and
shows its group again: deleted copies come back out of the trash, "Keine
Duplikate" is forgotten. *Alle Vorschläge übernehmen* cleans up every
identical and same group at once. The copies that go land in the trash
(undo there); favorites of every account, names of faces, place, individual virtual place assignments,
category, text, position, a camera date, notes and the AI description move to the
copy that stays. "Keine Duplikate" remembers that photos only look alike,
and so does keeping several copies of a group while deleting others: those
never land in one group again, not even through a third photo like both.

`dupes.sensitivity` (strict, normal, loose) trades sure matches for more
matches; `dupes.mode: off` switches the search off. Photos of the same scene
with a different framing are beyond perceptual hashes.

## Cleanup (admins)

*Aufräumen* in the sidebar shows what probably should not stay as it is,
with a tab for each kind: *Duplikate* (above), *Ausrichtung*, *Kleine
Bilder*, *Dokumente*, *Ungefähre Orte* and *Ungefähre Daten*. Each page lists the photos found; a tap opens one
in a full screen view, *Schritt für Schritt* goes through all of them and
*Schnell prüfen* through a dozen (another round takes the next ones, the
ones put off with *Später* come last). The next photo shows at once, the
change runs in the background; ← (or the arrow at the top left) goes back
and undoes the last decision. What is left as it is (*So lassen*,
*Behalten*, *Kein Dokument*) is remembered and not listed again.

On *Ungefähre Daten* and *Ungefähre Orte*, filter by suggestion source,
year, file or folder. For dates, you can also filter by the source of the
date kept on rejection, such as the folder name. For places, select a town
to include both suggestions and alternatives. Opening a thumbnail, starting
a review and continuing with another quick round all use the filtered list.

- **Ausrichtung:** photos that are likely turned the wrong way. With image
  descriptions on, a background job (the picture check, in the window of
  the descriptions) shows the description model every photo without a
  clear face found (a face found means it is upright) as four small copies,
  turned 0°, 90°, 180° and 270°, and asks which one is upright. A turn it
  suggests gets a second look: the photo as it is beside it turned that
  way, and only when the turned one is surely upright is it listed (photos
  taken from above, food on a table, people lying down, have no up and
  stay as they are). Checks made before this second look get it on the
  next pass; documents found before the model was asked how sure it is
  are checked again too. The page
  shows the photo turned as suggested, marked *gedreht*; a tap on the photo
  shows it as it is (*unverändert*) and back. 90° left, 180° and 90° right
  (keys L, U, R) pick another turn; pressed again, the photo shows as it is.
  The main button does what the photo shows: *Drehen* (Enter) turns it,
  shown as it is it reads *So lassen* and keeps it (also K).
- **Kleine Bilder:** photos narrower than `cleanup.small_width` and lower
  than `cleanup.small_height` pixels (500 × 500 by default), mostly
  thumbnails another program left: *Löschen* (into the trash) or
  *Behalten*. Their size is known from the index; no job needed.
- **Dokumente:** documents among the photos (outside the documents
  folders): the picture check asks the model whether a photo is a document
  (a letter, receipt, form, ticket …) and how sure it is; fairly sure
  answers count (`cleanup.doc_sure`, 0.7 by default). Without an answer of the check, the tags of its
  description count when they name a kind of paper more than "paper" or
  "page" along with a second kind or some recognized text (80 characters),
  and much recognized text (300 characters) counts alone. A photo with faces is a
  photo. *Dokument* moves it into the
  first documents folder, below the folder it was in
  (`2020/05 Mai/x.jpg` → `Dokumente/2020/05 Mai/x.jpg`); filing rules that
  file after edits (`rules.auto`) then take it where documents belong.
  The bin button (Del) puts it into the trash.
- **Ungefähre Orte:** files with neither a place nor a position that the
  photos of the same time give a place (see [Place names](#place-names-optional)):
  *Übernehmen* (Enter) sets it (an edit, only while the file still has no
  place), *Ohne Ort lassen* (K) leaves it without and takes it out of
  *Orte aus GPS* too. Also files that came in by the import folder whose
  place is only the name of their folder (not metadata, not an edit, not
  what their position says): *Stimmt* (Enter) confirms it; when the
  position, or the positions of the photos of the same time, give another
  place, a button with that place (A) takes it instead. *Ort ändern* lets
  you type a city or full address as the visible place name, tap the map
  or enter coordinates. Text alone does not move the pin. The optional
  lookup searches towns offline or addresses in online mode. Both review
  modes offer your recent choices on this browser. In *Ort ändern*, a
  virtual place comes before a town with the same name. Picking the
  virtual place sets the name and leaves the coordinates alone.
- **Ungefähre Daten:** review and edit the date and time estimated from
  surrounding numbered photos (see [Data](#data)). *Speichern* (Enter)
  saves the displayed values as a manual edit. *Verwerfen* (K) discards
  the suggestion and uses the fallback shown with its source. *Später*
  leaves the decision open.

  The list also compares cached image fingerprints, scene tags and
  confirmed faces with photos dated by capture metadata or a manual edit.
  A filename can date an export or collage, so it only suggests a date for
  that file itself. Two numbered photos from the same camera up to 100
  numbers away on either side can suggest a day if they agree. File
  modification times never influence these comparisons. Both review modes
  and the single-photo editor offer the file modification date and time
  as a fallback. Selecting it fills both fields for review before saving.

  **Vorschläge prüfen** opens the same checks as **Bearbeiten → Datum
  prüfen** on a single photo. Admins can check a photographed print even
  if the camera date is valid, the date was edited or a suggestion was
  dismissed. Tap a thumbnail to open its photo in a new tab.
  The manual comparison looks across folders for close copies. Both
  modes estimate a year from the closest confirmed faces of the same person.
  It considers up to five distinct days and requires at least three days
  and 80% agreement. Conflicting votes from different people suppress
  the year suggestion.

  When no year wins the vote, the editor can suggest a rough year from
  changes in the same person's appearance. This runs locally on cached
  SFace and AuraFace data. It requires confirmed faces on at least 40
  distinct camera-dated days across six or more years. It uses one face
  per day and up to 400 days. The target photo and manually edited dates
  are excluded from training. The estimate must improve on the median
  year when tested on withheld years. The displayed margin uses the
  80th percentile of those errors, with a minimum of three years. Larger
  errors are possible. Estimates with a margin over six years or conflicting
  predictions more than three years apart are omitted. Selecting a year
  updates the draft only. Review the month, day and time before saving.

  With AI enabled, the next date estimation window checks pending photo
  suggestions, including those with an existing stamp reading. The worker
  sends a preview and, when available, a matching scene as a reference
  to the configured vision service. It checks for a
  printed or handwritten capture date, compares the occasion and estimates
  a six-hour period from the scene. The picker offers the midpoint of
  that period as an editable starting time. These alternatives leave the
  primary suggestion intact. Completed checks are reused until the photo,
  reference, model or check version changes. Dismissed and manually dated
  photos stay out of automatic review. **Bild prüfen (KI)** repeats the
  check on demand, including stamp strips and, within the configured
  photo scope, full-image OCR. It leaves stored descriptions and OCR
  results alone.

  Selecting a year keeps the month, day and time where possible. An
  estimated time of day changes only the clock. **Übernehmen** copies
  the draft into the editor. Check the whole timestamp before pressing
  **Speichern**, which stores it as a complete date and time.

  The same review also offers dates from yellow or orange camera stamps
  when capture metadata is missing or suspect. The background check screens
  cached thumbnails, then crops candidate regions from the cached preview
  when available. With AI enabled, the configured vision model reads the
  strips in both directions. When OCR is enabled on the same service and
  its window is open, it also reads the selected strip. This includes
  document-only OCR setups and leaves full-photo OCR settings unchanged.
  The review prefers day/month/year for ambiguous dates, checks calendar
  bounds and shows conflicting readings. Correct the fields before confirming.
  For suggestions without a time, the picker first looks for a clock on
  the same day, then an estimated time of day. The local file modification
  time and finally noon are editable fallbacks.

## Events in Memories

*Erinnerungen* groups at least three photos or videos by time, place, faces
and shared words from descriptions, notes, OCR and transcripts. It compares
nearby shots on both sides of a break, discounts words common throughout
the gallery and checks GPS when available. A date-only filename does not
count as a precise time. Some photos may stay outside automatic events.

Analysis runs in the background. Several matching German tags can give an
event a local title before the AI window opens. Later imports can join
an existing event. With AI
enabled, the configured model receives a sample of capture times, places
and descriptions to suggest a German title and refine event boundaries.
These calls run during the AI window and can consume provider tokens.

Open an event and select *Ereignis bearbeiten* to rename it, change the
selection or add photos and videos. Edits are shared. Deleting the event
removes its grouping and leaves the underlying files alone.

## Background work in detail (admins)

The background work panel in the sidebar links to *Details und Fehler*
(`#/hintergrund`): every job (descriptions, text and speech recognition,
the picture check, writing into the files) with its progress, why it
stopped or waits, and the files it failed on, with the reason, when, and
when it is tried again by itself. *Erneut versuchen* tries one file on the
next pass (descriptions and recognition at once, also outside the time
window), *Alle erneut versuchen* every failed one. Files the network share hangs on are listed below and tried
again one by one.

## Notes and the trash

Everybody with an account can write notes on a photo or video (in the
details: who, what, where). Everybody who can see the photo reads them; the
search finds them in plain words, with `notiz:` / `note:` and with
`typ:notiz` / `type:note`. Authors change and delete their own notes,
admins any.

Every account deletes photos (the bin in the viewer, key **Del**, or the
selection) into the trash. *Papierkorb* in the sidebar shows what the account
deleted (admins: everything) and brings it back. Emptying the trash, or
removing entries from it, only hides them from that account's trash: files
are deleted for good only `library.trash_days` days after they were deleted
(30 by default), for everybody alike. Until then an admin can still bring
them back under *Änderungen*.

## Editing (admins)

Admins see extra buttons in the viewer (also keys **E** edit, **R** rotate,
**Del** delete) and in the selection bar:

- **Edit:** date and time, place, position on the map, category and the
  picture text. For a selection: set the same values, or shift the date (a
  camera with a wrong clock). Changed fields are marked.
- **Rotate** photos by 90°.
- **Zuschneiden** (crop, the viewer's edit menu): only a part of a photo is
  shown, chosen on the whole photo with free or fixed ratios (original,
  1:1, 4:3, 3:2, 16:9, upright or across). The file stays whole: the
  crop is kept in the cache (`edits.json`) and, with `library.write_files`,
  written into the file's XMP as Camera Raw crop (`XMP-crs:CropLeft` …,
  which Lightroom and others show). Thumbnails, the viewer, face search,
  descriptions and printing see the part; *Original herunterladen* gives
  the whole file. Faces the crop cuts away stay (hidden) and come back with
  a larger crop, which also looks for faces in what it shows again; a
  rotation turns the crop along; a cropped Live Photo shows as a still;
  *Ganzes Foto* or undo in *Änderungen* takes it back.
- **Move** to any folder of the library, or a new one. Live Photos move with
  their video; names that are taken get " (2)".
- **Delete** moves files to the trash (`<folder>/.schuhkarton-papierkorb/`),
  with undo — like every account (see *Notes and the trash*).
- **Änderungen** (sidebar) lists every change of the last `library.trash_days`
  days, newest first: edits, rotations, deletions, moves (also by the filing
  rules), face names, notes, favorites, emptied trashes and requests to describe or
  recognize again — by whom, or by Schuhkarton itself. Each can be undone
  while its old state is still there: a deletion comes back from the trash,
  a rotation turns back, a move goes back to the old folder. Nothing is
  copied for this; only the values before are kept (`history.jsonl` in the
  cache). Older changes are forgotten and cannot be undone.

With `library.write_files` on (the default), edits are also written into the
files with exiftool (dates, GPS, `XMP-dc:Description`, `XMP-photoshop:City`
and `Category`; rotation as EXIF orientation for JPEG and TIFF). Off, they
stay in the cache (`edits.json`) only. Formats exiftool cannot rotate (HEIC,
PNG, …) keep the rotation in the cache either way. Favorites, names of
people and cached previews follow moved and edited files.

Deleting, restoring, moving, rotating, editing and resolving duplicates show
on the page at once and run in a queue behind it. When there is a scheduled
metadata window, a standalone JPEG or TIFF turns in the gallery first.
The target orientation stays in `edits.json` until the worker can write
it to the original during that window. Undoing the turn before then
cancels the write. Downloads still contain the original until write-back.
Live Photos keep their paired photo and video edits together in the
interactive queue. The queue is kept in `ops.jsonl` in the cache: work that
was not done when Schuhkarton stopped, crashed or was killed goes on at the
next start, once the folders are read, without doing anything twice. Work
asked for before a move (also one by the filing rules) follows the files to
their new place. Describing or recognizing again by hand does not wait for
the background window either, and survives a restart too (`urgent.json`), as
does filing by the rules (`rules-pending.json`).

A library folder that cannot be read when the folders are scanned (a
network share that is down, an empty mount point) keeps what it had, and so
do subfolders that cannot be read; the sidebar says which folder is not
reachable. An empty library folder counts as emptied on purpose only when it
is the same directory it was while it had files (device and inode, on Windows
volume and file index, noted in `roots.json` in the cache) or when most of its
files from before are there again (a remount); otherwise it is a mount point
with nothing mounted and keeps its files. The same holds for shares mounted
below a library folder, once Schuhkarton has seen them mounted.

## Filing rules (admins)

Schuhkarton does not impose a folder layout: without rules nothing moves.
*Ablage* in the sidebar sets rules for where files should live, from their
metadata. Each rule has a condition in the search syntax (`typ:dokument`,
`ort:Berlin`, empty for every file) and a folder template; every file follows
the first rule that matches, files no rule matches stay where they are.

```
Dokumente/{jahr}/{datum:MM MMMM} {kategorie}     → Dokumente/2023/03 März Rechnung
{jahr}/{datum:MM MMMM} {ort|Kamera}              → 2019/06 Juni Lübbecke
```

- Fields: `jahr`, `monat`, `datum`, `ort`, `kategorie`, `kamera`, `typ`,
  `schlagwort`, `person`; the English names `year`, `month`, `date`, `place`,
  `category`, `camera`, `kind`, `keyword` work as well.
- `{datum:…}` formats the capture date with Unicode (CLDR/ICU) date symbols:
  `yyyy` 2025, `yy` 25, `MM` 07, `M` 7, `MMMM` Juli, `MMM` Jul, `dd` 05,
  `EEEE` Samstag, `QQQ` Q3, `ww` ISO week; text in single quotes stays as it is.
  Month and weekday names come in the language set for the rules (de, en, fr,
  es, it, nl, da, sv, pl, pt).
- `{field|text}` uses the text when the value is missing. Values never create
  folders of their own (`/` becomes `-`), folder names lose leading and
  trailing dots and spaces.

The page shows live, for every rule, how many files it decides, how many
would move and a few resulting paths. *Wie bisher* fills in the two rules
above, which describe the layout the library was built with. *Jetzt
einsortieren* moves everything into place in the background (progress in the
sidebar); with `auto` on, a file moves as soon as an admin changes its date,
place or category, several files at once in the background. Live Photo videos
move with their photo, emptied folders are removed, and a place, date or
category that so far came only from a folder name is kept as an edit.
Documents are told by their folder, so a rule never moves a document out of
a documents folder or a photo into one, nor a file into a folder the scan
skips (`library.exclude`); such files stay and the preview says how many. Saving
other rules during a run stops it after the current batch; the new rules
apply with the next run.

### Import folder

`library.import.dir` (*Einstellungen → Ordner → Import-Ordner*) names a folder
that empties itself into the library: photos and videos put there, in
subfolders too, move in on their own once they are completely written (same
size twice, a few seconds old; `.part`, `.crdownload` and the like wait). They
land below the library folder chosen with `library.import.folder` (default:
the first) with their subfolders, and the filing rules then put them in place
(also with `auto` off). Without rules they stay there. Names that are taken
get " (2)", Live Photo pairs and `.xmp`/`.aae` sidecars stay together (also
when one half comes later, up to a year, as long as the first one is still in
the library), emptied
subfolders are removed, and files that are no photos or videos stay in the
import folder. The import folder must not lie inside a library folder.

Files equal to one already in the library or in the trash (same size and
SHA-256: the same card copied again, a folder imported twice) are not
imported: they go into the trash of the library folder imports go to, with
their sidecars. The trash shows them with the reason, the path of the equal
file; restored, they go into the library where the import would have put
them (and the filing rules then move them). With
`library.import.duplicates: delete` (*Einstellungen → Ordner → Schon
vorhandene Dateien*) they are deleted instead. Of equal files put in at once,
one is imported and the others are copies of it. A Live Photo whose photo is
a copy but whose video is not is imported whole, also when the video comes
later (the photo comes back out of the trash for it). An imported video that
is equal to another file of the library is not re-encoded while both are
there, so the duplicates page still shows them as equal.

Schuhkarton keeps the day each file came into the library, through the
import folder or found new by a scan (a file moved outside Schuhkarton keeps
its day). The filter panel lists the latest import days under *Importiert*,
and the search takes `importiert:` (`imported:`): a day (`2026-12-06`,
`6.12.2026`), a month (`2026-12`) or a year, `heute`/`today`,
`gestern`/`yesterday`, `woche`/`week` (the last 7 days), `monat`/`month`
(the last 30 days) and `letzter`/`latest` (the day of the newest import).
Files that were there before this was recorded have no import day.

With [place names](#place-names-optional) on, imported files without a place
(no place folder, no `XMP-photoshop:City`) get the place of their GPS position
before they are filed: an edit like one by hand, in the history and undoable.
Files without a position (a camera without GPS) get the place of the photos
taken at the same time instead (see below).
Online, the service is asked only inside the background windows of *Ortsnamen*;
outside them only spots it answered before count.

## Virtual places

In *Aufräumen → Virtuelle Orte*, open a place or create one. Any named
place on a photo or video without GPS appears automatically. This includes
imports, place folders, metadata and manual edits. With no other place,
a filename tag like `20241024_Ort=Fanø.jpg` or `City=Nordby.jpg` also
works for grouping. Select known
places, add GPS circles by picking a center and radius in km for each,
or combine both. For example, add Rindby and Nordby to Fanø. The group
includes photos and videos with a matching place name or a matching GPS
lookup, plus those inside the circle. Each item counts once. Names match
across the library, so use a circle for a specific area. Groups never
expand through other groups.

Use *Anzeigen* to see the result, or find the group under *Orte* and
in search with `ort:Fanø`. A single photo can also be added under
*Bearbeiten → Datum, Ort, Text … → In virtuellen Ort aufnehmen …*. Remove
that assignment with the × beside its name.

Open a virtual place and choose *Umbenennen* to give it a new name. To
combine places, choose *Zusammenführen*, select at least two places, pick
the name to keep and confirm. Merging keeps every GPS circle, source and
individual assignment. A merge cannot be undone. Former names become
aliases, so links and future imports still reach the surviving place.
*Zurücksetzen* clears extra sources and GPS circles. Aliases, same-name
matches and individual assignments remain. Grouping leaves files,
coordinates and filing rules alone.

## Place names (optional)

`geo.mode` (*Einstellungen → Orte*) names the places of photos with a GPS
position and finds positions for place names:

- `offline`: the GeoNames list of places with at least 1000 inhabitants
  (`cities1000.zip`, about 10 MB, data by GeoNames under CC BY 4.0). It is
  downloaded once into the cache folder, with the button on the settings page
  or `schuhkarton geo download`, and nothing is sent anywhere (it takes about
  50 MB of memory while Schuhkarton runs). A position gets
  the nearest place within 25 km.
- `online`: a Nominatim service (`geo.url`, the public one of OpenStreetMap
  or an own one). More precise, parts of towns and addresses too. Positions
  are sent there, once per spot of about 100 m (the answers stay in
  `geo-*.json`, one file per service and language). The public service allows one request per second, so the
  first pass over many photos takes hours; it runs in the background windows
  of *Ortsnamen* (`geo`).

`geo.level` is `town` (city, town or village) or `district` (parts of towns
too). The place of a position:

- is searched along with the place (`ort:Hüllhorst` also finds the photos
  taken there inside a folder named after the next town);
- shows in the details as *Ort laut GPS* when it differs;
- becomes the place of imported files without one (see
  [Import folder](#import-folder));
- can be taken over for files already there under *Aufräumen → Orte aus GPS*:
  the files are grouped by their place now and the one of their position,
  those without a place first. A group is taken over as a whole or with some
  photos left out; that is an edit (history, undo), and the filing rules
  move the files when they file after edits. Nothing changes on its own.

Files with neither a place nor a position get, approximately, the place of
the photo taken closest in time: one of the same camera up to 3 hours before
or after, one of another camera (somebody else's phone) up to 1 hour. Both
times have to be exact (camera, edit or a name with a time), and documents
are left out. *Orte aus GPS* lists these in their own section and
*Aufräumen → Ungefähre Orte* one by one, and imported files get such a place
when they have no position.

In the edit dialog a search above the map finds a place (online also an
address, asked on Enter: the public service allows no search while typing): picking it sets the position, and the place when it is empty.
Tapping the map offers the place name of that spot.

## Image descriptions (optional)

An AI model can describe every photo: one or two sentences and 8–20 tags,
in German and English (for example "Ein Hund spielt im Schnee" with *hund,
schnee, winter* and *dog, snow, winter*). The search then also finds words
that appear in no folder name or metadata, in both languages; the tags show
under *Beschreibung* in the details and are suggested while typing. `ki:` or
`ai:` searches only there (`ki:geburtstag`).

It is off by default, because every photo is sent, downscaled to 1024 px,
to the chosen service. *Einstellungen → KI* sets it up:

- **mittwald AI hosting** (OpenAI-compatible, hosted in Germany) with an API
  key and a model that understands images, e.g. `Qwen3.8-27B-NVFP4`.
- **Own service**: any OpenAI-compatible API, e.g. vLLM
  (`http://host:8000/v1`) or Ollama (`http://host:11434/v1`), with a
  vision model; no key needed.

The key can be entered, or given as `$MITTWALD_LLM_API_KEY` (any variable
name): then only the name is stored and the key stays in the environment.
*Modelle laden* lists the models of the service, and *Verbindung testen* lets
the model describe a small drawn picture (no photo).

Descriptions are made in the background after the thumbnails, newest photos
first, a few at a time (`ai.workers`). The sidebar shows the progress with
the speed over the last hour and the time left (in the narrow sidebar a ring,
details on hover); *Einstellungen → KI* shows the same with failures and
tokens used. They live in `ai.json` in the cache and follow moved and edited
photos. A wrong key or model stops the job with a message in the sidebar. A
busy service (rate limit, HTTP 429 or 5xx) pauses it for a minute, then up
to 30 minutes, and the sidebar says until when. Admins can have single photos
or a selection described again.

The model gets what Schuhkarton knows about a photo with it: the people
recognized in it, where they are (in words like "top left" and in pixels of
the picture sent), the notes written about it and the text recognized in
it. A person goes as their nickname where there is one, with their gender
or animal: "Heinz Meier", "Heinz Meier (männlich)", "Heinzi (männlich)"
(and that Heinzi is Heinz Meier); the model uses the gender for grammar
only and names nobody it was not told about. A description does not wait
for any of that: it is made from the picture alone first and made again
when the people (a face named, approved as somebody else, or said to be
unknown), the notes, the recognized text or a nickname change; approving a
face as the person it was already shown as changes nothing. These changes
are gathered: the descriptions (and the writing into the files) look for
work once nothing changed for two minutes (at most fifteen while changes
keep coming), and then in the background window, so a round of naming
faces makes one pass, not one per name. When making it
again fails, the old description stays and it is tried again after
`ai.retry_failed`. After updating, descriptions of photos with named
people, notes or recognized text are made again once, in the background
window.

*Eigene Anweisungen* (`ai.instructions`) go with every description request:
special tags ("photos of the lake house get the tag seehaus"), what certain
notes mean, what places are called. They apply to descriptions made from
then on.

**Videos** are described from what happens in them, not from one frame.
ffmpeg makes a small silent clip for the model: H.264, at most 480 px on the
long edge and 32 frames, two per second for short videos and spread over the
whole length of longer ones (key frames only, which is fast). It goes to the
service as a `video_url` together with the words spoken in the video, so a
video waits for speech recognition when that is on. With
`Qwen3.8-27B-NVFP4` at mittwald a video takes about 2,500–3,000 tokens and
2–3 seconds (a photo about 1,100). Services that take no videos (the answer
names "video") get 8 frames of the clip as pictures instead, which is
remembered until the settings change. Without ffmpeg, or when the clip
cannot be made, the preview frame is described (the clip is tried again
after a week). Video descriptions made
from one frame by older versions are made again from the clip.

### Text recognition (OCR)

The same service can read the text in pictures: letters, recipes, notes,
receipts, signs, handwriting too. *Einstellungen → KI → Text erkennen*
switches it on for **documents only** (pictures in documents folders) or
**all photos**; it also works with descriptions off. The default model is
`GLM-OCR` at mittwald AI hosting, which reads handwriting far better than
classic OCR (Tesseract, PaddleOCR). Any vision model of an own service works
too; models other than GLM-OCR get a plain "write down the text" prompt.

Photos are sent from the original file, at most 2048 px on the long edge.
The text lives in `ocr.json` in the cache, follows moved files, is found by
the search (`text:` searches only text in pictures) and shows under *Text
im Bild* in the details. A description in the file (`XMP-dc:Description`)
shows below it as *Text aus der Datei*. Admins can have a picture read again
(*Neu erkennen*). Progress, pauses and failures show like those of the
descriptions.

With descriptions on, their model (`ai.model`) also translates the text into
their languages (`ai.languages`): the details show it in the viewer's
language, marked *übersetzt*, with the original below, and the search finds
it in every language. Only the text is sent for that, no picture. Texts
recognized before are translated in the next pass; a text that only holds
numbers or names keeps the original. The translations live in `ocr.json` and
are not written into the files.

### Speech recognition

*Einstellungen → KI → Sprache erkennen* writes down what is said in videos
and Live Photos with a transcription model behind `/audio/transcriptions`.
The default is `whisper-large-v3-turbo` at mittwald AI hosting. For speech
recognition, ffmpeg extracts only the audio as 16 kHz mono PCM, up to 30
minutes per video. The service receives lossless WAV audio in requests of
up to three minutes (about 5.8 MB). Long recordings are split near quiet
points and the results are joined in order.

When a loud recording yields no text or unusually few words, a second
model listens (`ai.speech_fallback`, default `cohere-transcribe-03-2026`).
It replaces a nonempty answer only if it recovers substantially more
words. Each part uses its own original volume to avoid amplifying quiet
noise. Admins can use *Neu anhören* to revisit an existing transcript.
Under *Aufräumen → Spracherkennung*, filter recordings by person, place,
capture date, transcription date, model, word count, result or media type.
For example, set *Wörter bis* to 3 to find very short or empty transcripts.
Select recordings individually or select all matches across all pages.
Confirming the selection queues audio immediately, including outside scheduled
windows. Video descriptions may be regenerated. Existing transcripts can be
restored from history. The person picker on the speech, date and place cleanup
pages matches any selected person or a partial name.

Videos without audio and very quiet passages are skipped. The app filters
common invented phrases, noise annotations, repetitions and low-confidence
segments. The text lives in `speech.json` and appears under *Gesprochen* in
the details. Search for `typ:gesprochen` to find videos with speech.

```yaml
ai:
  url: https://llm.aihosting.mittwald.de/v1
  api_key_env: MITTWALD_LLM_API_KEY
  mode: "off"        # descriptions
  ocr: documents     # off | documents | all
  ocr_model: GLM-OCR
  ocr_workers: 2
  speech: "on"       # off | on
  speech_model: whisper-large-v3-turbo
  speech_fallback: cohere-transcribe-03-2026  # second try; empty: none
  speech_workers: 2
```

### Metadata in the files

With `library.write_metadata` on (the default; *Einstellungen → Bibliothek*),
Schuhkarton writes what it found out into the files' XMP metadata with
exiftool, so other programs see it and a lost cache does not lose it:

| What | Where |
|---|---|
| AI description | `XMP-iptcCore:AltTextAccessibility` (x-default in the first AI language, `de`, `en`) |
| AI keywords | `XMP-dc:Subject`, next to the keywords already there |
| People | `XMP-iptcExt:PersonInImage`, and named faces as MWG regions (`XMP-mwg-rs:RegionInfo`) |
| Recognized and spoken text, models, dates, what the model saw of a video | the `XMP-schuhkarton` namespace (`https://github.com/dgrieser/schuhkarton/ns/1.0/`) |

Files whose name does not fit their content, like a HEIC photo saved as
`IMG_1.jpeg`, keep their name: Schuhkarton recognizes the format by the
first bytes of the file (once for a library indexed by an older version)
and decodes, turns, prints and serves the file by what it is. exiftool
refuses to write such a file ("Not a valid JPEG (looks more like a MOV)"),
so it writes a copy with the right extension in the cache, whose content
then goes back into the file itself (name, links, owner and permissions
stay; a failed write puts the old content back).

Keywords, names and face regions from other programs stay; Schuhkarton
only replaces what it wrote itself (remembered in `XMP-schuhkarton:Tags`,
`People` and `Regions`). `XMP-dc:Description` is left to people. RAW files,
formats exiftool cannot write (BMP, …) and all videos get a sidecar beside
them (`IMG_1.ARW.xmp`, `IMG_2.MOV.xmp`), which moves with the file: writing
into a video would rewrite all of it, gigabytes over a network share. The file times stay (photos
without a date in their metadata are dated by them); the backup still sees
the change by the inode change time and copies the file again.

`XMP-schuhkarton:Sig` marks what was written; files whose mark matches are not
touched again. When the cache is new, a scan reads descriptions, texts and
the mark back from the files, so nothing is sent to the AI service twice and
nothing is written again. The exiftool definition of the namespace is
`exiftool.config` in the cache:

```sh
exiftool -config ~/.cache/schuhkarton/exiftool.config -XMP-schuhkarton:all IMG_1.jpg
```

## Face recognition container

The gallery stays one binary; face recognition (Python, OpenCV and the
YuNet/SFace models) comes as the `schuhkarton-faces` image for amd64 and arm64:

```sh
docker run -d --name schuhkarton-faces --restart unless-stopped -p 8089:8089 \
  -e SCHUHKARTON_WORKER_TOKEN=<token> ghcr.io/dgrieser/schuhkarton-faces:latest
```

or with [deploy/compose.yaml](deploy/compose.yaml). The container does not
start without a token: everybody who reaches its address could send it
pictures (`SCHUHKARTON_WORKER_TOKEN=off` runs it without one on purpose,
e.g. in a network of its own). Token and pictures travel as plain HTTP; across
networks you do not trust, put a reverse proxy with HTTPS in front. Then choose
*Einstellungen → Gesichter → Container* and enter `http://<host>:8089` and the
token. The gallery sends per photo the cheapest it has: the large preview when
it is in the cache, else the original as it is (JPEG, PNG, HEIC up to 25 MB;
the container decodes it much faster than a Raspberry Pi: there making a
1600 px JPEG took 4.5–14 s, sending the original 1.5–2 s), else a 1600 px JPEG
made here (RAW, other formats, photos turned by hand). It stores the faces,
embeddings and crops in its cache. Clustering into people
happens in the gallery. If the container is unreachable, the scan resumes when
it is back.

The image also brings a second recognition model, AuraFace-v1 (Apache-2.0,
~250 MB, run by onnxruntime in `worker.aura_workers` processes of its own,
1 by default), and RetinaFace mobilenet 0.25 (MIT) as a second face detector.
A main process takes up to about 500 MB of memory, one of the second model
about 500 MB: the worker reads the container's limits (cgroup) and starts no
more main processes than it has CPUs, and no more processes than fit into its
memory (the second model only when one main process fits beside it). With 4
vCPUs and 4 GB that is 4 main processes and 1 of the second model, about
2.8 GB; the gallery's `faces.workers` then best matches the 4.

`GET /v1/metrics` (with the token) shows, for debugging, the requests (count,
running, answers by status), how long the steps take (search, both
embeddings: p50/p95/max of the last 500), the faces answered, each pool's
processes (running, busy, starts, crashes, timeouts, memory each) and the
container's limits and use (memory now and at peak, kills for memory, CPU
throttling).
In the same request the container then:

- embeds every face with both models at the same time (SFace in the main
  processes, AuraFace in its own);
- runs a second, more generous search: YuNet down to 0.6 confirmed by
  RetinaFace at 0.9, or RetinaFace alone at 0.95. Its faces come back marked
  as extra.

The gallery then:

- keeps the extra faces aside and takes one in only when AuraFace finds it
  clearly like a named person (at least 0.40 for the three most alike faces,
  0.05 ahead of the next person) and SFace agrees;
- names faces by the mean of both models (AuraFace's likeness ×1.2, its scale
  runs lower), with a margin of 0.05 over the next person;
- embeds a box drawn by hand that no search finds with AuraFace;
- folds an unnamed group into a named person when both models find their
  centroids alike (0.50 and 0.45) and they share no picture.

SFace stays in the lead: it alone forms the unnamed groups. With an older
container, or without the models, everything works as before. Faces scanned
before are scanned again in the background window once the container has the
second model. Measurements are in
[docs/face-recognition-research.md](docs/face-recognition-research.md).

Each release tag pushes a new `:latest`. When the repository secret
`MITTWALD_WEBHOOK_URL` is set, the image workflow then calls that URL (a GET)
to have a hosted container pull the image again and restart, but only when
what the worker runs changed since the last successful call (the tag
`faces-deployed` marks it); running the workflow by hand on a tag calls it in
any case.

Signed-in accounts can hide a group of faces on its person page (*Ausblenden*).
A toast offers to undo it right away, and *Personen → Ausgeblendet* lists every
hidden group with a few of its faces and a *Wieder zeigen* button. Groups hidden
with this version come back exactly as they were, including their names; faces
hidden by older versions are grouped by similarity.

Without Docker, `schuhkarton worker` runs the same service wherever Python 3
with `opencv-python-headless`, `pillow` and `pillow-heif` is installed (the
models come from `schuhkarton models download`). In the gallery,
`faces.mode: local` uses such a Python on the same machine.

## Configuration

The setup page writes `config.yaml` to `$XDG_CONFIG_HOME/schuhkarton/` (macOS:
`~/Library/Application Support/schuhkarton/`, Windows: `%AppData%\schuhkarton\`).
`-config FILE` or `SCHUHKARTON_CONFIG` names another file.

**Separate process for the heavy work:** decoding a photo (HEIC and RAW
previews included), scaling it and writing the JPEGs runs in a short-lived
child process (`schuhkarton convert`), one per photo, as many at once as
there are CPUs. Its memory goes back to the system when it ends, a photo that
needs too much memory only takes the child down, and background work runs
with a lower CPU priority (nice 10) than what somebody looks at.

**Cache on a small disk:** `cache.max_size` (e.g. `4GB`) with
`cache.overflow_dir` (e.g. a folder on the NAS) keeps the cache folder below
the cap: above it the large files (lightbox previews, video previews,
converted videos) move to the overflow folder, oldest first, and are read
from there; they are not moved back. Thumbnails, face crops and the index
always stay in the cache folder. The overflow folder must exist already, on another
disk: while it is missing or the share is not mounted, nothing moves. The moving is
background work and keeps to the time window. The overflow folder can be rebuilt any time, so it is not
part of the backup.

**One data folder:** `-home DIR` (or `SCHUHKARTON_HOME=DIR`) keeps everything
Schuhkarton writes in one place: `DIR/config.yaml`, `DIR/users.json` and the
cache in `DIR/cache/` (index, thumbnails, faces, people, favorites, edits,
descriptions …). Paths inside the folder are written relative to it, so moving
to another machine (say a Raspberry Pi) is: stop Schuhkarton, copy the folder,
start it there with `-home`, and adjust the photo folders if their paths
differ. To gather an existing installation, copy `config.yaml` and
`users.json` into the folder, the cache into `cache/`, and remove `cache.dir`
from `config.yaml` (or set it to `cache`).

The settings page (*Einstellungen*) edits every key; the filing rules have
their own page (*Ablage*). Sizes and quality of the previews apply to
previews made afterwards; existing ones keep theirs. Every key can also
be set as an environment variable (`faces.url` → `SCHUHKARTON_FACES_URL`;
folders as `Name=/path,/other/path`) or with a flag (`schuhkarton -h`).
Settings fixed by the environment or a flag show as locked on the settings
page. `schuhkarton config` prints the effective configuration, and
`schuhkarton doctor` checks folders, cache, tools and the face service.

```yaml
server:
  listen: 127.0.0.1:8088      # 0.0.0.0:8088 for the home network
  token: auto                 # viewers without an account: auto (key needed only on a network address), off, or the key itself
  public_url: ""              # e.g. https://fotos.example.org behind a reverse proxy (needed to look
                              # without an account under such a name, see Accounts); with a path
                              # (https://example.org/fotos), pages reached through the proxy lead
                              # back to that path (start page, after signing in)
  tls_cert: ""                # with tls_key: serve HTTPS directly
  tls_key: ""
access:
  anonymous: true             # look and download without an account
  register: true              # anybody may create an account; an admin approves it
library:
  folders:
    - {name: Bilder, path: /home/me/Bilder}
  exclude: [_Duplikate, .*, "@eaDir", "#recycle", "$RECYCLE.BIN", System Volume Information, "*.tmp"]
  rescan: ""                  # e.g. 1h; empty: only at start
  folder_meta: true           # read date, place and category from folder names like 2019/06 Juni Ort
  write_files: true           # write admin edits into the files (exiftool); false: cache only
  write_metadata: true        # write descriptions, keywords, texts and names into the files' XMP
  trash_days: 30              # delete trashed files for good and forget changes after this many days; 0: never (changes: a year)
  documents: [Dokumente, Documents, Scans, Belege]  # folders whose files are documents
  import:                     # import folder (see "Import folder")
    dir: ""                   # e.g. /home/me/Import; empty: none
    folder: ""                # library folder to import into; empty: the first
    reencode: false           # replace eligible imports with smaller MP4s
    encoding: {}              # import profile, original resolution by default
    duplicates: trash         # files already in the library: trash (with the reason) or delete
  rules:                      # filing rules (see "Filing rules"); no list: nothing moves
    locale: de                # language of month and weekday names
    auto: true                # move files right after an admin edits date, place or category
    list:
      - {name: Dokumente, when: "typ:dokument", path: "Dokumente/{jahr}/{datum:MM MMMM} {kategorie}"}
      - {name: Fotos, path: "{jahr}/{datum:MM MMMM} {ort|Kamera}"}
cache:
  dir: ~/.cache/schuhkarton
  previews: false             # true: large previews in advance (slow network shares)
  max_size: ""                # e.g. 4GB: above it large previews and videos move to overflow_dir
  overflow_dir: ""            # e.g. a folder on the NAS; read from there, not moved back
media:
  workers: 12
  thumb_size: 360             # short edge of grid thumbnails
  preview_size: 2048          # long edge of lightbox previews
  jpeg_quality: 82
  slow_decodes: 1             # 32-bit ARM: HEIC/AVIF decoded at once by the slow WebAssembly decoder
  video_previews: true
  video_preview_size: 240
  prepare_h264: false         # with transcode enabled, prepare HEVC playback copies during the video window
  transcode: true             # allow browser playback copies
  presets: []                 # optional player choices, default first, e.g. [wifi, saver, hd, adaptive] with adaptive: 960
  adaptive_fallback: ""       # optional auto, saver, wifi, hd or custom for unavailable HLS
  adaptive: 0                 # HLS maximum long edge (640, 960, 1280, 1920), 0 for fixed profiles
  prefer_copy: false          # also convert directly playable videos
  playback: {}                # e.g. {codec: h264, edge: 960, crf: 26, speed: ultrafast, kbps: 1600}
  ffmpeg: ""                  # paths, if not on the PATH (the settings page only takes whole paths
  exiftool: ""                # to programs called ffmpeg… and exiftool…; here anything goes)
faces:
  mode: off                   # off, remote (container) or local (Python here)
  url: ""                     # remote: http://host:8089
  token: ""                   # remote: the container's SCHUHKARTON_WORKER_TOKEN
  workers: 6
  min_score: 0.86             # detection threshold
  cluster_threshold: 0.48     # similarity to join an unnamed group (higher: more, purer groups)
  named_threshold: 0.42       # similarity to join a named person (centroid or its 3 most alike faces; unsure or small faces need 0.12 more)
  same_photo_threshold: 0.75  # similarity for a person twice in one picture (a collage)
  python: ""                  # local
  models_dir: ""              # local
ai:                           # image descriptions by a vision model (optional)
  mode: off                   # off or on
  url: https://llm.aihosting.mittwald.de/v1   # any OpenAI-compatible API (vLLM, Ollama: http://host:11434/v1)
  api_key: ""                 # the key itself, or:
  api_key_env: ""             # the name of a variable holding it, e.g. MITTWALD_LLM_API_KEY
  model: Qwen3.8-27B-NVFP4    # a model that understands images
  workers: 2                  # requests at the same time (paced to the service's requests per minute)
  languages: [de, en]
  image_size: 1024            # long edge of the image sent
  thinking: false             # let reasoning models think first (slower)
  retry_failed: 72h           # failed descriptions, text and speech recognition: tried again after this
  instructions: ""            # own rules for descriptions, sent with every request (free text, several lines)
ui:
  title: Schuhkarton
  theme: system               # default for new devices: system, light, dark
  logo: aqua                  # logo and favicon, one or a list that takes turns ([aqua, sunset, mono]): aqua, peach, rose, lavender, mint, lemon, sky, blue, red, green, sunset, nightsky, aurora, ocean, forest, fire, neon, candy, retro, kraft, gold, sepia, sunrise, copper, bronze, silver, metallic, glass, neonblue, neongreen, neonorange, neonpink, rainbow, negative, toxic, vaporwave, thermal, sage, slate, clay, mauve, mono
  logo_change: daily          # with several logos: visit, hourly, daily, weekly (random order, no repeats)
  language: auto              # default for new devices: auto (the browser's), de, en
  map_tiles: https://tile.openstreetmap.org/{z}/{x}/{y}.png
  map_attribution: © OpenStreetMap   # shown as plain text
dupes:
  mode: "on"                  # search for duplicates; off
  sensitivity: normal         # strict, normal, loose
  similar_minutes: 10         # a series: photos at most this far apart
geo:                          # place names from GPS positions (optional)
  mode: "off"                 # off, offline (GeoNames list in the cache folder) or online (Nominatim)
  url: https://nominatim.openstreetmap.org   # online: the public service or an own one
  level: town                 # town (city, town, village) or district (also parts of towns)
cleanup:
  small_width: 500            # Aufräumen → Kleine Bilder: photos narrower than this
  small_height: 500           # and lower than this (pixels)
  doc_sure: 0.7               # Aufräumen → Dokumente: how sure the picture check must be (0.05..1)
backup:
  dir: ""                     # e.g. /media/usb/schuhkarton; empty: no backup
  interval: 24h               # 0: only with "Jetzt sichern"
  originals: true
  cache: true
  config: true
background:                   # time windows for background work; none: any time
  windows:                    # weekly; past midnight a window belongs to its start day
    - {days: mon-fri, from: "23:00", to: "08:00"}
    - {days: "sat,sun", from: "00:00", to: "07:00"}   # days empty: every day
  once:                       # one-time, dropped when over
    - {from: "2026-11-03 09:00", to: "13:00"}
    - {from: "2026-11-05 15:00", to: "15:10", jobs: [dupes]}   # only some work
  from: ""                    # older form: one window for every day
  to: ""
worker:                       # for "schuhkarton worker"
  listen: 0.0.0.0:8089
  token: ""                   # needed on a network address; "off": on purpose without
  workers: 12
  aura_workers: 1             # processes of the second recognition model (~500 MB each); -1: not used
```

Thumbnail sizes apply to new thumbnails; to rebuild all of them, delete
`thumbs/` in the cache folder.

Scans, backup reads, cache copies and media workers yield between files or blocks while the gallery serves visitors. Interaction in a visible tab and video playback extend the pause by 35 seconds, renewed at most every 15 seconds. An idle tab can stay open. Queued user edits can still proceed between requests. Linux also runs bulk workers at nice 10 and idle I/O priority, including work requested by hand. In-flight filesystem calls can still take time to finish.

### Video playback and imports

Open **Settings → Videos** on the device and Wi-Fi network you use to watch videos. **Run test** downloads 2 MiB to the browser. The server samples up to 8 MiB from a library video and encodes three seconds using the selected playback settings. The test discards the output. It does not change settings or send media to another service. The recommendation reserves half the measured throughput for fluctuations. Cached reads can be much faster than the underlying drive. A speed below 1× means the server could not encode the sample in real time.

For limited Wi-Fi, try **Wi-Fi** and enable **Prefer copies**. Otherwise supported videos play directly at their original bitrate. For a slow server, enable **Prepare copies in advance** to run during the video window. With both options enabled, budget cache space for every video, including Live Photo clips. Viewers share a conversion. During conversion, allow local space for both the live stream and the finished MP4. Only the finished MP4 stays in the cache. It supports seeking and can move to the configured overflow folder. Changing profiles can leave older copies in the cache.

Enable **Offer multiple presets** to choose the profiles available in the regular player. Select at least two cards and choose a default. Use the cog in the viewer toolbar to switch profiles or adjust adaptive quality. The filmstrip hides during playback. On desktop, move the pointer near the bottom of the viewer to bring it back. The profile menu remembers the last 200 video choices per account in this browser. Removing a preset makes the player use the default for videos that had selected it. A single preset plays without a profile menu.

In YAML, `media.presets` lists the choices with the default first. An empty list keeps single-profile behavior. `auto` uses the original where possible and the platform H.264 defaults for copies. `saver`, `wifi`, `hd` and `custom` always request a copy, even for supported videos. `custom` uses `media.playback`. With advance preparation enabled, each selected fixed quality can add a copy per video. Identical encodings share the same file. Otherwise copies are made on demand. The player asks before switching mid-video to a copy that must restart from the beginning. Seeking becomes available when encoding finishes. To offer `adaptive`, also set `media.adaptive` to a supported ceiling.

Choose **Adaptive** next to the fixed presets to let the player change quality as throughput varies. The default ceiling when selected is 960 pixels on the long edge. The video optimization window prepares H.264 levels up to the ceiling and the original size, including for directly playable videos. Two-second segments share one continuous AAC track when audio is present. Preparation needs FFmpeg with libx264 and HLS support. Budget about 1.2 GB per hour at the 960 setting, plus temporary working space. Actual usage varies with content. Selecting another ceiling builds a separate cache.

The regular viewer starts at low quality and adapts automatically. Where the embedded player is supported, its quality menu can also lock playback to one resolution. Native HLS players handle quality themselves. Use **Fallback profile** to choose what plays while Adaptive is being prepared or if HLS fails. **Wi-Fi**, **Data saver**, **HD** and **Custom** request a copy even for directly playable originals. **Automatic** uses platform defaults for copies. **Original / custom** keeps the previous behavior, using your custom settings for copies. Both automatic modes prefer supported originals unless **Prefer copies** is on. The fallback can be independent of the player menu. A fallback-only copy is created on demand. Live Photo clips and still-frame previews retain the regular playback path.

The independent `media.playback` and `library.import.encoding` profiles accept these settings. Omitted values keep the platform defaults.

| Setting | Meaning |
| --- | --- |
| `codec` | MP4 with `h264` (default) or `hevc` (requires libx265). Browsers without HEVC support request H.264 playback copies on demand. |
| `edge` | Maximum long edge in pixels, even values from 320 to 4096. Playback defaults to 960 on Raspberry Pi and 1920 elsewhere. Imports keep the source resolution by default. |
| `crf` | 14–35. Lower values retain more detail. Default 23, or 26 for Pi playback. |
| `speed` | `ultrafast`, `superfast`, `veryfast`, `faster`, `fast` or `medium`. Default `veryfast`, or `ultrafast` for Pi playback. |
| `kbps` | Video bitrate limit in kbit/s, 250–50000. The default has no limit. Allow extra bandwidth for audio and brief bursts. |

**Import conversion is permanent.** When `library.import.reencode` is enabled, a verified smaller MP4 replaces eligible imports such as Motion JPEG and DV, including earlier imports. Previously converted files remain unchanged. The default import profile tries Pi hardware encoding where available. Custom size, compression, speed or HEVC settings use software encoding.


**Background work at night:** `background.windows` (on the settings page
under *Storage*) keep the work Schuhkarton does on its own inside weekly time
windows, e.g. Monday to Friday 23:00 to 08:00 and at the weekend 00:00 to
07:00; `background.once` adds one-time windows (today 09:00 to 13:00) that
drop out of the settings when they are over. Days are written like
`mon-fri`, `sat,sun` or `mo,mi,fr`. The windows cover thumbnails and previews,
video previews and playback copies, faces, descriptions, date estimation, text and speech recognition, writing metadata into
files, duplicates, the import folder, regular rescans and backups. Each
window may allow only some of it with `jobs` (`scan`, `thumbs`, `video`, `faces`, `ai`, `dates`,
`ocr`, `speech`, `metadata`, `dupes`, `backup`, `cache`, `import`; none: all;
the older `media` stands for `thumbs`, `video` and `faces`), e.g.
a short window today for the duplicates only; work no window allows waits. Work that
is still running when the window closes stops and goes on in the next one;
a scan or an import that has begun finishes. The status shows when the work
starts again. The scan at start, what somebody opens (a thumbnail, a video)
and what an admin starts by hand (*Rescan*, *Back up now*) run at once.
No windows (the default) means any time.

**Date estimation** (*Datumsschätzung*, `dates`) schedules camera stamp scans
and full-photo date and time checks. The progress count covers full-photo
checks, including those that found no useful hint. On upgrade, weekly and
one-time windows containing `ai` also receive `dates`. Saving the settings
records `background.jobs_version: 2` so later changes stay independent.
Use that version when writing separate windows by hand.

## Backup and restore

The backup folder holds `originals/<folder name>/…`, `cache/…` (index,
thumbnails, video previews, faces, people, favorites), `config/config.yaml`
and `config/users.json` (they contain tokens and password hashes: keep the
backup private) and
`schuhkarton-backup.json` (the last run). Files that are new or differ in size
or time are copied (`schuhkarton-copied.json` keeps the exact times, so a
backup on a share that keeps whole seconds only still notices every change); browser transcodes are left out because they can be made
again. A run that was cancelled (Schuhkarton stopped) or failed starts again
two minutes after the next start, a failed one also after an hour at the
latest; only a complete run waits for the full interval.

To restore, copy the photos back, start Schuhkarton and choose *Anderen Cache
übernehmen* in the setup with the backup's `cache/` folder. Cached files match
when the folder names are the same.

## Data

Originals change only when an admin edits, rotates, moves or deletes them
(see [Editing](#editing-admins)), and when descriptions, texts and names are
written into their metadata (see [Metadata in the files](#metadata-in-the-files)). Everything derived lives in the cache:
`index.gob.gz`, `thumbs/` (thumbnails, previews, video previews, transcodes),
`faces/` (crops), `people.json` (names, portraits, nicknames and kinds), `favorites.json` (per account),
`edits.json` (admin edits), `virtual-places.json` (place groups), `trash.json`, `ai.json` (descriptions), `ocr.json` (text in pictures), `speech.json` (spoken text), `exiftool.config` (the XMP-schuhkarton tags), `notes.json`, `events.json` (shared events and edits), `marks.json` (per account), `dupes.json` (hashes), `cleanup.json` (picture checks, photos left as they are), `cities1000.zip` (place list, geo offline), `geo-*.json` (place names, geo online), `token`. One process per cache; a second one refuses to start. Accounts are
not in the cache but in `users.json` next to the settings.

Any folder layout works; Schuhkarton never sorts or renames files on its own.
Links to files count when they lead to a file inside a library folder; links
that lead elsewhere are left out (the scan says how many), so a link named
like a photo cannot hand out other files of the machine.
With `library.folder_meta` on (the default) it also reads folder names:
`<Jahr>/<MM Monat Ort>/` gives the place, and
`<Sammlung>/<Jahr>/<MM Monat Kategorie>/` a category. When a camera date
disagrees with such a folder, the folder wins (cameras with reset clocks).
A camera date in the first week of 1970, 1980, 2000, 2001 or 2002 counts as
a reset clock anywhere: the file name, the folder or the file time give the
date instead. A file dated only by its folder or file time (sent on, edited,
without metadata) whose name is a camera counter (`IMG_0123.JPG`,
`P1040123.JPG`, `DSC_0042.JPG`) gets the date of the photos numbered around it
in the same library folder: between two of them up to 10 numbers away and at
most 3 days apart, or the one right before or after it. The photos must be of
the same camera when both are known, and in the month of the date folder;
outside date folders the camera must be known and the same. Such dates are
approximate (to the day) and are worked out again on every scan;
*Aufräumen → Ungefähre Daten* confirms or discards them.
Edits by an admin always win over folder names and metadata. Without a
folder value, `XMP-photoshop:City` and `XMP-photoshop:Category` in the file
give place and category.

## Release

The workflows run on GitHub-hosted runners (`ubuntu-latest`). Without CI,
`GITHUB_TOKEN=$(gh auth token) make release` publishes a release from a clean
checkout of the tag.

Pushing a tag `v*` runs GoReleaser (`.goreleaser.yaml`). It builds the
binaries for Linux (amd64, arm64, armv7), macOS (amd64, arm64) and Windows
(amd64, arm64) with `CGO_ENABLED=0` and publishes them with checksums as a
GitHub release. The face container is built for linux/amd64 and linux/arm64
and pushed to `ghcr.io/dgrieser/schuhkarton-faces`: `latest` and the version
on tags, `edge` from main.

```sh
git tag v0.1.0 && git push origin v0.1.0
```

## Development

```sh
make dev          # UI from ./web: reload the browser after edits
make check        # gofmt, vet, JS syntax, tests
make vuln         # govulncheck: known vulnerabilities in the Go version and the modules
make build-all    # cross-compile every release target into dist/
make snapshot     # GoReleaser dry run
make faces-image  # build the face container locally
```

| Path | Content |
|---|---|
| `cmd/schuhkarton` | commands (serve, index, worker, doctor, config, models), the runner that swaps setup and gallery |
| `internal/config` | YAML, `SCHUHKARTON_*` variables, flags, locked keys |
| `internal/gallery` | AI descriptions (OpenAI-compatible client), scanning, metadata (exiftool), dates and places, thumbnails (pure Go incl. HEIC/AVIF), video previews, face backends (container, local), clustering, search and filters, cache import |
| `internal/auth` | accounts, sessions, password hashes, login rate limit |
| `internal/server` | JSON API, media, sign-in and permissions, ZIP, setup and settings API |
| `internal/setup` | folder and tool checks, folder picker, model download |
| `internal/backup` | background backup |
| `internal/worker`, `internal/helper` | face recognition service and its Python helper |
| `web` | the UI (vanilla JS; Leaflet in `web/vendor`), embedded into the binary |
| `Dockerfile.faces`, `deploy/` | face container, compose example |

## Logo

The logo, its colour variants (pastel, muted, black and white) as SVG, PNG
and JPG, and how they are made: [docs/logo](docs/logo/README.md). Which one
the gallery shows (logo and favicon) is set under *Einstellungen → Aussehen*
or with `ui.logo`.
