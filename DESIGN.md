# ComposeFlux Trailer — Design & Style

Visual design system and style rules for the ComposeFlux trailer. Tool-agnostic; scene timings
and captions live in `trailerkit/storyboard.json`, the current implementation in `trailerkit/`.

## Tone

Calm, technical, honest. A dark-slate explainer that lets the diagram carry the story: generous
negative space, one accent, readable type, no marketing gloss. Everything shown must be true of
the product; future work is always labelled as upcoming.

## Palette & surface

- **Stage:** dark slate `#1B2430` with soft radial blue glows and subtle film grain.
- **Ink:** `#F4F7FB`; muted ink `rgba(244,247,251,.55)`.
- **Accent:** `#5B9BD5`; soft accent tints `rgba(91,155,213,.10–.24)`; light accent text `#A9CFF0` / `#EAF3FB`.
- **Cards:** `#141C26` with 1 px hairline `rgba(244,247,251,.14)`, 22 px radius, soft deep shadow.
- **Terminal:** `#0D141C`, 20 px radius, hairline border, mono text.
- **Tool marks:** Git diamond `#F05032` + white branch glyph; Docker blue `#2496ED` container/whale glyph.
  Simple flat inline-drawn icons only — no other company logos, people or testimonials.

## Typography

- **Display & UI:** Inter — headings/captions weight 600, tight tracking (`-.03em`); UI labels 400–600.
- **Technical:** JetBrains Mono — terminal output, paths, hashes, technical values, small mono labels.
- **Captions:** 64 px, weight 600, top-left in the quiet top band (56 px / 44 px), soft dark pocket,
  enter/exit upward; keep the band clear of world content.
- **Scale (1920×1080):** page/hero captions 64–66 px; end wordmark 146 px; card titles 38–42 px;
  UI titles 22–32 px; body copy 22–26 px; terminal 20 px / 1.6; pills/labels 11–15 px.

## Composition

- **Canvas:** 16:9, 1920×1080. Leave ~40 px outer margins; captions own the top band; content starts
  below it.
- **Flow layout:** terminal panel on the left; Git repository box top-centre; two server cards side
  by side below. Panels align on a simple grid with consistent gaps; no overlapping cards.
- **Standalone layout:** terminal shrinks to the content it needs on the left; two compact server
  strips stacked on the right with a wide vertical gap so each server reads as its own unit.
- **Feature layout:** three full-width cards stacked with even gaps, followed by a single accent-tinted
  “More features ahead” strip; total stack is vertically balanced under the caption.
- **End card:** centred cube + wordmark row, tagline below, URL in mono; faint feature words scattered
  only around the outer thirds, never under the central block.
- **Hierarchy:** accent carries focus (new item, active line, deployed row, highlighted Stack Path,
  upcoming strip, end cube). Everything else stays neutral. Max one accent-filled card per group.

## Component style

### Terminal

Title `~/infra — zsh` in mono; three neutral window dots; top-aligned lines; prompt `~/infra $` in
accent; output dimmed; commands in bright ink. New Stack highlighted with a soft accent pill
(`jellyfin/`) and a `← new` tag; Stack Path rows (`home-01/`, `home-02/`) get the same pill treatment
when they are the subject.

### Git repository box

Git mark left, title `Git repository`, sub `origin · main` in mono; commit chip right-aligned:
dark accent card with 7-char hash (mono, accent) over the commit subject. Border tinted accent.

### Server card / strip

Anatomy in order:

1. Host mark + `home-01` title + uppercase `DOCKER HOST` tag.
2. `STACK_PATH=stacks/home-01` line with the path value in an accent-outlined highlight pill.
3. ComposeFlux row: cube glyph, name, mono `git sync every 5m`, `running` pill (accent tint).
4. Stack rows: 1.5 px hairline, radius 12 px, mono Stack name, right-aligned status pill
   (`running` / `unchanged`, neutral). Newly deployed row: accent-filled tint, accent border,
   Docker mark, Stack name + its path as a mono sub-label, `deployed` pill.
5. Strip variant compresses these into a horizontal card (identity left, Stacks right) with the same
   tokens and smaller type.

### Connectors

- Plain accent strokes, 3 px, round caps/joins, solid arrowheads — **no glow, no heartbeat, no dashes**.
- **Flow routes:** straight horizontal push line from terminal to Git box; right-angle pull routes
  from Git box bottom to server card tops. Labels (`git push`, `git pull` + `every 5m`) in mono.
- **Stack Path routes:** smooth curved Bézier lines from the highlighted `home-01/` and `home-02/`
  tree rows to their server cards, overlaid on the terminal, tagged `STACK_PATH` in mono accent.
- **Commit chip:** small dark rounded chip with hash border-accented, travelling along the push line;
  a companion chip appears on the pull route.
- **Draw-on:** every connector reveals along its path; arrowheads, labels and chips fade in only
  after the stroke arrives at its target; destination state switches after arrival.

### Features

- **Card:** `#141C26`-style tint over stage, hairline border, 20 px radius, 4 px accent bar on the left
  edge; layout = chip + 38 px title on the left, 24 px one-line description on the right, small mono
  index top-right.
- **Upcoming strip (variant A):** full-width accent-tinted strip (`rgba(91,155,213,.11)`), solid
  1.5 px accent border and accent left bar; arrow icon in a circle; `More features ahead` title with
  an uppercase `UPCOMING` pill; two outlined chips on the right. Clearly visible at a glance, but
  secondary to shipped cards — never dashed/disabled-looking, never styled as a shipped feature.

### End card

Cube (126 px, rounded square with hairline ring) + wordmark (146 px, weight 600, tight tracking),
tagline 58 px in muted ink, URL 28 px mono dim. Background words: 15 phrases at 27–56 px, weight 600,
ink at ~12–16 % opacity, positioned only in the outer margins. Motion: slow linear drift toward the
viewer — scale to ~1.06× with a small outward parallax (offset ~34 px × 22 px scaled by depth,
staggered per word, ~4.5 s).

## Color & emphasis tokens

| Token | Value | Use |
| --- | --- | --- |
| Stage | `#1B2430` | backdrop |
| Card | `#141C26` | panels, cards, strips |
| Terminal | `#0D141C` | terminal body/title |
| Ink | `#F4F7FB` | primary text |
| Muted ink | `rgba(244,247,251,.55)` | labels, output, captions sub |
| Accent | `#5B9BD5` | focus, lines, prompt, highlights |
| Accent soft | `rgba(91,155,213,.10–.24)` | accent fills, pills, upcoming strip |
| Accent text | `#A9CFF0` / `#EAF3FB` | accent labels, highlighted values |

## Motion & sound

- **Typing:** ~18–20 characters/s with key ticks; pause between commands; output prints line-by-line
  with ~0.07 s stagger. Hold after each action so the state can be read.
- **Panels/cards:** rise 20–30 px + scale 0.98 → 1 over 0.45–0.75 s, ease-out, soft whoosh.
- **Connectors:** draw-on 0.7–0.95 s, ease-in-out; arrow/chip/label fades ~0.2–0.3 s; state change
  (deployed row, note) 0.3–0.5 s later with a soft rise/pop.
- **Camera:** near-static breathing only — sine in-out, ≤ ~1.02× zoom and tiny drift, so the stage
  never slides under the caption band.
- **End-card drift:** linear, ~4.5 s, no bounce.
- **Score:** generated `pop`, 96 bpm, D major; sections `tense` → `lift` → `resolve` aligned to the
  story beats. **Effects:** soft whoosh for panels/strips, key ticks for typing, short fly for line
  draws, rise/pop for appearing rows, chime for the end card. Sparse — never on every element.

## Copy rules

- Every claim must be true of the shipped product; upcoming work appears only under `UPCOMING`,
  phrased as future capability, without issue/PR numbers.
- Captions: sentence case, no trailing full stop, no product name in the hook, 3–6 words where
  possible, on screen long enough to read (`0.8 s + words/3`).
- Product vocabulary: Stack, Stack Path, Git Sync, Change Impact.
- Sample identities only (`home-01`, `home-02`, `git.example`); never real people, customers or
  third-party logos.

## Do / Don’t

- **Do** keep one accent focal point per moment; **don’t** decorate with extra colors or shadows.
- **Do** use plain accent connectors with draw-on reveal; **don’t** use glow, heartbeat or dashed lines.
- **Do** keep captions on the quiet top band; **don’t** zoom the stage underneath them.
- **Do** label upcoming items clearly and honestly; **don’t** mix them into shipped features.
- **Do** show state changes (new Stack appears only when deployed); **don’t** pre-populate results.
- **Do** keep sample identities neutral; **don’t** use real brands, faces or quotes.
