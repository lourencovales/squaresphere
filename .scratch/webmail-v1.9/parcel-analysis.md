# Parcel — visual design analysis of the four marketing screenshots

Source images (all 1600×1000, identical framing):

- `/tmp/parcel/docs/screenshots/{list,reader,compose,search}.png` — lossless, used for **all pixel measurements and colour sampling**
- `/tmp/parcel/site/{list,reader,compose,search}.webp` — same scenes, lossy (VP8/yuv420), slightly better for "how it reads at a glance"; no new information

**Caveat that affects every number below.** The PNGs are 1600×1000. Cap-height and advance-width measurements imply body text at ≈17–18 *image* px, which is too large for a 1600-CSS-px viewport. The most likely explanation is a ~1440px-wide render captured and upscaled ×1.11. So numbers are given in **image px**, with a **≈CSS px @1440** column where it matters (divide by 1.11). Treat the CSS column as a starting point, then tune by eye. Hex colours are exact sampled values.

**One structural note about the images.** `list.png` is the marketing site's diagonal *light/dark theme split*: left of the diagonal is the light theme, right of it the dark theme, same UI. `reader/compose/search` are dark-dominant. So both palettes are recoverable from the set — I report both. The diagonal is a web-design artifact, not product UI.

---

## 0. The shell that all four screens share

| Region | Geometry (image px) | Notes |
|---|---|---|
| Top bar | y 0–~56, full width | **No background change, no border.** It is the same fill as the content. The bar is defined only by whitespace and its contents. |
| Content | y 56 → 949 | Full-bleed; the list/reader/compose panel are all inset 20px from the left edge, text at x=53. |
| Bottom bar ("prompt bar") | y 950–999 (**50px tall**, CSS ≈45) | Different tone: `#EDEDF0` light / `#1C1C20` dark. No top border. |
| Mode badge | 0–70 × 50, flush to the corner, **no radius** | Solid `#2563EB`, white uppercase bold label at ~13px with ~0.08em tracking: `MAIL`, `READ`, `INSERT`, `SEARCH`. It changes per mode — this is the app's identity move. |
| Key hints | start x≈107, gaps ≈26px between pairs, ≈8px within a pair | Key glyph in **monospace bold blue** (`j/k`, `↵`, `e`, `/`, `+`, `esc`, `⌘↵`), label in **proportional gray** (`#6B7280` / `#71717A`). **No keycap boxes, no borders, no fills** — the "keycap" is just coloured text. |
| Right hint | `^K commands`, right-aligned, ~24px from edge | Same treatment. |

Type here: key glyph cap ≈11 image px (≈15 px font), label cap ≈11 (≈15 px). So **the footer is the same size as the body text** — see §5.

---

## 1. LIST (`list.png` / `list.webp`)

### 1.1 Layout
Single full-width region; no sidebars, no column headers, no toolbar. Vertical composition is only: top bar (56) → 18 rows (≈47.5 pitch) → prompt bar (50). Rows are edge-to-edge with a 20px inset for the *selection box* only. Right rail: the right-aligned time column, ending at x≈1552.

Row region reading left→right (measured x origins):

```
x=20   highlight box left edge (radius ~6)
x=27   unread dot (8px dia)            ← reserved slot, empty when read
x=53   sender text starts              ← FIXED origin for every row
x~342  star slot (13×12)               ← FIXED origin, empty when not starred
x~379  chips start                     ← FIXED origin
x~+16  subject begins (flows after chips, variable x)
x~+13  snippet begins (flows after subject, variable x)
x~1552 time, right-aligned             ← FIXED right edge
```

So it is **not** a table. The sender column and the chip column have fixed origins; subject and snippet then flow inline and the snippet takes the remaining width and ellipsises. This is why "Delta" (short sender) and "Maya, Ravi 3" both put `Work` at exactly the same x — a calm left-to-right scan with no ragged middle.

Proportions: sender column ≈ 320px (20%), star ≈ 16px, chips ≈ 40–150px (auto), subject+snippet ≈ 55%, time ≈ 60px (right).

### 1.2 Row anatomy — exact contents and treatment
1. **Unread dot** — 8×8px filled circle, `#4373EC` ≈ accent blue. Present only for unread. Sits in its own reserved slot, so read rows are not indented differently.
2. **Sender(s)** — bold, `#18181B`, ~18 image px. Comma-joined participant list (`Maya, Ravi`), no "to me", no quotes.
3. **Thread count** — plain number (`3`, `2`, `5`), *no pill, no chip*, ~15 image px, weight 500, muted `#71717A`, ~4px after the sender. Absent for single-message threads.
4. **Star** — 13×12 filled 5-point star, `#D9A400`. Only on starred threads; the slot is otherwise empty (text never shifts).
5. **Label chips** — 1 or 2 max, all identical in style: pill (radius = height/2), height **30 image px** (≈27 CSS), bg `#F4F4F5`, 1px border ~`#D4D4D8`, label `#18181B` ~16 image px medium, padding ≈9px horizontal. **All chips are monochrome** — the taxonomy is carried by the word, never by hue.
6. **Subject** — bold `#18181B`, ~17–18 image px, **never truncated unless it must be** (`…` at the very end when the line runs out).
7. **Snippet** — regular, muted `#6B7280`, same size as subject; ellipsised with `…`. Starts ~13px after the subject — a **gap only**, no dash, no colon, no divider.
8. **Time** — `2h` / `4h` / `1d` / `6d`, ~15 image px, weight 500, muted `#71717A`, right-aligned, tabular-ish.

Read vs unread is **two** signals, not one: dot disappears *and* the sender drops from bold `#18181B` to regular `#6B7280`. The subject stays bold in both states. That is why read rows look "quiet" without looking disabled.

Row box: pitch **47.5**, highlighted box **46** tall, radius ~6, inset 20px left (assume symmetric right). **No row separators at all** — pure vertical rhythm.

Hover/selection: only one state is visible — the keyboard cursor. Light theme `#E8EAFB` (periwinkle tint, chroma borrowed from the accent), dark theme `#182B5E` / `#0E2257` (deep navy). No border, no left accent bar, no shadow.

### 1.3 Colour
- Backgrounds: light `#FFFFFF` page, `#EDEDF0` footer; dark `#09090B` page, `#1C1C20` footer, `#27272A` elevated.
- Exactly two chroma sources: **accent blue `#2563EB`** (unread dot, active tab, key glyphs, search-match words) and **amber `#D9A400`** (star). Everything else is a neutral ramp: `#18181B` → `#6B7280` → `#A1A1AA` → `#D4D4D8`.
- Active filter tab: pill `#CCD3F7` with near-black label — i.e. the accent is used again as a *fill at low saturation*, not as a saturated button.
- Contrast relationships: dark-bold (name, subject) vs mid-gray (snippet, time) vs light-gray (chip border). No low-contrast text; nothing is smaller than ~15 image px.

### 1.4 Shape
Radii: selection box 6, chips = pill (999), filter pill = pill. **No shadows anywhere.** No dividers. The only "line" in the whole list is the 1px chip border. Depth is done exclusively with tone (white page ↔ `#EDEDF0` bar).

### 1.5 Typography
Neutral grotesque with tight-ish tracking (Inter/system-UI class); one family used everywhere in the list. Type scale is **almost flat**: 18 (sender, bold) / 17–18 (subject, bold) / 17 (snippet, regular) / 16 (chip) / 15 (count, time, meta). Hierarchy is built from **weight + colour**, not from size steps. Monospace appears only in the footer key glyphs.

### 1.6 Micro-interaction affordances visible in a still
- Row cursor (the lavender box) — the app is keyboard-driven and shows it.
- Full key map in the footer, always visible: `j/k move`, `↵ open`, `e done`, `/ search`, `+ filter`, `^K commands`.
- Active filter as a *removable* pill with an `×` (list header) — state is visible and dismissable.
- `18 threads, 7 unread` as a right-aligned counter, not a heading.

---

## 2. READER (`reader.png` / `reader.webp`)

### 2.1 Layout
The reader is a **floating panel over the still-visible list**, not a page swap: panel x 112–1487 (**1376 wide ≈ 86% viewport**), y 47–902 (856 tall), i.e. inset 112 left / 113 right / 47 top / 48 bottom above the prompt bar. The list is visible — and legible — in the gutters, with **no scrim/dimming**. Inside: header block (~90px) → message list → expanded message → action row, all on a 32px inner padding.

### 2.2 Row/list anatomy (the thread's message list)
Per message row, in order:
1. **Avatar** 28px circle, cool navy fill with **white initials in a monospace-ish letterspaced face** (`M`, `AR`).
2. **Sender** — accent blue `#3B82F6`-ish, medium weight (blue = "person", matching the sender column elsewhere).
3. **One-line preview** — regular, muted `#A1A1AA`, ellipsised.
4. **Time**, right-aligned, muted.
Row height ≈40, separated by a **1px hairline `#3F3F46`** — note the inversion vs the list, which has no separators. The hairline is the "these are separate records" cue; the open list uses rhythm instead.
Below the collapsed rows: the expanded message body (white, ~17px, line-height ≈1.65), a `•••` pill button (36×28, 1px `#3F3F46`, radius 6) for collapsing/quote controls.

### 2.3 Quote block
Attribution line in near-white, then a **2px vertical rule `#3F3F46`**, 16px indent, quoted text dimmed to `#A1A1AA`. Nesting is expressed by **additional indent + another rule**, and text further dimmed — depth is neutral and purely structural (contrast with compose, which colours depth).

### 2.4 Actions
`Reply` / `Reply all` / `Forward` — outlined buttons: bg `#27272A`, 1px `#3F3F46`, radius 8, height ~36, ~14px padding, **leading stroke icon** (curved-back arrow, double arrow, forward arrow) + 8px gap + white label ~15px medium. Icons are the same visual family as the footer glyphs (monospace-ish, geometric), not a rounded line-icon set.

### 2.5 Colour / shape / type
- Panel bg `#09090B` — **identical to the page bg**. The panel exists only because of a **2px `#2563EB` border + 8px radius**. This is the single boldest visual move in the whole set: an accent-coloured outline as the "modal" chrome, no shadow, no scrim.
- Header: subject ~22–24 image px bold white (the only place with a real size step); meta line `Mom, me · 3 messages · 2 hours ago` at ~15px muted with **interpunct separators**, then the same neutral pill chip (`Family`).
- Everything else: knees at 15–17px, weight/colour doing the work.
- Shapes: 8px panel radius, 8px buttons, 6px small controls, avatars circular.

### 2.6 Micro-interactions
Footer swaps to the READ mode map: `esc close`, `j/k scroll`, **`J/K next thread`** (case-sensitive keys shown as case-sensitive glyphs), `r reply`, `f forward`, `e done`, `s star`. Seven hints, one flat row, no truncation. Mode badge reads `READ`. That uppercase-vs-lowercase pair is a tiny, high-signal detail: it tells you the app has *layers* of navigation.

---

## 3. COMPOSE (`compose.png` / `compose.webp`)

### 3.1 Layout
Same panel geometry as reader (x 112–1487), y 95–860. bg **`#27272A`** — one step *lighter* than the page, i.e. compose reads as "a form surface raised above the list", while reader reads as "a framed page". Field grid: label column x 144–208, inputs x 232–1424, right-side text action at x≈1440.

### 3.2 Anatomy
1. **Title** `Reply` — accent blue, bold, ~17px (not a grey "Compose" heading).
2. **Field row**: label `To` / `Subject` in muted `#A1A1AA` ~15px, right-aligned-ish in an 64px column; input = dark `#09090B` **inset** field, 1px `#3F3F46`, radius 6, height ~34, text white ~15px. `Cc` as a plain text action at the far right of the To row (not a button).
3. **Formatting toolbar**: ~9 glyph buttons at ~40px pitch, muted `#A1A1AA`, **no button chrome at all** (no borders, no backgrounds — glyphs are the buttons): bold / italic / underline / strikethrough / code / link / quote / ul / ol. The strikethrough and underline glyphs are drawn as *a letter with the line through/under it* — typographic, not iconographic.
4. **Editor body** — white ~17px, line-height ≈1.65, generous 32px paragraph gaps.
5. **Quote bands** — the signature: a **4px saturated left bar + a ~10% tinted fill**, full-bleed to the right edge of the content column, **square corners**, one colour per depth:
   - depth 1: bar `#65B0FF`, fill `#2B3445` (blue)
   - depth 2: bar `#4CE784`, fill `#293E31` (green)
   - depth 3: bar `#FF7577`, fill `#432D2F` (rose)
   Each depth also indents ~24px, so depth is triple-encoded (indent + bar colour + tint). Attribution lines stay neutral white.
6. **Footer**: `INSERT` badge; `⌘↵ send`, `⌘⇧A attach`, `⌘⇧C cc`, `:q keep as draft`, `⌘⇧D discard`, `^K commands`.

### 3.3 Colour / shape / type
- Three neutral tiers in one screen: page `#09090B` → panel `#27272A` → inset field `#09090B`. That's an unusual but very legible inversion: the *form surface* is the lightest thing on screen, inputs are holes punched in it.
- Chroma: accent blue (title, caret, focus) + the three quote hues. **The quote colours are the only place the product uses green/red**, and they mean *nesting depth*, not success/error.
- Radii: panel 8, fields 6, buttons 8. No shadows. Borders 1px `#3F3F46` everywhere; the panel's 2px blue outline is the only "elevation".

---

## 4. SEARCH (`search.png` / `search.webp`)

### 4.1 Layout
Same shell as list, plus a persistent prompt line. Header: mode title `Search` (accent blue, bold, ~22px — it replaces the tab strip) → query chip → `+ filter` → right counter `3 threads, 1 unread`. Content: 3 result rows on the same row grid. Then ~550px of intentional empty space. Then a floating completion popover sitting **just above** the prompt bar. Prompt bar: `SEARCH` badge, full-width input, right hints.

### 4.2 Anatomy
- **Query chip**: pill, bg `#27272A`, 1px `#3F3F46`, white text incl. the **literal syntax in quotes** `"lisbon from:"`, then an `×` icon. It shows the query as a *parsed token*, not a text field — the UI exposes its query grammar.
- **Result rows**: identical anatomy to the list rows (dot, sender, `Receipts`/`Travel` chips, bold subject, muted snippet, right time). **Matches are coloured, not highlighted**: the matched substring (`Lisbon`) renders in accent blue inside both subject and snippet. No background highlight, no underline (the underline visible in the still is the snippet's, not a mark).
- **Cursor row**: `#0E2257` navy box, radius 6, inset 20px — same treatment as the list cursor.
- **Completion popover**: anchored above the prompt line, x≈170, ~380 wide, bg `#27272A`, 1px `#3F3F46`, radius 8, ~**6px inner padding on the selected row** (the highlight is inset inside the panel, not bleeding to its edges), 37px rows: **bold white name + 8px gap + muted grey email**. Selected row = solid `#1E3A8A` blue fill with radius 6 and white text.
- **Prompt input**: spans nearly the full width inside the footer, bg `#09090B`, **2px accent-blue focus ring**, radius 6, prompt text with a visible **blue caret**. This is a command line, presented as one.

### 4.3 Colour / shape / type
- Dark-only palette as above. The popover's blue selection is the most saturated surface in the entire product (a real `#1E3A8A` fill) — used *only* for the thing the arrow keys are moving through.
- Every hint/action on the right (`⏎ results`, `esc cancel`) repeats the key-blue/gray-label pattern.
- Sizes: title 22, rows 17, chip 16, hints 15.

### 4.4 Micro-interactions
Live completion list with the selection *above* the input (dropdowns normally drop down; this one rises from the prompt line, which signals "the prompt is a terminal, results come out of it"), a caret in the still, and `⏎` / `esc` affordances spelled out.

---

## 5. Design tokens recovered from the set

**Colour**

| Role | Light | Dark |
|---|---|---|
| page | `#FFFFFF` | `#09090B` |
| bar / chrome | `#EDEDF0` | `#1C1C20` |
| elevated surface (panel, chip, popover, button) | `#F4F4F5` | `#27272A` |
| hairline / border | `#D4D4D8` | `#3F3F46` |
| text primary | `#18181B` | `#FAFAFA` |
| text secondary | `#6B7280` | `#A1A1AA` |
| accent (state only) | `#2563EB` | `#2563EB`–`#3B82F6` |
| accent fill, selected popover row | `#CCD3F7` | `#1E3A8A` |
| cursor row | `#E8EAFB` | `#182B5E` / `#0E2257` |
| star | `#D9A400` | `#D9A400` |
| quote depth bars | — | `#65B0FF` / `#4CE784` / `#FF7577` |

**Geometry**: 20px content inset · 12px intra-row gap between inline blocks (subject↔snippet ≈13) · 16px chips→subject · 24–32px block spacing · 32px panel padding · radii 6 / 8 / pill · 1px hairlines, 2px accent outlines · row pitch 47.5 (≈43 CSS) · footer 50 (≈45 CSS) · header 56.

**Type**: one neutral grotesque. Sizes in image px: 22–24 (only H1/mode title) → 18 → 17 → 16 → 15. Weights: 400 regular (snippet, meta) / 500 medium (count, time, chips, hints labels) / 600–700 bold (senders, subjects). Monospace **only** for key glyphs, initials badges, and prompt text. No all-caps except the mode badge and `SEARCH` title.

---

## 6. Five things that make it feel good

1. **One line carries three levels of hierarchy with zero punctuation.** Bold name → bold subject → gray snippet, separated by nothing but 12px of air. No pipes, no dashes, no alignment grid for subject/snippet. The eye reads name-subject-gist in one saccade and the row *never* wastes horizontal space on structure.
2. **Chroma is a currency spent about six times per screen.** One blue for state, one amber for starring, everything else neutral. Because the chips are monochrome, the moment anything is blue (unread dot, cursor, match, key glyph) it is unambiguously "the thing you can act on / that is new".
3. **The keyboard is drawn, not described.** The prompt bar is a permanent, 50px-tall, mode-labelled surface (`MAIL`, `READ`, `INSERT`, `SEARCH`) with the live key map as coloured monospace glyphs + gray labels. It converts a static list into something that *feels* fast before you touch it, and the case-sensitive `j/k` vs `J/K` pairing signals depth.
4. **Rhythm without rules, and rules where records begin.** The inbox has no dividers — a constant 47.5px pitch and fixed column origins do the work, so 18 rows read as one calm block. The message *inside* a thread gets 1px hairlines, because there the point is "these are separate messages". Separator ≠ decoration; it is used as a semantic choice, which reads as confidence.
5. **Structure is encoded redundantly in the quote blocks.** A quoted reply gets indent + saturated 4px bar + tinted fill, one hue per depth. You can see the conversation's shape before reading a word, and the depth colour never has to be explained. Same instinct on the list: unread = dot *and* bold sender; read = no dot *and* muted sender.

Honorable mentions: the reader is a **blue-outlined window with no scrim**, so the inbox stays visible as context; the compose panel is lighter than the page while its inputs are darker (nested tone, not shadows); the search popover opens *upward* from the prompt line.

---

## 7. Deltas vs. this webmail's current list row

Current: plain `<table>` From | Subject | Date, an unread dot, the literal words `Flagged` / `Attachment`, everforest palette, 6px radius, no icons, system-ui. Top 10 by visual impact:

1. **Kill the table; adopt fixed-origin inline flow.** Today the four things you must see (who / what / gist / when) are in four aligned columns, so the subject and preview are physically separated and the middle of the row is dead. Parcel: sender column fixed origin, chips start at a fixed x, then **subject and snippet flow inline, 13px apart**, with the snippet ellipsising last and the time pinned right. This single change is most of the perceived quality. (Also: one row, ~44px, no `<table>` semantics — use a CSS grid with fixed track widths: `dot 16 | sender 1fr(min 320) | tags auto | text minmax(0,1fr) | time 60`.)
2. **Remove the row separators and the date column's weight.** Everforest-on-`<table>` implies 1px rules; Parcel has **none**. Delete the borders, set pitch to ~44px, drop the Date column to 13px, weight 500, `text-secondary`, right-aligned — and let whitespace do the dividing.
3. **Replace the literal words `Flagged` / `Attachment` with glyph slots.** Words like that are the single biggest "unfinished" tell: they have variable width, they compete with the snippet, and they force a text column to be reserved. Parcel uses a 13px filled star in a **reserved 16px slot** (empty when absent, so nothing shifts) and shows attachments only through content. If an attachment indicator is needed, use a 16px stroke glyph in its own reserved slot — never a word.
4. **Give labels a monochrome pill treatment.** Parcel's chips: height ~26px, pill radius, `surface` fill, 1px border in the ramp's 300 step, medium weight, ~12px text, dark text — and **identical styling for every label** (no per-label hue). Colour-coded chips in a mail list turn into confetti; monochrome pills read as filing. Cap at 2 visible + `+N`.
5. **Build the flat type scale, then lean on weight and colour.** Parcel uses essentially one size (~15px CSS) for sender/subject/snippet and gets hierarchy from 700/600/400 plus three text tones. Moving from "6 different sizes" to "one size, three weights, three tones" fixes the cramped, form-like feel of the current row more than any colour change.
6. **Introduce the accent as state-only, and find the second accent for starring.** Everforest's greens/beiges are all mid-luminance, so nothing can be *the* live thing. Parcel spends exactly one saturated blue on unread dots, the cursor row, active tab, key glyphs and search matches, plus one amber for stars. Practical version: keep everforest for surfaces/text, add one high-chroma accent used *only* for: unread dot, cursor row, key glyphs, match text. Aim for ≤6 blue appearances per screenful.
7. **Add the mode-labelled prompt bar with coloured-monospace key hints.** This is the cheapest, most disproportionate identity win: a 44px bar, a solid accent tile with an uppercase mode word (`MAIL`/`READ`/`INSERT`/`SEARCH` — no radius on the outer corners), then pairs of `[monospace bold accent key] [gray proportional label]`, and `^K commands` on the right. No keycap boxes — boxes are what make it look like a toy.
8. **Stop treating "open" as a page swap: use a blue-outlined window with no scrim.** Reader as a floating panel inset ~110px (≈86% width), 8px radius, `#2563EB` 2px border, page-toned interior, inbox legible in the gutters. Zero shadow, zero backdrop dim. It reads as "layered, fast, reversible" instead of "navigated away". Same geometry for compose, but compose's surface one tone *lighter* than the page with darker inset fields.
9. **Make unread a two-signal state and bold the subject in both states.** Currently one dot. Parcel: unread = dot + `700` sender in primary; read = no dot + `400` sender in secondary; subject bold either way. Also make the subject the widest thing in the row and **never truncate it before the snippet**.
10. **Encode thread/quote structure with indent + 4px saturated bar + ~10% tint, square corners, one hue per depth.** For the reader's quotes: 2px neutral rule + 16px indent per level, dimming the text. For compose: the blue/green/rose bar + tint stack. It gives both screens their "crafted" texture and costs only three colour pairs. Radius 0 on the bands is important — rounded bands instantly look like cards.

Lower-impact but cheap: interpunct separators (`Mom, me · 3 messages · 2 hours ago`) instead of `•` or `-`; thread count as a bare muted number after the sender rather than a badge; right-aligned `18 threads, 7 unread` counter in the top bar; monospace+letterspacing for avatar initials; formatting-toolbar glyphs with no button chrome; and the compose `Cc` as a text action, not a button.

### Things I could not determine from stills
- Hover styling (only the keyboard cursor is captured), focus rings outside the search input, toasts/undo, loading and empty states.
- True CSS px — see the scale caveat at the top; all sizes should be re-tuned against a 1440-wide screenshot of the real app.
- The exact typeface (an Inter-class grotesque by letterforms; could be system-ui on the capture host).
- Whether the light-theme chip border is `#C5C5CD` or `#D4D4D8` (1px antialiasing makes the sampled darkest pixel ambiguous).
- The right-hand inset of the cursor box in the light list, because the diagonal theme split covers that edge.
