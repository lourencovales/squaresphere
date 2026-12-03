# v2.0's geometry re-baselines, and what each one was attributed to

**Status:** record — measurements, not changes
**Lane:** 2.0, both the composition work and the design batch

`tools/browser-smoke/geometry-baseline.json` is committed data the guard compares
against, so a change to rendered geometry shows up in the diff. This file lists
every v2.0 commit that re-baselined it, in order, with what moved and what moved
it. Nothing here is a design decision; the point of the list is that a metric's
delta always has an author.

| commit | subject | what it re-baselined |
| --- | --- | --- |
| `4bb81e8` | `test: re-baseline geometry after the bar dropped to five destinations` | the app bar losing the Help link |
| `2c41d7c` | `test: re-baseline geometry after the single navigation bar` | one bar, from `1cc524d`/`c4d2d40` |
| `5d30def` | `test: re-baseline geometry after the mailbox band merge` | 08c's band (later removed by 08d) |
| `4476c3c` | `test: re-baseline geometry after search and compose became pages` | `ed4dedf`, `de545d6`: search's four metrics and compose's twelve, plus sixteen search rows already red on `main` |
| `8eb77e4` | `chore: re-baseline geometry for the month grid cap` | `62158cd` |
| `ddde807` | `chore(geometry): re-baseline the calendar for the removed back-link row` | `acc6726`, which had removed a row after the last capture |
| `d71c759` | `chore(geometry): re-baseline the calendar for its two-row chrome` | `1eef0b8` |
| `45f373d` | `chore: drop the band metric now that the band is gone` | `24cd524`: the band's own metric was deleted, not reset |
| `671ef36` | (with the phone session menu) | the phone bar two rows → one, −30.5px on one metric |
| `392fb5a` | `chore(geometry): re-baseline for the v2.0 design batch` | 304 metrics measured, **14 drifted, all in five metrics**, each attributed by surface to `b4fcb8c` (+26.3px `calendar.grid-gap`/`week-gap`), `3a47ab3` (`mail.chrome-above`), and the rest |
| `13d06e9` | `chore(geometry): re-baseline /calendar/new's horizontal overflow` | `09b3674` + `befc5b2`: 175px → 0, and briefly 295px, a defect removed rather than absorbed |

## Two things worth keeping

- **Attribute, don't absorb.** `3a47ab3`, `de545d6` and `b4fcb8c` each name a
  metric that was already red and say whose it is, rather than folding another
  change's drift into their own re-baseline. `de545d6` reports `geometry -check`
  at 248/276 and refuses to absorb it.
- **A re-baseline is not a fix.** `13d06e9`'s metric note says
  `overflow.horizontal` "must be exactly 0, a page here never scrolls sideways"
  and the baseline above had tolerated 175px — so the baseline had been recording
  a defect as the expected value. Read re-baselines for that shape.

## What was never measured

The phone folder strip's snap and edge mask (decision 8): there is no geometry
key and no smoke check for it, and the harness's folder names fit the strip, so
the overflow condition does not arise. It is a stylesheet assertion and nothing
more.
